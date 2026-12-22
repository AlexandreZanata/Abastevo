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

// station maps one row plus its active CNPJ to the public DTO. Coordinates
// surface only when a reviewed point exists; otherwise quality reports
// unknown and coordinates stay null — honest, never fabricated.
func (r *Reader) station(ctx context.Context, q *directory.Queries, id pgtype.UUID, display string, legalName, addressSource, muni, state pgtype.Text, wkt any, quality pgtype.Text, rev pgtype.UUID, address []byte) (application.Station, error) {
	var cnpj *string
	if value, err := q.StationCNPJ(ctx, id); err == nil {
		cnpj = &value
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return application.Station{}, err
	}
	// Source-separated official anchor: latest complete official
	// evidence for this CNPJ, or nil for community-only stations. The
	// lookup is used by single-station/nearby reads; search resolves
	// the same source predicates in a bounded batch.
	var official *application.OfficialAnchor
	if cnpj != nil {
		if anchor, err := q.FindOfficialAssertion(ctx, *cnpj); err == nil {
			official = &application.OfficialAnchor{
				Source:           anchor.Source,
				DisplayName:      kernel.PublicStationName(anchor.DisplayName, *cnpj),
				MunicipalityCode: textPtr(anchor.MunicipalityCode),
				State:            textPtr(anchor.State),
			}
			if anchor.RunFinishedAt.Valid {
				finished := anchor.RunFinishedAt.Time
				official.FinishedAt = &finished
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return application.Station{}, err
		}
	}
	return stationView(id, display, legalName, addressSource, muni, state, wkt, quality, rev, address, cnpj, official)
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
	ids := make([]pgtype.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	references := map[pgtype.UUID]directory.SearchPageReferencesRow{}
	if len(ids) > 0 {
		refs, err := q.SearchPageReferences(ctx, ids)
		if err != nil {
			return nil, "", err
		}
		for _, ref := range refs {
			references[ref.StationID] = ref
		}
	}
	var out []application.Station
	for _, row := range rows {
		ref, ok := references[row.ID]
		if !ok {
			return nil, "", errors.New("read: incomplete page references")
		}
		var cnpj *string
		if ref.Cnpj != "" {
			value := ref.Cnpj
			cnpj = &value
		}
		var official *application.OfficialAnchor
		if ref.OfficialSource != "" {
			official = &application.OfficialAnchor{
				Source: ref.OfficialSource, DisplayName: kernel.PublicStationName(ref.OfficialDisplayName, ref.Cnpj),
				MunicipalityCode: textPtr(ref.OfficialMunicipality), State: textPtr(ref.OfficialState),
			}
			if ref.OfficialFinishedAt.Valid {
				finished := ref.OfficialFinishedAt.Time
				official.FinishedAt = &finished
			}
		}
		st, err := stationView(row.ID, row.DisplayName, row.LegalName, row.AddressSource, row.MunicipalityCode, row.State,
			row.CurrentPointWkt, row.CurrentQuality, row.CurrentRevisionID, row.Address, cnpj, official)
		if err != nil {
			return nil, "", err
		}
		out = append(out, st)
	}
	return page(out, f.Limit, func(s application.Station) string { return s.ID })
}

// Nearby walks reviewed positions by distance with keyset pagination.
// References resolve in one bounded batch, like Search: a page costs at
// most two round trips, never one identifier plus one official lookup per
// row. Single-station reads keep the per-row helper.
func (r *Reader) Nearby(ctx context.Context, f application.NearbyFilter) ([]application.NearbyStation, string, error) {
	q := directory.New(r.pool)
	rows, err := q.NearbyStations(ctx, directory.NearbyStationsParams{
		Lon:          f.Lon,
		Lat:          f.Lat,
		RadiusM:      int32(f.RadiusM),
		HasCursor:    f.HasCursor,
		AfterDist:    f.AfterDist,
		AfterID:      f.AfterID,
		LimitPlusOne: int32(f.Limit + 1),
	})
	if err != nil {
		return nil, "", err
	}
	ids := make([]pgtype.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	references := map[pgtype.UUID]directory.SearchPageReferencesRow{}
	if len(ids) > 0 {
		refs, err := q.SearchPageReferences(ctx, ids)
		if err != nil {
			return nil, "", err
		}
		for _, ref := range refs {
			references[ref.StationID] = ref
		}
	}
	var out []application.NearbyStation
	for _, row := range rows {
		ref, ok := references[row.ID]
		if !ok {
			return nil, "", errors.New("read: incomplete page references")
		}
		var cnpj *string
		if ref.Cnpj != "" {
			value := ref.Cnpj
			cnpj = &value
		}
		var official *application.OfficialAnchor
		if ref.OfficialSource != "" {
			official = &application.OfficialAnchor{
				Source: ref.OfficialSource, DisplayName: kernel.PublicStationName(ref.OfficialDisplayName, ref.Cnpj),
				MunicipalityCode: textPtr(ref.OfficialMunicipality), State: textPtr(ref.OfficialState),
			}
			if ref.OfficialFinishedAt.Valid {
				finished := ref.OfficialFinishedAt.Time
				official.FinishedAt = &finished
			}
		}
		st, err := stationView(row.ID, row.DisplayName, row.LegalName, row.AddressSource, row.MunicipalityCode, row.State,
			row.CurrentPointWkt, row.CurrentQuality, row.CurrentRevisionID, row.Address, cnpj, official)
		if err != nil {
			return nil, "", err
		}
		dist, ok := row.DistanceM.(float64)
		if !ok {
			return nil, "", fmt.Errorf("read: bad distance %v", row.DistanceM)
		}
		out = append(out, application.NearbyStation{Station: st, DistanceM: dist})
	}
	return page(out, f.Limit, func(s application.NearbyStation) string {
		return strconv.FormatFloat(s.DistanceM, 'g', -1, 64) + ":" + s.ID
	})
}

// Detail loads one station with its active CNPJ.
func (r *Reader) Detail(ctx context.Context, id string) (application.Station, error) {
	uid, err := mustUUID(id)
	if err != nil {
		return application.Station{}, err
	}
	q := directory.New(r.pool)
	row, err := q.GetStation(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return application.Station{}, application.ErrUnknownStation
		}
		return application.Station{}, err
	}
	return r.station(ctx, q, row.ID, row.DisplayName, row.LegalName, row.AddressSource, row.MunicipalityCode, row.State,
		row.CurrentPointWkt, row.CurrentQuality, row.CurrentRevisionID, row.Address)
}

// page trims limit+1 rows to a page plus the next sort key.
func page[T any](items []T, limit int, key func(T) string) ([]T, string, error) {
	if len(items) <= limit {
		if items == nil {
			items = []T{}
		}
		return items, "", nil
	}
	return items[:limit], key(items[limit-1]), nil
}

// ByCNPJ resolves only an existing active identifier; it never runs intake.
func (r *Reader) ByCNPJ(ctx context.Context, raw string) (application.Station, error) {
	cnpj, err := kernel.ParseCNPJ(raw)
	if err != nil {
		return application.Station{}, application.ErrInvalidFilter
	}
	q := directory.New(r.pool)
	row, err := q.ResolveActiveIdentifier(ctx, directory.ResolveActiveIdentifierParams{Kind: "CNPJ", Value: cnpj.Normalized()})
	if errors.Is(err, pgx.ErrNoRows) {
		return application.Station{}, application.ErrUnknownStation
	}
	if err != nil {
		return application.Station{}, err
	}
	station, err := r.Detail(ctx, uuidString(row.ID))
	if err != nil {
		return application.Station{}, err
	}
	if station.CNPJNormalized == nil || *station.CNPJNormalized != cnpj.Normalized() {
		return application.Station{}, application.ErrUnknownStation
	}
	return station, nil
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
