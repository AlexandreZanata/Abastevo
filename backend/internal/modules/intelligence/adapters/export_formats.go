package adapters

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters/lists"
	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	AccountingCompetenceCSVKind = "fin.accounting_competence.csv"
	AccountingCashCSVKind       = "fin.accounting_cash.csv"
	TripLogbookPDFKind          = "rpt.trip_logbook.pdf"
	FuelingStatementPDFKind     = "rpt.fueling_statement.pdf"
	PeriodSummaryPDFKind        = "rpt.period_summary.pdf"
	FullOrganizationZIPKind     = "org.full_export.zip"
)

type f6ExportSpec struct {
	kind       string
	permission permissions.Permission
	mediaType  string
}

var f6ExportSpecs = []f6ExportSpec{
	{kind: AccountingCompetenceCSVKind, permission: permissions.Permission("exp.expense.read"), mediaType: "text/csv"},
	{kind: AccountingCashCSVKind, permission: permissions.Permission("exp.expense.read"), mediaType: "text/csv"},
	{kind: TripLogbookPDFKind, permission: permissions.Permission("trip.trip.read"), mediaType: "application/pdf"},
	{kind: FuelingStatementPDFKind, permission: permissions.Permission("fuel.fueling.read"), mediaType: "application/pdf"},
	{kind: PeriodSummaryPDFKind, permission: permissions.Permission("kpi.dashboard.read"), mediaType: "application/pdf"},
	{kind: FullOrganizationZIPKind, permission: permissions.Permission("audit.event.read"), mediaType: "application/zip"},
}

type f6ExportFormat struct {
	spec       f6ExportSpec
	pool       *pgxpool.Pool
	requesters lists.Requesters
}

var _ exportapp.Format = f6ExportFormat{}

// ExportFormats composes the Phase F6 export formats (accounting CSV,
// deterministic operational/financial PDFs, and full organization ZIP).
func ExportFormats(pool *pgxpool.Pool, requesters lists.Requesters) []exportapp.Format {
	out := make([]exportapp.Format, 0, len(f6ExportSpecs))
	for _, spec := range f6ExportSpecs {
		out = append(out, f6ExportFormat{spec: spec, pool: pool, requesters: requesters})
	}
	return out
}

func (f f6ExportFormat) Kind() string                           { return f.spec.kind }
func (f f6ExportFormat) ReadPermission() permissions.Permission { return f.spec.permission }
func (f f6ExportFormat) MediaType() string                      { return f.spec.mediaType }
func (f f6ExportFormat) Limits() domain.Limits                  { return domain.DefaultLimits() }

func (f f6ExportFormat) Canonical(raw []byte) ([]byte, error) {
	canonical, err := domain.CanonicalParameters(raw)
	if err != nil {
		return nil, domain.ErrInvalid
	}
	var vals map[string]any
	if err := json.Unmarshal(canonical, &vals); err != nil {
		return nil, domain.ErrInvalid
	}
	if basis := accountingBasis(f.spec.kind); basis != "" {
		return canonicalAccounting(canonical, vals, basis)
	}
	if f.spec.kind == TripLogbookPDFKind || f.spec.kind == FuelingStatementPDFKind {
		if _, e := parseSeries(vals); e != nil {
			return nil, e
		}
		return canonical, nil
	}
	if f.spec.kind != PeriodSummaryPDFKind && len(vals) != 0 {
		return nil, domain.ErrInvalid // B-BR-EMP-585: these kinds take no filter.
	}
	for k, v := range vals {
		switch k {
		case "period_start", "period_end":
			s, ok := v.(string)
			if !ok {
				return nil, domain.ErrInvalid
			}
			if parsed, err := time.Parse(time.DateOnly, s); err != nil || parsed.Year() < 1 || parsed.Format(time.DateOnly) != s {
				return nil, domain.ErrInvalid
			}
		case "include_pending":
			if _, ok := v.(bool); !ok {
				return nil, domain.ErrInvalid
			}
		case "basis":
			s, ok := v.(string)
			if !ok || s != "COMPETENCE" {
				return nil, domain.ErrInvalid
			}
		default:
			return nil, domain.ErrInvalid
		}
	}
	start, _ := vals["period_start"].(string)
	end, _ := vals["period_end"].(string)
	if end != "" && start > end {
		return nil, domain.ErrInvalid
	}
	return canonical, nil
}

func accountingBasis(kind string) string {
	switch kind {
	case AccountingCompetenceCSVKind:
		return "COMPETENCE"
	case AccountingCashCSVKind:
		return "CASH"
	default:
		return ""
	}
}

func canonicalAccounting(canonical []byte, vals map[string]any, basis string) ([]byte, error) {
	for key, value := range vals {
		switch key {
		case "period_start", "period_end":
			day, ok := value.(string)
			parsed, err := time.Parse(time.DateOnly, day)
			if !ok || err != nil || parsed.Year() < 1 || parsed.Format(time.DateOnly) != day {
				return nil, domain.ErrInvalid
			}
		case "basis":
			if value != basis {
				return nil, domain.ErrInvalid
			}
		case "include_pending":
			if value != false {
				return nil, domain.ErrInvalid
			}
		case "layout_version":
			if value != float64(1) {
				return nil, domain.ErrInvalid
			}
		default:
			return nil, domain.ErrInvalid
		}
	}
	start, _ := vals["period_start"].(string)
	end, _ := vals["period_end"].(string)
	if start != "" && end != "" && start > end || vals["layout_version"] != nil && (start == "" || end == "") {
		return nil, domain.ErrInvalid
	}
	return canonical, nil
}

func (f f6ExportFormat) Produce(ctx context.Context, in exportapp.ProduceInput, sink *domain.Sink) error {
	if f.pool == nil || f.requesters == nil || sink == nil {
		return exportapp.ErrUnavailable
	}
	if in.Scope.Validate() != nil || in.Requester.Validate() != nil || !domain.ValidID(in.ExportID) || in.AsOf.IsZero() {
		return domain.ErrInvalid
	}
	paramsRaw, err := f.Canonical(in.Parameters)
	if err != nil {
		return domain.ErrInvalid
	}
	var params map[string]any
	_ = json.Unmarshal(paramsRaw, &params)
	org := in.Scope.OrgID().String()

	var document reportPDF
	var series reportSeries
	err = database.WithOrgTx(ctx, f.pool, in.Scope, func(tx pgx.Tx) error {
		if err := f.requesters.CheckRequesterTx(ctx, tx, in.Scope, in.Requester, f.spec.kind, f.spec.permission); err != nil {
			if errors.Is(err, exportapp.ErrRightsLost) {
				return exportapp.ErrRightsLost
			}
			return err
		}
		if _, err := tx.Exec(ctx, `SET TRANSACTION READ ONLY`); err != nil {
			return err
		}
		var orgName, orgTZ string
		var generatedAt time.Time
		if err := tx.QueryRow(ctx, `SELECT transaction_timestamp(),COALESCE(display_name,''),COALESCE(time_zone,'America/Sao_Paulo') FROM organizations WHERE org_id=$1::uuid`, org).
			Scan(&generatedAt, &orgName, &orgTZ); err != nil {
			return err
		}
		switch f.spec.kind {
		case AccountingCompetenceCSVKind, AccountingCashCSVKind:
			if err := produceAccountingCSV(ctx, tx, sink, org, orgTZ, accountingBasis(f.spec.kind), in.AsOf, params); err != nil {
				return err
			}
			return accompanyAccounting(sink, f.spec.kind, string(f.spec.permission), domain.ListBasis{ExportID: in.ExportID, OrganizationID: org, OrganizationName: orgName, OrganizationTimeZone: orgTZ,
				RequesterMembershipID: in.Requester.MembershipID, AsOf: in.AsOf, GeneratedAt: generatedAt, Filters: paramsRaw})
		case TripLogbookPDFKind, FuelingStatementPDFKind, PeriodSummaryPDFKind:
			at := in.AsOf
			if f.spec.kind != PeriodSummaryPDFKind {
				spec, e := parseSeries(params)
				if e != nil {
					return e
				}
				series = spec
				if spec.indexID != "" {
					cutoff, hash, raw, e := lists.PublishedIndexTx(ctx, tx, in, f.spec.kind, spec.indexID, spec.volume)
					if e != nil {
						return e
					}
					var filters map[string]any
					if json.Unmarshal(raw, &filters) != nil {
						return domain.ErrInvalid
					}
					series, e = parseSeries(filters)
					if e != nil || series.start == "" {
						return domain.ErrInvalid
					}
					at = cutoff
					series.indexID, series.volume, series.expected = spec.indexID, spec.volume, hash
				}
			}
			document = newReport(f.spec.kind, orgName, orgTZ, in.ExportID, in.Requester.MembershipID, at)
			return readReportPDF(ctx, tx, org, &document, params, series)
		case FullOrganizationZIPKind:
			return produceFullZIP(ctx, tx, sink, org, orgName, orgTZ, in.ExportID, in.Requester.MembershipID, in.AsOf, generatedAt)
		default:
			return domain.ErrInvalid
		}
	})
	if err != nil || document.kind == "" {
		return err
	}
	// Rasterization and verification need no connection or organization lock.
	document, err = series.document(ctx, document)
	if err != nil {
		return err
	}
	return document.write(ctx, sink)
}

func csvLineBytes(cells []string) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(cells); err != nil {
		return nil, err
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func produceAccountingCSV(ctx context.Context, tx pgx.Tx, sink *domain.Sink, org, zone, basis string, asOf time.Time, params map[string]any) error {
	if _, err := sink.Write([]byte(domain.ByteOrderMark)); err != nil {
		return err
	}
	hdr, err := csvLineBytes(accountingColumnNames())
	if err != nil {
		return err
	}
	if _, err := sink.Write(hdr); err != nil {
		return err
	}
	start, _ := params["period_start"].(string)
	end, _ := params["period_end"].(string)
	var query string
	args := []any{org, start, end, asOf}
	if basis == "COMPETENCE" {
		// Stream the same reviewed costs used by the KPI and summary queries.
		args = []any{org, asOf, start, end}
		query = `SELECT id,origin_kind,category,asset_id,reporting_day,occurred_at,paid_centavos,company_centavos,review_state
 FROM (` + intelligence.ReviewedCosts + `) costs WHERE review_state='APPROVED'
 ORDER BY reporting_day,occurred_at,id`
	} else {
		query = `
			SELECT id::text, origin_kind, kind, ''::text, reporting_day::text, paid_at, settled_centavos, settled_centavos, state
			FROM (
			  SELECT id, 'PAYABLE_STATEMENT' AS origin_kind, kind, (created_at AT TIME ZONE $5::text)::date AS reporting_day,
			         created_at AS paid_at, settled_centavos, state
			  FROM org_payable_statements WHERE org_id=$1::uuid AND state='SETTLED' AND updated_at<=$4
			) c
			WHERE paid_at<=$4 AND (NULLIF($2,'')::date IS NULL OR reporting_day>=NULLIF($2,'')::date)
			  AND (NULLIF($3,'')::date IS NULL OR reporting_day<=NULLIF($3,'')::date)
			ORDER BY paid_at ASC, id ASC`
		args = append(args, zone)
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, origin, cat, aid, rday, st string
		var paid, comp int64
		var at time.Time
		if err := rows.Scan(&id, &origin, &cat, &aid, &rday, &at, &paid, &comp, &st); err != nil {
			return err
		}
		line, err := csvLineBytes([]string{
			domain.InertText(id), domain.InertText(basis), domain.InertText(origin), domain.InertText(cat),
			domain.InertText(aid), domain.InertText(rday), at.UTC().Format(time.RFC3339Nano),
			strconv.FormatInt(paid, 10), strconv.FormatInt(comp, 10), domain.InertText(st),
		})
		if err != nil {
			return err
		}
		if err := sink.Row(line); err != nil {
			return err
		}
	}
	return rows.Err()
}

func readReportPDF(ctx context.Context, tx pgx.Tx, org string, r *reportPDF, params map[string]any, s reportSeries) error {
	queries := intelligence.New(tx)
	cutoff := pgtype.Timestamptz{Time: r.asOf, Valid: true}
	r.series = s.start != ""
	switch r.kind {
	case TripLogbookPDFKind:
		rows, err := queries.ReportTrips(ctx, intelligence.ReportTripsParams{OrgID: org, Cutoff: cutoff, StartDay: s.start, EndDay: s.end, AssetID: s.asset, RowLimit: s.limit()})
		if err != nil {
			return err
		}
		for _, row := range rows {
			r.trip(row.ID, row.AssetID, row.ReportingDay, row.OccurredAt.Time)
		}
	case FuelingStatementPDFKind:
		rows, err := queries.ReportFuelings(ctx, intelligence.ReportFuelingsParams{OrgID: org, Cutoff: cutoff, StartDay: s.start, EndDay: s.end, AssetID: s.asset, RowLimit: s.limit()})
		if err != nil {
			return err
		}
		for _, row := range rows {
			r.fueling(row.ID, row.AssetID, row.Product, row.Unit, row.Quantity, row.PaidCentavos, row.OccurredAt.Time, row.SourceKind, row.ReportingDay)
		}
	case PeriodSummaryPDFKind:
		start, _ := params["period_start"].(string)
		end, _ := params["period_end"].(string)
		totals, err := costTotals(ctx, tx, org, &r.asOf, costWindow{start: start, end: end}, false, observedUsage{})
		if err != nil {
			return err
		}
		counts, err := queries.ReportCounts(ctx, org)
		if err != nil {
			return err
		}
		r.summary(totals, counts.Orders, counts.Findings, params)
	default:
		return domain.ErrInvalid
	}
	return nil
}

type zipSinkWriter struct{ sink *domain.Sink }

func (w zipSinkWriter) Write(p []byte) (int, error) { return w.sink.Write(p) }

// byteCount counts what is written to it.
type byteCount int64

func (c *byteCount) Write(p []byte) (int, error) { *c += byteCount(len(p)); return len(p), nil }

// What each table of the complete package shows, stated in its manifest. The
// first three tables keep no history to read an earlier state from.
const (
	currentTable = "Every record as stored at generated_at; earlier states are not kept."
	auditTable   = "Every event recorded at or before as_of, oldest first."
)

// produceFullZIP streams each table into the package. A ceiling refuses the
// whole package, so no table is ever shortened.
// missingCategories are the kinds of record of the company that the package does
// not hold yet (BR-RPT-012). A category leaves this list with its first file.
var missingCategories = []string{"organization_structure", "employees", "memberships_and_roles", "assets", "meters_and_readings", "missions", "trips", "track_summaries",
	"fuelings", "documents", "expenses", "payables_and_payments", "budgets", "maintenance_plans", "stock_movements", "price_comparisons", "notifications"}

func produceFullZIP(ctx context.Context, tx pgx.Tx, sink *domain.Sink, org, orgName, orgTZ, exportID, memberID string, asOf, generatedAt time.Time) error {
	zw := zip.NewWriter(zipSinkWriter{sink: sink})
	type entrySpec struct {
		file, basis, query string
		args               []any
		cols               []string
	}
	entries := []entrySpec{
		{file: "tanks.csv", basis: currentTable, query: `SELECT id::text, name, product, unit, quantity_milli::text, value_centavos::text, state FROM org_fuel_tanks WHERE org_id=$1::uuid ORDER BY name, id`, args: []any{org}, cols: []string{"id", "name", "product", "unit", "quantity_milli", "value_centavos", "state"}},
		{file: "work_orders.csv", basis: currentTable, query: `SELECT id::text, number::text, asset_id::text, kind, state, COALESCE(paid_cents::text,'') FROM org_work_orders WHERE org_id=$1::uuid ORDER BY number, id`, args: []any{org}, cols: []string{"id", "number", "asset_id", "kind", "state", "paid_cents"}},
		{file: "findings.csv", basis: currentTable, query: `SELECT id::text, finding_type, subject_key, severity, state, method_version FROM org_findings WHERE org_id=$1::uuid ORDER BY created_at, id`, args: []any{org}, cols: []string{"id", "finding_type", "subject_key", "severity", "state", "method_version"}},
		{file: "audit_events.csv", basis: auditTable, query: `SELECT operation_id::text, action, actor_id::text, target_type, target_id::text, recorded_at::text FROM org_audit_events WHERE org_id=$1::uuid AND recorded_at<=$2 ORDER BY recorded_at, operation_id`, args: []any{org, asOf}, cols: []string{"operation_id", "action", "actor_id", "target_type", "target_id", "recorded_at"}},
	}
	type manifestFile struct {
		Name         string `json:"name"`
		Rows         int64  `json:"rows"`
		Bytes        int64  `json:"bytes"`
		SHA256       string `json:"sha256"`
		ContentBasis string `json:"content_basis"`
	}
	mFiles := make([]manifestFile, 0, len(entries))
	totalRows := int64(0)
	for _, spec := range entries {
		entry, err := zw.CreateHeader(&zip.FileHeader{Name: spec.file, Method: zip.Deflate, Modified: asOf.UTC()})
		if err != nil {
			return err
		}
		digest, size := sha256.New(), byteCount(0)
		out := io.MultiWriter(entry, digest, &size)
		if _, err := io.WriteString(out, domain.ByteOrderMark); err != nil {
			return err
		}
		table := csv.NewWriter(out)
		if err := table.Write(spec.cols); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, spec.query, spec.args...)
		if err != nil {
			return err
		}
		rowCount := int64(0)
		cells, targets := make([]string, len(spec.cols)), make([]any, len(spec.cols))
		for i := range cells {
			targets[i] = &cells[i]
		}
		if _, err := pgx.ForEachRow(rows, targets, func() error {
			for i := range cells {
				cells[i] = domain.InertText(cells[i])
			}
			rowCount++
			if err := sink.CountRow(); err != nil {
				return err
			}
			return table.Write(cells)
		}); err != nil {
			return err
		}
		table.Flush()
		if err := table.Error(); err != nil {
			return err
		}
		totalRows += rowCount
		mFiles = append(mFiles, manifestFile{Name: spec.file, Rows: rowCount, Bytes: int64(size), SHA256: hex.EncodeToString(digest.Sum(nil)), ContentBasis: spec.basis})
	}
	slices.SortFunc(mFiles, func(a, b manifestFile) int { return strings.Compare(a.Name, b.Name) })
	manifestRaw, _ := json.MarshalIndent(map[string]any{
		"schema":                  "orgexport.full_zip.v1",
		"kind":                    FullOrganizationZIPKind,
		"export_id":               exportID,
		"organization_id":         org,
		"organization_name":       orgName,
		"organization_time_zone":  orgTZ,
		"requester_membership_id": memberID,
		"filters":                 map[string]any{},
		"review_basis":            "INCLUDES_PENDING",
		"review_basis_label":      "inclui pendentes",
		"as_of":                   asOf.UTC().Format(time.RFC3339Nano),
		"generated_at":            generatedAt.UTC().Format(time.RFC3339Nano),
		"row_count":               totalRows,
		"files":                   mFiles,
		"missing_categories":      missingCategories,
	}, "", "  ")
	mw, err := zw.CreateHeader(&zip.FileHeader{Name: domain.ListManifestName, Method: zip.Deflate, Modified: asOf.UTC()})
	if err != nil {
		return err
	}
	if _, err := mw.Write(manifestRaw); err != nil {
		return err
	}
	return zw.Close()
}
