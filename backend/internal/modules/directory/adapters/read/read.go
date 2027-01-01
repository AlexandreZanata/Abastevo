package read

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/domain"
)

// Reader implements application.StationReader.
type Reader struct {
	pool *pgxpool.Pool
}

// NewReader wires the owned generated queries to a pool.
func NewReader(pool *pgxpool.Pool) *Reader {
	return &Reader{pool: pool}
}

// escapeLike neutralizes wildcard input so q stays a substring filter.
func escapeLike(q string) string {
	r := strings.ReplaceAll(q, `\`, `\\`)
	r = strings.ReplaceAll(r, "%", `\%`)
	return strings.ReplaceAll(r, "_", `\_`)
}

// parseWKT decodes POINT(lon lat) to lat/lon. Empty input means no reviewed
// position and yields nil coordinates without error.
func parseWKT(wkt string) (*application.LatLon, error) {
	wkt = strings.TrimSpace(wkt)
	if wkt == "" {
		return nil, nil
	}
	inner, ok := strings.CutPrefix(wkt, "POINT(")
	if !ok || !strings.HasSuffix(inner, ")") {
		return nil, fmt.Errorf("read: bad WKT %q", wkt)
	}
	parts := strings.Fields(inner[:len(inner)-1])
	if len(parts) != 2 {
		return nil, fmt.Errorf("read: bad WKT %q", wkt)
	}
	lon, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return nil, fmt.Errorf("read: bad WKT %q", wkt)
	}
	lat, err := strconv.ParseFloat(parts[1], 64)
	if err != nil {
		return nil, fmt.Errorf("read: bad WKT %q", wkt)
	}
	return &application.LatLon{Lat: lat, Lon: lon}, nil
}

func mustUUID(text string) (pgtype.UUID, error) {
	raw, err := hex.DecodeString(strings.ReplaceAll(text, "-", ""))
	if err != nil || len(raw) != 16 {
		return pgtype.UUID{}, errors.New("read: malformed UUID")
	}
	var id pgtype.UUID
	copy(id.Bytes[:], raw)
	id.Valid = true
	return id, nil
}

func uuidString(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	hexed := hex.EncodeToString(id.Bytes[:])
	return hexed[0:8] + "-" + hexed[8:12] + "-" + hexed[12:16] + "-" +
		hexed[16:20] + "-" + hexed[20:32]
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	s := t.String
	return &s
}

func wktString(v any) string {
	s, _ := v.(string)
	return s
}

// stationView maps the same DTO for single and batched reference reads.
func stationView(id pgtype.UUID, display string, legalName, addressSource, muni, state pgtype.Text, wkt any, quality pgtype.Text, rev pgtype.UUID, address []byte, cnpj *string, official *application.OfficialAnchor) (application.Station, error) {
	coords, err := parseWKT(wktString(wkt))
	if err != nil {
		return application.Station{}, err
	}
	qualityName := quality.String
	if coords == nil {
		qualityName = domain.QualityUnknown
	}
	var addr map[string]any
	if len(address) > 0 && string(address) != "{}" {
		var m map[string]any
		if jerr := json.Unmarshal(address, &m); jerr == nil && len(m) > 0 {
			addr = m
		}
	}
	var publicLegal *string
	if legalName.Valid {
		if value := kernel.PublicStationLegalName(legalName.String); value != "" {
			publicLegal = &value
		}
	}
	st := application.Station{
		ID:        uuidString(id),
		LegalName: publicLegal, AddressSource: textPtr(addressSource),
		DisplayName:      kernel.PublicStationName(display, stringValue(cnpj)),
		CNPJNormalized:   cnpj,
		MunicipalityCode: textPtr(muni),
		State:            textPtr(state),
		LocationQuality:  qualityName,
		Coordinates:      coords,
		Address:          addr,
		Official:         official,
	}
	if rev.Valid {
		s := uuidString(rev)
		st.CurrentRevisionID = &s
	}
	return st, nil
}

// plannedPerValue runs a query with a plan made for its actual arguments.
type plannedPerValue struct{ directory.DBTX }

func (p plannedPerValue) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return p.DBTX.Query(ctx, sql, append([]any{pgx.QueryExecModeCacheDescribe}, args...)...)
}

func (r *Reader) searchRows(ctx context.Context, f application.SearchFilter) ([]directory.ListStationsRow, error) {
	if f.Q == "" && f.Municipality != "" {
		// A generic plan expects an average city of nine stations and sorts;
		// the plan for the actual city walks the index and stops at the page.
		city, err := directory.New(plannedPerValue{r.pool}).ListCityStations(ctx, directory.ListCityStationsParams{
			Municipality: f.Municipality, AfterID: f.AfterID, State: f.State, LimitPlusOne: int32(f.Limit + 1),
		})
		if err != nil {
			return nil, err
		}
		rows := make([]directory.ListStationsRow, len(city))
		for i, row := range city {
			rows[i] = directory.ListStationsRow(row)
		}
		return rows, nil
	}
	if f.Q == "" {
		return directory.New(r.pool).ListStations(ctx, directory.ListStationsParams{
			State: f.State, Municipality: f.Municipality, AfterID: f.AfterID, LimitPlusOne: int32(f.Limit + 1),
		})
	}
	// A rare name needs the trigram index and a common one the primary key;
	// a cached generic plan would pick one of them for every text.
	found, err := directory.New(plannedPerValue{r.pool}).SearchStations(ctx, directory.SearchStationsParams{
		Q: escapeLike(f.Q), State: f.State, Municipality: f.Municipality, AfterID: f.AfterID, LimitPlusOne: int32(f.Limit + 1),
	})
	if err != nil {
		return nil, err
	}
	rows := make([]directory.ListStationsRow, len(found))
	for i, row := range found {
		rows[i] = directory.ListStationsRow(row)
	}
	return rows, nil
}

// Search walks stations in ID order with keyset pagination.
func (r *Reader) Search(ctx context.Context, f application.SearchFilter) ([]application.Station, string, error) {
	q := directory.New(r.pool)
	rows, err := r.searchRows(ctx, f)
	if err != nil {
		return nil, "", err
	}
	// The last row only tells us whether a next page exists.
	more := len(rows) > f.Limit
	if more {
		rows = rows[:f.Limit]
	}
	ids := make([]pgtype.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	references := make(map[pgtype.UUID]directory.SearchPageReferencesRow, len(ids))
	if len(ids) > 0 {
		refs, err := q.SearchPageReferences(ctx, ids)
		if err != nil {
			return nil, "", err
		}
		for _, ref := range refs {
			references[ref.StationID] = ref
		}
	}
	out := make([]application.Station, 0, len(rows))
	for _, row := range rows {
		ref, ok := references[row.ID]
		if !ok {
			return nil, "", errors.New("read: incomplete page references")
		}
		cnpj, official := pageReference(ref)
		st, err := stationView(row.ID, row.DisplayName, row.LegalName, row.AddressSource, row.MunicipalityCode, row.State,
			row.CurrentPointWkt, row.CurrentQuality, row.CurrentRevisionID, row.Address, cnpj, official)
		if err != nil {
			return nil, "", err
		}
		out = append(out, st)
	}
	if more {
		return out, out[len(out)-1].ID, nil
	}
	return out, "", nil
}

// pageReference maps the identifier and official source of one page row.
func pageReference(ref directory.SearchPageReferencesRow) (*string, *application.OfficialAnchor) {
	if ref.Cnpj == "" {
		return nil, nil
	}
	// Keep only the identifier alive, not the full query row.
	cnpj := ref.Cnpj
	if ref.OfficialSource == "" {
		return &cnpj, nil
	}
	return &cnpj, officialAnchor(ref.OfficialSource, ref.OfficialDisplayName, cnpj, ref.OfficialMunicipality, ref.OfficialState, ref.OfficialFinishedAt)
}

func officialAnchor(source, displayName, cnpj string, municipality, state pgtype.Text, finishedAt pgtype.Timestamptz) *application.OfficialAnchor {
	anchor := &application.OfficialAnchor{
		Source: source, DisplayName: kernel.PublicStationName(displayName, cnpj),
		MunicipalityCode: textPtr(municipality), State: textPtr(state),
	}
	if finishedAt.Valid {
		anchor.FinishedAt = &finishedAt.Time
	}
	return anchor
}

// Nearby walks reviewed positions by distance with keyset pagination.
// References resolve in one bounded batch, like Search: a page costs at
// most two round trips, never one identifier plus one official lookup per
// row. The shared page selector orders both database and index candidates.
func (r *Reader) Nearby(ctx context.Context, f application.NearbyFilter) ([]application.NearbyStation, string, error) {
	page, err := newNearbyPage(f)
	if err != nil {
		return nil, "", err
	}
	q := directory.New(r.pool)
	rows, err := q.NearbyStations(ctx, directory.NearbyStationsParams{
		Lon:          f.Lon,
		Lat:          f.Lat,
		RadiusM:      int32(f.RadiusM) + 1, // the page decides about the edge
		HasCursor:    f.HasCursor,
		AfterDist:    f.AfterDist,
		LimitPlusOne: int32(f.Limit + 1),
	})
	if err != nil {
		return nil, "", err
	}
	for i, row := range rows {
		page.offer(surfaceAt(row.Lat, row.Lon), row.ID.Bytes, i)
	}
	stations, nextKey := page.stations()
	ids := make([]pgtype.UUID, 0, len(stations))
	for _, station := range stations {
		ids = append(ids, rows[station.at].ID)
	}
	references := make(map[pgtype.UUID]directory.SearchPageReferencesRow, len(ids))
	if len(ids) > 0 {
		refs, err := q.SearchPageReferences(ctx, ids)
		if err != nil {
			return nil, "", err
		}
		for _, ref := range refs {
			references[ref.StationID] = ref
		}
	}
	out := make([]application.NearbyStation, 0, len(stations))
	for _, station := range stations {
		row := rows[station.at]
		ref, ok := references[row.ID]
		if !ok {
			return nil, "", errors.New("read: incomplete page references")
		}
		cnpj, official := pageReference(ref)
		st, err := stationView(row.ID, row.DisplayName, row.LegalName, row.AddressSource, row.MunicipalityCode, row.State,
			row.CurrentPointWkt, row.CurrentQuality, row.CurrentRevisionID, row.Address, cnpj, official)
		if err != nil {
			return nil, "", err
		}
		out = append(out, application.NearbyStation{Station: st, DistanceM: station.distanceM})
	}
	return out, nextKey, nil
}

// Detail loads one station with its active CNPJ.
func (r *Reader) Detail(ctx context.Context, id string) (application.Station, error) {
	uid, err := mustUUID(id)
	if err != nil {
		return application.Station{}, err
	}
	return r.detail(ctx, directory.StationDetailParams{StationID: uid})
}

// Open tells whether the catalog lists the station. An unknown one is not open.
func (r *Reader) Open(ctx context.Context, id string) (bool, error) {
	uid, err := mustUUID(id)
	if err != nil {
		return false, err
	}
	return directory.New(r.pool).StationOpen(ctx, uid)
}

// detail reads the station, its active identifier and its official source
// together. A concurrent retirement cannot split one response across snapshots.
func (r *Reader) detail(ctx context.Context, key directory.StationDetailParams) (application.Station, error) {
	row, err := directory.New(r.pool).StationDetail(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return application.Station{}, application.ErrUnknownStation
	}
	if err != nil {
		return application.Station{}, err
	}
	var cnpj *string
	if row.Identified {
		value := row.ActiveCnpj
		cnpj = &value
	}
	if key.Cnpj != "" && (cnpj == nil || *cnpj != key.Cnpj) {
		return application.Station{}, application.ErrUnknownStation
	}
	var official *application.OfficialAnchor
	if cnpj != nil && row.OfficialSource != "" {
		official = officialAnchor(row.OfficialSource, row.OfficialDisplayName, *cnpj, row.OfficialMunicipality, row.OfficialState, row.OfficialFinishedAt)
	}
	return stationView(row.ID, row.DisplayName, row.LegalName, row.AddressSource, row.MunicipalityCode, row.State,
		row.CurrentPointWkt, row.CurrentQuality, row.CurrentRevisionID, row.Address, cnpj, official)
}

// ByCNPJ resolves only an existing active identifier; it never runs intake.
func (r *Reader) ByCNPJ(ctx context.Context, raw string) (application.Station, error) {
	cnpj, err := kernel.ParseCNPJ(raw)
	if err != nil {
		return application.Station{}, application.ErrInvalidFilter
	}
	return r.detail(ctx, directory.StationDetailParams{Cnpj: cnpj.Normalized()})
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
