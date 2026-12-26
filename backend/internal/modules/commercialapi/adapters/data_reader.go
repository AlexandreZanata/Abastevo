package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const MinBenchmarkStations = 5

var (
	ErrNotFound = errors.New("commercialapi: not found")
	ErrBadInput = errors.New("commercialapi: invalid parameter")
	validFuels  = map[string]bool{
		"ETHANOL": true, "GASOLINE_REGULAR": true, "GASOLINE_ADDITIVED": true,
		"DIESEL_S500": true, "DIESEL_S10": true, "CNG": true, "LPG_P13": true,
	}
	validStates = map[string]bool{
		"AC": true, "AL": true, "AP": true, "AM": true, "BA": true, "CE": true,
		"DF": true, "ES": true, "GO": true, "MA": true, "MT": true, "MS": true,
		"MG": true, "PA": true, "PB": true, "PR": true, "PE": true, "PI": true,
		"RJ": true, "RN": true, "RS": true, "RO": true, "RR": true, "SC": true,
		"SP": true, "SE": true, "TO": true,
	}
)

type Station struct {
	ID               string         `json:"station_id"`
	CNPJ             *string        `json:"cnpj_normalized"`
	DisplayName      string         `json:"display_name"`
	LegalName        *string        `json:"legal_name"`
	AddressSource    *string        `json:"address_source"`
	Address          map[string]any `json:"address"`
	MunicipalityCode *string        `json:"municipality_code"`
	State            *string        `json:"state"`
	Status           string         `json:"status"`
	LocationQuality  string         `json:"location_quality"`
	Coordinates      *Coords        `json:"coordinates"`
	CurrentRevision  *string        `json:"current_revision_id"`
	CreatedAt        *string        `json:"created_at,omitempty"`
	Attribution      string         `json:"attribution"`
}

type Coords struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

type NearbyStation struct {
	Station
	DistanceM float64 `json:"distance_m"`
}

type DatasetSummary struct {
	Key          string   `json:"key"`
	DisplayName  string   `json:"display_name"`
	RightsStatus string   `json:"rights_status"`
	Attribution  string   `json:"attribution"`
	SourceCodes  []string `json:"source_codes"`
	Description  string   `json:"description"`
}

type RevisionSummary struct {
	ID            string  `json:"revision_id"`
	SurveyStart   string  `json:"survey_week_start"`
	SurveyEnd     string  `json:"survey_week_end"`
	PublishedAt   *string `json:"published_at"`
	SourceURL     string  `json:"source_url"`
	SourceSHA256  string  `json:"source_checksum"`
	ParserVersion string  `json:"parser_version"`
	StationCount  int64   `json:"station_count"`
}

type OfficialPrice struct {
	Source          string `json:"source"`
	AmountMilliBRL  int64  `json:"amount_milli_brl"`
	Currency        string `json:"currency"`
	CollectedOn     string `json:"collected_on"`
	SurveyWeekStart string `json:"survey_week_start"`
	SurveyWeekEnd   string `json:"survey_week_end"`
	RevisionID      string `json:"revision_id"`
	SourceURL       string `json:"source_url"`
	SourceChecksum  string `json:"source_checksum"`
	RawPriceText    string `json:"raw_price_text"`
}

type PriceGroup struct {
	FuelProduct string `json:"fuel_product"`
	Unit        string `json:"unit"`
	Condition   struct {
		Kind        string  `json:"kind"`
		QualifierID *string `json:"qualifier_id"`
	} `json:"condition"`
	Official OfficialPrice `json:"official"`
}

type HistoryItem struct {
	RevisionID string `json:"revision_id"`
	// Current is false once a correction replaced the revision of this week.
	Current         bool   `json:"current"`
	SurveyWeekStart string `json:"survey_week_start"`
	SurveyWeekEnd   string `json:"survey_week_end"`
	CollectedOn     string `json:"collected_on"`
	FuelProduct     string `json:"fuel_product"`
	Unit            string `json:"unit"`
	AmountMilliBRL  int64  `json:"amount_milli_brl"`
	Currency        string `json:"currency"`
	SourceURL       string `json:"source_url"`
	SourceChecksum  string `json:"source_checksum"`
	RawPriceText    string `json:"raw_price_text"`
}

type BenchmarkItem struct {
	FuelProduct      string `json:"fuel_product"`
	Unit             string `json:"unit"`
	Readiness        string `json:"readiness"`
	StationCount     int64  `json:"station_count"`
	ObservationCount int64  `json:"observation_count"`
	MinimumStations  int    `json:"minimum_stations"`
	MeanMilliBRL     *int64 `json:"mean_milli_brl"`
	MinMilliBRL      *int64 `json:"min_milli_brl"`
	MaxMilliBRL      *int64 `json:"max_milli_brl"`
	SpreadMilliBRL   *int64 `json:"spread_milli_brl"`
	SumMilliBRL      *int64 `json:"sum_milli_brl"`
}

type BenchmarkResponse struct {
	Level           string          `json:"level"`
	Code            string          `json:"code"`
	RevisionID      *string         `json:"revision_id"`
	SurveyWeekStart *string         `json:"survey_week_start"`
	SurveyWeekEnd   *string         `json:"survey_week_end"`
	SourceURL       *string         `json:"source_url"`
	SourceChecksum  *string         `json:"source_checksum"`
	MinimumStations int             `json:"minimum_stations"`
	MethodVersion   string          `json:"method_version"`
	Attribution     string          `json:"attribution"`
	Items           []BenchmarkItem `json:"items"`
	GeneratedAt     string          `json:"generated_at"`
}

type RankingItem struct {
	StationID        string  `json:"station_id"`
	DisplayName      string  `json:"display_name"`
	MunicipalityCode *string `json:"municipality_code"`
	State            *string `json:"state"`
	AmountMilliBRL   int64   `json:"amount_milli_brl"`
	Currency         string  `json:"currency"`
	Unit             string  `json:"unit"`
	CollectedOn      string  `json:"collected_on"`
}

type DataReader struct {
	Pool         *pgxpool.Pool
	Cache        *ResponseCache
	Now          func() time.Time
	StrictRights bool
}

func (r *DataReader) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

// CheckSourceRights enforces immediate WITHDRAWN blocking (BR-API-013).
func (r *DataReader) CheckSourceRights(ctx context.Context, sourceCode string) (string, error) {
	var status string
	err := r.Pool.QueryRow(ctx, `
		SELECT status
		FROM enterprise_data_source_reviews
		WHERE source_code = $1
		ORDER BY recorded_at DESC, revision DESC
		LIMIT 1
	`, sourceCode).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		if r.StrictRights {
			return "RIGHTS_PENDING", ErrRightsWithdrawn
		}
		return "RIGHTS_PENDING", nil
	}
	if err != nil {
		return "", ErrUnavailable
	}
	if status == "WITHDRAWN" {
		if r.Cache != nil {
			r.Cache.Clear()
		}
		return status, ErrRightsWithdrawn
	}
	if r.StrictRights && status != "APPROVED" {
		return status, ErrRightsWithdrawn
	}
	return status, nil
}

// CacheVersion names what every cached answer depends on: the published ANP
// revisions and the rights of both sources. A correction of any week and a
// withdrawal change it, so answers already cached stop at once (BR-API-013).
func (r *DataReader) CacheVersion(ctx context.Context) (string, error) {
	var version string
	err := r.Pool.QueryRow(ctx, `
		SELECT coalesce((
			SELECT r.id::text
			FROM official_current_revisions c
			JOIN official_revisions r ON r.id = c.revision_id
			WHERE r.status = 'published'
			ORDER BY r.survey_end DESC, r.survey_start DESC, r.published_at DESC, r.id DESC
			LIMIT 1
		), 'none') || coalesce((
			SELECT max(switched_at)::text FROM official_current_revisions
		), '') || coalesce((
			SELECT string_agg(source_code || status, '' ORDER BY source_code)
			FROM (
				SELECT DISTINCT ON (source_code) source_code, status
				FROM enterprise_data_source_reviews
				WHERE source_code IN ('S-ESP-01', 'S-ESP-02')
				ORDER BY source_code, recorded_at DESC, revision DESC
			) AS latest
		), '')
	`).Scan(&version)
	if err != nil {
		return "", ErrUnavailable
	}
	return version, nil
}

func (r *DataReader) Datasets(ctx context.Context) ([]DatasetSummary, error) {
	regStatus, regErr := r.CheckSourceRights(ctx, "S-ESP-01")
	if regErr != nil && !errors.Is(regErr, ErrRightsWithdrawn) {
		return nil, regErr
	}
	priceStatus, priceErr := r.CheckSourceRights(ctx, "S-ESP-02")
	if priceErr != nil && !errors.Is(priceErr, ErrRightsWithdrawn) {
		return nil, priceErr
	}
	if regStatus == "" {
		regStatus = "WITHDRAWN"
	}
	if priceStatus == "" {
		priceStatus = "WITHDRAWN"
	}
	return []DatasetSummary{
		{
			Key: "anp-stations-registry", DisplayName: "Cadastro de Postos ANP",
			RightsStatus: regStatus, Attribution: domain.ANPAttribution,
			SourceCodes: []string{"S-ESP-01"},
			Description: "Postos varejistas, CNPJ, bandeira, endereço e localização com proveniência.",
		},
		{
			Key: "anp-official-prices", DisplayName: "Preços Oficiais Semanais ANP",
			RightsStatus: priceStatus, Attribution: domain.ANPAttribution,
			SourceCodes: []string{"S-ESP-02"},
			Description: "Série histórica semanal por posto e benchmarks regionais em milli-BRL exato.",
		},
	}, nil
}

// Revisions lists the current revision of each survey week, newest first. The
// position after is "survey_end|survey_start|id", the whole sort key: revision
// IDs are random, so an ID alone does not say where its week stands.
func (r *DataReader) Revisions(ctx context.Context, limit int, after string) ([]RevisionSummary, string, error) {
	if _, err := r.CheckSourceRights(ctx, "S-ESP-02"); err != nil {
		return nil, "", err
	}
	position := []string{"", "", ""}
	if after != "" {
		if position = strings.Split(after, "|"); len(position) != 3 {
			return nil, "", ErrBadInput
		}
	}
	rows, err := r.Pool.Query(ctx, `
		SELECT r.id, r.survey_start, r.survey_end, r.published_at,
		       run.source_url, run.source_checksum, run.parser_version,
		       coalesce(w.station_count, (SELECT count(DISTINCT p.station_id)
		           FROM official_station_prices p WHERE p.revision_id = r.id))::bigint AS station_count
		FROM official_current_revisions c
		JOIN official_revisions r ON r.id = c.revision_id
		JOIN official_import_runs run ON run.id = r.import_run_id
		LEFT JOIN official_city_week_sources w ON w.revision_id = r.id
		WHERE r.status = 'published'
		  AND ($1 = '' OR (r.survey_end, r.survey_start, r.id) <
		       (NULLIF($1, '')::date, NULLIF($2, '')::date, NULLIF($3, '')::uuid))
		ORDER BY r.survey_end DESC, r.survey_start DESC, r.id DESC
		LIMIT $4
	`, position[0], position[1], position[2], limit+1)
	if err != nil {
		return nil, "", ErrUnavailable
	}
	defer rows.Close()
	items := make([]RevisionSummary, 0)
	for rows.Next() {
		var id pgtype.UUID
		var start, end pgtype.Date
		var pub pgtype.Timestamptz
		var rev RevisionSummary
		if err := rows.Scan(&id, &start, &end, &pub, &rev.SourceURL, &rev.SourceSHA256, &rev.ParserVersion, &rev.StationCount); err != nil {
			return nil, "", ErrUnavailable
		}
		rev.ID = id.String()
		rev.SurveyStart = start.Time.Format("2006-01-02")
		rev.SurveyEnd = end.Time.Format("2006-01-02")
		if pub.Valid {
			p := pub.Time.UTC().Format(time.RFC3339)
			rev.PublishedAt = &p
		}
		items = append(items, rev)
	}
	if rows.Err() != nil {
		return nil, "", ErrUnavailable
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = last.SurveyEnd + "|" + last.SurveyStart + "|" + last.ID
	}
	return items, next, nil
}

func scanStation(row pgx.Row, includeCreated bool, extra ...any) (Station, error) {
	var id pgtype.UUID
	var legal, addrSrc, muni, state, cnpj, quality, revID, wkt pgtype.Text
	var addrRaw []byte
	var created time.Time
	var st Station
	targets := []any{&id, &st.DisplayName, &legal, &addrSrc, &addrRaw, &muni, &state, &st.Status, &wkt, &quality, &revID, &cnpj}
	if includeCreated {
		targets = append(targets, &created)
	}
	targets = append(targets, extra...)
	if err := row.Scan(targets...); err != nil {
		return Station{}, err
	}
	st.ID = id.String()
	st.Attribution = domain.ANPAttribution
	if v := strings.TrimSpace(kernel.PublicStationLegalName(legal.String)); v != "" {
		st.LegalName = &v
	}
	if addrSrc.Valid {
		v := addrSrc.String
		st.AddressSource = &v
	}
	if muni.Valid {
		v := muni.String
		st.MunicipalityCode = &v
	}
	if state.Valid {
		v := strings.TrimSpace(state.String)
		st.State = &v
	}
	if cnpj.Valid && cnpj.String != "" {
		v := cnpj.String
		st.CNPJ = &v
	}
	// Official names of one-person companies often carry a CPF (B-BR-017).
	st.DisplayName = kernel.PublicStationName(st.DisplayName, cnpj.String)
	if revID.Valid {
		v := revID.String
		st.CurrentRevision = &v
	}
	st.LocationQuality = "unknown"
	if quality.Valid && quality.String != "" {
		st.LocationQuality = quality.String
	}
	st.Address = map[string]any{}
	if len(addrRaw) > 0 {
		_ = json.Unmarshal(addrRaw, &st.Address)
	}
	if wkt.Valid && strings.HasPrefix(wkt.String, "POINT(") {
		var lon, lat float64
		if _, err := fmt.Sscanf(wkt.String, "POINT(%f %f)", &lon, &lat); err == nil {
			st.Coordinates = &Coords{Lat: lat, Lon: lon}
		}
	}
	if includeCreated && !created.IsZero() {
		ts := created.UTC().Format(time.RFC3339)
		st.CreatedAt = &ts
	}
	return st, nil
}

// listedStation leaves the suspended and revoked stations out of the lists and
// of the figures computed with them (B-BR-D13). A station keeps its own routes
// and its row in the change feed.
const listedStation = `s.status NOT IN ('suspended', 'revoked')`

func (r *DataReader) SearchStations(ctx context.Context, state, municipality, q string, limit int, afterID string) ([]Station, string, error) {
	if _, err := r.CheckSourceRights(ctx, "S-ESP-01"); err != nil {
		return nil, "", err
	}
	if state != "" && !validStates[state] {
		return nil, "", ErrBadInput
	}
	rows, err := r.Pool.Query(ctx, `
		SELECT s.id, s.display_name, s.legal_name, s.address_source, s.address,
		       s.municipality_code, s.state, s.status,
		       ST_AsText(s.current_point), s.current_quality, s.current_revision_id::text,
		       (SELECT i.normalized_value FROM directory_identifiers i
		         WHERE i.station_id = s.id AND i.kind = 'CNPJ' AND i.valid_to IS NULL LIMIT 1),
		       s.created_at
		FROM directory_stations s
		WHERE `+listedStation+`
		  AND ($1 = '' OR s.state = $1)
		  AND ($2 = '' OR s.municipality_code = $2)
		  AND ($3 = '' OR s.public_search_name ILIKE '%' || $3 || '%')
		  AND ($4 = '' OR s.id > NULLIF($4, '')::uuid)
		ORDER BY s.id ASC
		LIMIT $5
	`, pgx.QueryExecModeCacheDescribe, state, municipality, q, afterID, limit+1)
	if err != nil {
		return nil, "", ErrUnavailable
	}
	defer rows.Close()
	items := make([]Station, 0)
	for rows.Next() {
		st, err := scanStation(rows, true)
		if err != nil {
			return nil, "", ErrUnavailable
		}
		items = append(items, st)
	}
	if rows.Err() != nil {
		return nil, "", ErrUnavailable
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = items[limit-1].ID
	}
	return items, next, nil
}

func (r *DataReader) StationByID(ctx context.Context, id string) (Station, error) {
	if _, err := r.CheckSourceRights(ctx, "S-ESP-01"); err != nil {
		return Station{}, err
	}
	sid, err := parseUUID(id)
	if err != nil {
		return Station{}, ErrBadInput
	}
	row := r.Pool.QueryRow(ctx, `
		SELECT s.id, s.display_name, s.legal_name, s.address_source, s.address,
		       s.municipality_code, s.state, s.status,
		       ST_AsText(s.current_point), s.current_quality, s.current_revision_id::text,
		       (SELECT i.normalized_value FROM directory_identifiers i
		         WHERE i.station_id = s.id AND i.kind = 'CNPJ' AND i.valid_to IS NULL LIMIT 1),
		       s.created_at
		FROM directory_stations s
		WHERE s.id = $1
	`, sid)
	st, err := scanStation(row, true)
	if errors.Is(err, pgx.ErrNoRows) {
		return Station{}, ErrNotFound
	}
	if err != nil {
		return Station{}, ErrUnavailable
	}
	return st, nil
}

func (r *DataReader) StationByCNPJ(ctx context.Context, cnpj string) (Station, error) {
	if _, err := r.CheckSourceRights(ctx, "S-ESP-01"); err != nil {
		return Station{}, err
	}
	if len(cnpj) != 14 {
		return Station{}, ErrBadInput
	}
	row := r.Pool.QueryRow(ctx, `
		SELECT s.id, s.display_name, s.legal_name, s.address_source, s.address,
		       s.municipality_code, s.state, s.status,
		       ST_AsText(s.current_point), s.current_quality, s.current_revision_id::text,
		       i.normalized_value,
		       s.created_at
		FROM directory_identifiers i
		JOIN directory_stations s ON s.id = i.station_id
		WHERE i.kind = 'CNPJ' AND i.normalized_value = $1 AND i.valid_to IS NULL
	`, cnpj)
	st, err := scanStation(row, true)
	if errors.Is(err, pgx.ErrNoRows) {
		return Station{}, ErrNotFound
	}
	if err != nil {
		return Station{}, ErrUnavailable
	}
	return st, nil
}

// NearbyStations executes a PostGIS radius search. Raw lat/lon never leaves this call.
func (r *DataReader) NearbyStations(ctx context.Context, lat, lon float64, radiusM, limit int, hasCursor bool, afterDist float64, afterID string) ([]NearbyStation, string, error) {
	if _, err := r.CheckSourceRights(ctx, "S-ESP-01"); err != nil {
		return nil, "", err
	}
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 || radiusM < 100 || radiusM > 15000 {
		return nil, "", ErrBadInput
	}
	rows, err := r.Pool.Query(ctx, `
		SELECT s.id, s.display_name, s.legal_name, s.address_source, s.address,
		       s.municipality_code, s.state, s.status,
		       ST_AsText(s.current_point), s.current_quality, s.current_revision_id::text,
		       (SELECT i.normalized_value FROM directory_identifiers i
		         WHERE i.station_id = s.id AND i.kind = 'CNPJ' AND i.valid_to IS NULL LIMIT 1),
		       ST_Distance(s.current_point, ST_SetSRID(ST_MakePoint($1::float8, $2::float8), 4326)::geography) AS distance_m
		FROM directory_stations s
		WHERE s.current_point IS NOT NULL AND `+listedStation+`
		  AND ST_DWithin(s.current_point, ST_SetSRID(ST_MakePoint($1::float8, $2::float8), 4326)::geography, $3::int)
		  AND ($4::boolean = FALSE OR
		       ST_Distance(s.current_point, ST_SetSRID(ST_MakePoint($1::float8, $2::float8), 4326)::geography) > $5::float8 OR
		       (ST_Distance(s.current_point, ST_SetSRID(ST_MakePoint($1::float8, $2::float8), 4326)::geography) = $5::float8 AND s.id::text > $6::text))
		ORDER BY distance_m ASC, s.id::text ASC
		LIMIT $7
	`, lon, lat, radiusM, hasCursor, afterDist, afterID, limit+1)
	if err != nil {
		return nil, "", ErrUnavailable
	}
	defer rows.Close()
	items := make([]NearbyStation, 0)
	for rows.Next() {
		var dist float64
		st, err := scanStation(rows, false, &dist)
		if err != nil {
			return nil, "", ErrUnavailable
		}
		items = append(items, NearbyStation{Station: st, DistanceM: dist})
	}
	if rows.Err() != nil {
		return nil, "", ErrUnavailable
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		// Every digit: a rounded distance repeats this row or skips its equals.
		next = strconv.FormatFloat(last.DistanceM, 'f', -1, 64) + ":" + last.ID
	}
	return items, next, nil
}

// StationChanges returns every station in the order in which it was created or,
// for one that an operator put back in the lists (B-BR-D14), put back: a client
// that has it as delisted learns the new status.
func (r *DataReader) StationChanges(ctx context.Context, since time.Time, state string, limit int, hasCursor bool, afterAt time.Time, afterID string) ([]Station, string, error) {
	if _, err := r.CheckSourceRights(ctx, "S-ESP-01"); err != nil {
		return nil, "", err
	}
	if state != "" && !validStates[state] {
		return nil, "", ErrBadInput
	}
	rows, err := r.Pool.Query(ctx, `
		WITH put_back AS (
			SELECT target_id, max(at) AS at FROM admin_audit_events
			WHERE action = 'admin.station.reactivate' AND target_type = 'station'
			GROUP BY target_id
		)
		SELECT s.id, s.display_name, s.legal_name, s.address_source, s.address,
		       s.municipality_code, s.state, s.status,
		       ST_AsText(s.current_point), s.current_quality, s.current_revision_id::text,
		       (SELECT i.normalized_value FROM directory_identifiers i
		         WHERE i.station_id = s.id AND i.kind = 'CNPJ' AND i.valid_to IS NULL LIMIT 1),
		       s.created_at, changed.at
		FROM directory_stations s
		LEFT JOIN put_back b ON b.target_id = s.id::text
		CROSS JOIN LATERAL (SELECT GREATEST(s.created_at, b.at) AS at) changed
		WHERE changed.at >= $1
		  AND ($2 = '' OR s.state = $2)
		  AND ($3::boolean = FALSE OR (changed.at, s.id::text) > ($4::timestamptz, $5::text))
		ORDER BY changed.at ASC, s.id::text ASC
		LIMIT $6
	`, since.UTC(), state, hasCursor, afterAt.UTC(), afterID, limit+1)
	if err != nil {
		return nil, "", ErrUnavailable
	}
	defer rows.Close()
	items := make([]Station, 0)
	next, position := "", "" // of the last row of the page
	for rows.Next() {
		var changed time.Time
		st, err := scanStation(rows, true, &changed)
		if err != nil {
			return nil, "", ErrUnavailable
		}
		// One row more than the page says that there is another page.
		if len(items) == limit {
			next = position
			break
		}
		items = append(items, st)
		// Every digit: one import creates many stations in the same second.
		position = changed.UTC().Format(time.RFC3339Nano) + "|" + st.ID
	}
	if rows.Err() != nil {
		return nil, "", ErrUnavailable
	}
	return items, next, nil
}

// StationPrices returns the ANP prices of one station in the newest survey week
// whose current sheet has it.
func (r *DataReader) StationPrices(ctx context.Context, stationID, fuel string) ([]PriceGroup, error) {
	if _, err := r.CheckSourceRights(ctx, "S-ESP-02"); err != nil {
		return nil, err
	}
	sid, err := parseUUID(stationID)
	if err != nil {
		return nil, ErrBadInput
	}
	if fuel != "" && !validFuels[fuel] {
		return nil, ErrBadInput
	}
	var exists bool
	if err := r.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM directory_stations WHERE id = $1)`, sid).Scan(&exists); err != nil {
		return nil, ErrUnavailable
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := r.Pool.Query(ctx, `
		WITH latest AS (
			SELECT c.revision_id
			FROM official_station_prices p
			JOIN official_current_revisions c ON c.revision_id = p.revision_id
			WHERE p.station_id = $1
			  -- Older than twelve survey weeks is history (B-BR-HIST-10).
			  AND p.collected_on >= (SELECT max(survey_start) - 77 FROM official_current_revisions)
			ORDER BY p.collected_on DESC
			LIMIT 1
		)
		SELECT p.fuel_product, p.unit, p.amount_milli_brl, p.collected_on,
		       rv.survey_start, rv.survey_end, p.revision_id,
		       run.source_url, run.source_checksum, p.raw_price_text
		FROM latest
		JOIN official_revisions rv ON rv.id = latest.revision_id AND rv.status = 'published'
		JOIN official_import_runs run ON run.id = rv.import_run_id
		JOIN official_station_prices p ON p.revision_id = rv.id
		WHERE p.station_id = $1
		  AND p.collected_on BETWEEN rv.survey_start AND rv.survey_end
		  AND ($2 = '' OR p.fuel_product = $2)
		ORDER BY p.fuel_product ASC, p.unit ASC, p.collected_on DESC, p.id ASC
	`, sid, fuel)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer rows.Close()
	items := make([]PriceGroup, 0)
	for rows.Next() {
		var pg PriceGroup
		var collected, start, end pgtype.Date
		var revID pgtype.UUID
		if err := rows.Scan(&pg.FuelProduct, &pg.Unit, &pg.Official.AmountMilliBRL, &collected,
			&start, &end, &revID, &pg.Official.SourceURL, &pg.Official.SourceChecksum, &pg.Official.RawPriceText); err != nil {
			return nil, ErrUnavailable
		}
		pg.Condition.Kind = "STANDARD"
		pg.Official.Source = "ANP"
		pg.Official.Currency = "BRL"
		pg.Official.CollectedOn = collected.Time.Format("2006-01-02")
		pg.Official.SurveyWeekStart = start.Time.Format("2006-01-02")
		pg.Official.SurveyWeekEnd = end.Time.Format("2006-01-02")
		pg.Official.RevisionID = revID.String()
		items = append(items, pg)
	}
	if rows.Err() != nil {
		return nil, ErrUnavailable
	}
	return items, nil
}

// StationHistory enforces the caller plan's history depth floor (BR-API-012).
func (r *DataReader) StationHistory(ctx context.Context, stationID, fuel, fromDate, toDate, planFloor string, limit int, hasCursor bool, afterDate, afterID string) ([]HistoryItem, string, *string, error) {
	if _, err := r.CheckSourceRights(ctx, "S-ESP-02"); err != nil {
		return nil, "", nil, err
	}
	sid, err := parseUUID(stationID)
	if err != nil {
		return nil, "", nil, ErrBadInput
	}
	if fuel != "" && !validFuels[fuel] {
		return nil, "", nil, ErrBadInput
	}
	var exists bool
	if err := r.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM directory_stations WHERE id = $1)`, sid).Scan(&exists); err != nil {
		return nil, "", nil, ErrUnavailable
	}
	if !exists {
		return nil, "", nil, ErrNotFound
	}
	effectiveFrom := fromDate
	if planFloor != "" && (effectiveFrom == "" || effectiveFrom < planFloor) {
		effectiveFrom = planFloor
	}
	var floorOut *string
	if planFloor != "" {
		f := planFloor
		floorOut = &f
	}
	rows, err := r.Pool.Query(ctx, `
		SELECT p.id, p.revision_id, coalesce(c.revision_id = rv.id, false),
		       rv.survey_start, rv.survey_end, p.collected_on,
		       p.fuel_product, p.unit, p.amount_milli_brl, run.source_url, run.source_checksum, p.raw_price_text
		FROM official_station_prices p
		JOIN official_revisions rv ON rv.id = p.revision_id
		JOIN official_import_runs run ON run.id = rv.import_run_id
		LEFT JOIN official_current_revisions c
		  ON c.survey_start = rv.survey_start AND c.survey_end = rv.survey_end
		WHERE p.station_id = $1
		  AND rv.status = 'published'
		  AND ($2 = '' OR p.fuel_product = $2)
		  AND ($3 = '' OR p.collected_on >= NULLIF($3, '')::date)
		  AND ($4 = '' OR p.collected_on <= NULLIF($4, '')::date)
		  AND ($5::boolean = FALSE OR (p.collected_on, p.id::text) < (NULLIF($6, '')::date, $7))
		ORDER BY p.collected_on DESC, p.id::text DESC
		LIMIT $8
	`, sid, fuel, effectiveFrom, toDate, hasCursor, afterDate, afterID, limit+1)
	if err != nil {
		return nil, "", nil, ErrUnavailable
	}
	defer rows.Close()
	type rowItem struct {
		id string
		it HistoryItem
	}
	rawItems := make([]rowItem, 0)
	for rows.Next() {
		var pid, revID pgtype.UUID
		var start, end, collected pgtype.Date
		var it HistoryItem
		if err := rows.Scan(&pid, &revID, &it.Current, &start, &end, &collected,
			&it.FuelProduct, &it.Unit, &it.AmountMilliBRL, &it.SourceURL, &it.SourceChecksum, &it.RawPriceText); err != nil {
			return nil, "", nil, ErrUnavailable
		}
		it.RevisionID = revID.String()
		it.SurveyWeekStart = start.Time.Format("2006-01-02")
		it.SurveyWeekEnd = end.Time.Format("2006-01-02")
		it.CollectedOn = collected.Time.Format("2006-01-02")
		it.Currency = "BRL"
		rawItems = append(rawItems, rowItem{id: pid.String(), it: it})
	}
	if rows.Err() != nil {
		return nil, "", nil, ErrUnavailable
	}
	next := ""
	if len(rawItems) > limit {
		rawItems = rawItems[:limit]
		last := rawItems[limit-1]
		next = last.it.CollectedOn + ":" + last.id
	}
	out := make([]HistoryItem, 0, len(rawItems))
	for _, ri := range rawItems {
		out = append(out, ri.it)
	}
	return out, next, floorOut, nil
}

// Benchmark computes exact integer milli-BRL statistics with >= 5 station floor (BR-API-009).
func (r *DataReader) Benchmark(ctx context.Context, level, code, fuel, revisionID string) (BenchmarkResponse, error) {
	if _, err := r.CheckSourceRights(ctx, "S-ESP-02"); err != nil {
		return BenchmarkResponse{}, err
	}
	if level == "state" && !validStates[code] {
		return BenchmarkResponse{}, ErrBadInput
	}
	if level == "municipality" && len(code) != 7 {
		return BenchmarkResponse{}, ErrBadInput
	}
	if fuel != "" && !validFuels[fuel] {
		return BenchmarkResponse{}, ErrBadInput
	}
	resp := BenchmarkResponse{
		Level:           level,
		Code:            code,
		MinimumStations: MinBenchmarkStations,
		MethodVersion:   "abastevo-metrics-v1",
		Attribution:     domain.ANPAttribution,
		Items:           make([]BenchmarkItem, 0),
		GeneratedAt:     r.now().Format(time.RFC3339),
	}
	var rev pgtype.UUID
	var start, end pgtype.Date
	var srcURL, srcSHA string
	// A past week has rows only of the sellers that are in the directory today.
	// Its averages were counted from every seller of the sheet (B-BR-HIST-04).
	var incomplete bool
	const incompleteWeek = `run.error_summary ? 'unlisted'
			AND EXISTS (SELECT 1 FROM official_city_week_sources w WHERE w.revision_id = rv.id)`
	var err error
	if revisionID != "" {
		rev, err = parseUUID(revisionID)
		if err != nil {
			return BenchmarkResponse{}, ErrBadInput
		}
		err = r.Pool.QueryRow(ctx, `
			SELECT rv.id, rv.survey_start, rv.survey_end, run.source_url, run.source_checksum, `+incompleteWeek+`
			FROM official_revisions rv
			JOIN official_import_runs run ON run.id = rv.import_run_id
			WHERE rv.id = $1 AND rv.status = 'published'
		`, rev).Scan(&rev, &start, &end, &srcURL, &srcSHA, &incomplete)
	} else {
		err = r.Pool.QueryRow(ctx, `
			SELECT rv.id, rv.survey_start, rv.survey_end, run.source_url, run.source_checksum, `+incompleteWeek+`
			FROM official_current_revisions c
			JOIN official_revisions rv ON rv.id = c.revision_id
			JOIN official_import_runs run ON run.id = rv.import_run_id
			WHERE rv.status = 'published'
			ORDER BY rv.survey_end DESC, rv.survey_start DESC, rv.published_at DESC, rv.id DESC
			LIMIT 1
		`).Scan(&rev, &start, &end, &srcURL, &srcSHA, &incomplete)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return resp, nil
	}
	if err != nil {
		return BenchmarkResponse{}, ErrUnavailable
	}
	rid := rev.String()
	ws := start.Time.Format("2006-01-02")
	we := end.Time.Format("2006-01-02")
	resp.RevisionID = &rid
	resp.SurveyWeekStart = &ws
	resp.SurveyWeekEnd = &we
	resp.SourceURL = &srcURL
	resp.SourceChecksum = &srcSHA

	geoClause := "s.state = $2"
	if level == "municipality" {
		geoClause = "s.municipality_code = $2"
	}
	fuelClause := ""
	args := []any{rev, code}
	if fuel != "" {
		fuelClause = "AND p.fuel_product = $3"
		args = append(args, fuel)
	}
	query := fmt.Sprintf(`
		WITH ranked AS (
			SELECT p.station_id, p.fuel_product, p.unit, p.amount_milli_brl,
			       row_number() OVER (
			           PARTITION BY p.station_id, p.fuel_product, p.unit
			           ORDER BY p.collected_on DESC, p.id ASC
			       ) AS rn,
			       count(*) OVER (PARTITION BY p.fuel_product, p.unit) AS observation_count
			FROM official_station_prices p
			JOIN directory_stations s ON s.id = p.station_id
			WHERE p.revision_id = $1
			  AND `+listedStation+`
			  AND %s
			  %s
		)
		SELECT fuel_product, unit,
		       count(*)::bigint AS station_count,
		       max(observation_count)::bigint AS obs_count,
		       sum(amount_milli_brl)::bigint AS sum_milli,
		       min(amount_milli_brl)::bigint AS min_milli,
		       max(amount_milli_brl)::bigint AS max_milli
		FROM ranked
		WHERE rn = 1
		GROUP BY fuel_product, unit
		ORDER BY fuel_product ASC, unit ASC
	`, geoClause, fuelClause)
	if incomplete {
		if query, args, err = cityWeekBenchmark(rev, level, code, fuel); err != nil {
			return BenchmarkResponse{}, ErrBadInput
		}
	}

	rows, err := r.Pool.Query(ctx, query, args...)
	if err != nil {
		return BenchmarkResponse{}, ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		var it BenchmarkItem
		var sumV, minV, maxV int64
		if err := rows.Scan(&it.FuelProduct, &it.Unit, &it.StationCount, &it.ObservationCount, &sumV, &minV, &maxV); err != nil {
			return BenchmarkResponse{}, ErrUnavailable
		}
		it.MinimumStations = MinBenchmarkStations
		if it.StationCount < MinBenchmarkStations {
			it.Readiness = "INSUFFICIENT_SAMPLE"
		} else {
			it.Readiness = "AVAILABLE"
			mean := (sumV + it.StationCount/2) / it.StationCount
			spread := maxV - minV
			it.MeanMilliBRL = &mean
			it.MinMilliBRL = &minV
			it.MaxMilliBRL = &maxV
			it.SpreadMilliBRL = &spread
			it.SumMilliBRL = &sumV
		}
		resp.Items = append(resp.Items, it)
	}
	if rows.Err() != nil {
		return BenchmarkResponse{}, ErrUnavailable
	}
	return resp, nil
}

// cityWeekBenchmark reads a place from the stored averages of its cities. The
// first two digits of a municipality code are the state.
func cityWeekBenchmark(rev pgtype.UUID, level, code, fuel string) (string, []any, error) {
	from, to := code, code
	if level == "state" {
		prefix, ok := municipalities.StateCode(code)
		if !ok {
			return "", nil, ErrBadInput
		}
		from, to = prefix+"00000", prefix+"99999"
	}
	return `
		SELECT fuel_product, unit,
		       sum(station_count)::bigint,
		       sum(observation_count)::bigint,
		       sum(sum_milli_brl)::bigint,
		       min(min_milli_brl)::bigint,
		       max(max_milli_brl)::bigint
		FROM official_city_weeks
		WHERE revision_id = $1
		  AND municipality_code BETWEEN $2 AND $3
		  AND ($4 = '' OR fuel_product = $4)
		GROUP BY fuel_product, unit
		ORDER BY fuel_product ASC, unit ASC
	`, []any{rev, from, to, fuel}, nil
}

// Ranking returns the lowest priced stations in the latest published ANP revision.
func (r *DataReader) Ranking(ctx context.Context, fuel, state, municipality string, limit int) (map[string]any, error) {
	if _, err := r.CheckSourceRights(ctx, "S-ESP-02"); err != nil {
		return nil, err
	}
	if !validFuels[fuel] {
		return nil, ErrBadInput
	}
	if state != "" && !validStates[state] {
		return nil, ErrBadInput
	}
	out := map[string]any{
		"fuel_product": fuel,
		"items":        []RankingItem{},
		"attribution":  domain.ANPAttribution,
		"generated_at": r.now().Format(time.RFC3339),
	}
	var rev pgtype.UUID
	var start, end pgtype.Date
	var srcURL, srcSHA string
	err := r.Pool.QueryRow(ctx, `
		SELECT rv.id, rv.survey_start, rv.survey_end, run.source_url, run.source_checksum
		FROM official_current_revisions c
		JOIN official_revisions rv ON rv.id = c.revision_id
		JOIN official_import_runs run ON run.id = rv.import_run_id
		WHERE rv.status = 'published'
		ORDER BY rv.survey_end DESC, rv.survey_start DESC, rv.published_at DESC, rv.id DESC
		LIMIT 1
	`).Scan(&rev, &start, &end, &srcURL, &srcSHA)
	if errors.Is(err, pgx.ErrNoRows) {
		out["revision_id"] = nil
		out["survey_week_start"] = nil
		out["survey_week_end"] = nil
		out["source_url"] = nil
		out["source_checksum"] = nil
		return out, nil
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	out["revision_id"] = rev.String()
	out["survey_week_start"] = start.Time.Format("2006-01-02")
	out["survey_week_end"] = end.Time.Format("2006-01-02")
	out["source_url"] = srcURL
	out["source_checksum"] = srcSHA

	rows, err := r.Pool.Query(ctx, `
		WITH per_station AS (
			SELECT DISTINCT ON (p.station_id)
			       p.station_id, s.display_name, s.municipality_code, s.state,
			       p.amount_milli_brl, p.unit, p.collected_on
			FROM official_station_prices p
			JOIN directory_stations s ON s.id = p.station_id
			WHERE p.revision_id = $1
			  AND `+listedStation+`
			  AND p.fuel_product = $2
			  AND ($3 = '' OR s.state = $3)
			  AND ($4 = '' OR s.municipality_code = $4)
			ORDER BY p.station_id, p.collected_on DESC, p.id ASC
		)
		SELECT station_id, display_name, municipality_code, state, amount_milli_brl, unit, collected_on
		FROM per_station
		ORDER BY amount_milli_brl ASC, station_id ASC
		LIMIT $5
	`, rev, fuel, state, municipality, limit)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer rows.Close()
	items := make([]RankingItem, 0)
	for rows.Next() {
		var sid pgtype.UUID
		var muni, st pgtype.Text
		var col pgtype.Date
		var it RankingItem
		if err := rows.Scan(&sid, &it.DisplayName, &muni, &st, &it.AmountMilliBRL, &it.Unit, &col); err != nil {
			return nil, ErrUnavailable
		}
		it.StationID = sid.String()
		it.DisplayName = kernel.PublicStationName(it.DisplayName, "")
		it.Currency = "BRL"
		it.CollectedOn = col.Time.Format("2006-01-02")
		if muni.Valid {
			v := muni.String
			it.MunicipalityCode = &v
		}
		if st.Valid {
			v := strings.TrimSpace(st.String)
			it.State = &v
		}
		items = append(items, it)
	}
	if rows.Err() != nil {
		return nil, ErrUnavailable
	}
	out["items"] = items
	return out, nil
}
