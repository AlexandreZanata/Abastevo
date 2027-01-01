package adapters

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"strconv"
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
		if second := f.SecondPermission(); second != "" {
			if err := f.requesters.CheckRequesterTx(ctx, tx, in.Scope, in.Requester, f.spec.kind, second); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `SET TRANSACTION READ ONLY`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SET LOCAL DateStyle='ISO,YMD'`); err != nil {
			return err
		}
		switch f.spec.kind {
		case FullOrganizationZIPKind:
			return produceFullZIP(ctx, tx, sink, org, in.ExportID, in.Requester.MembershipID, in.AsOf)
		case AccountingCompetenceCSVKind, AccountingCashCSVKind:
			basis := domain.ListBasis{ExportID: in.ExportID, OrganizationID: org, RequesterMembershipID: in.Requester.MembershipID, AsOf: in.AsOf, Filters: paramsRaw}
			if err := produceAccountingCSV(ctx, tx, sink, &basis, accountingBasis(f.spec.kind), params); err != nil {
				return err
			}
			return accompanyAccounting(sink, f.spec.kind, string(f.spec.permission), basis)
		case TripLogbookPDFKind, FuelingStatementPDFKind, PeriodSummaryPDFKind:
			var orgName, orgTZ string
			if err := tx.QueryRow(ctx, `SELECT COALESCE(display_name,''),COALESCE(time_zone,'America/Sao_Paulo') FROM organizations WHERE org_id=$1::uuid`, org).
				Scan(&orgName, &orgTZ); err != nil {
				return err
			}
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

// FitsInline reads at most limit+1 qualifying rows without sorting them.
// The estimate carries no content outside the scoped read transaction.
func (f f6ExportFormat) FitsInline(ctx context.Context, in exportapp.ProduceInput, limit int64) (bool, error) {
	basis := accountingBasis(f.spec.kind)
	if basis == "" || f.pool == nil || f.requesters == nil || in.Scope.Validate() != nil || in.Requester.Validate() != nil || in.AsOf.IsZero() || limit < 1 || limit > exportapp.InlineCSVLimit {
		return false, domain.ErrInvalid
	}
	raw, err := f.Canonical(in.Parameters)
	if err != nil {
		return false, err
	}
	var params map[string]any
	if err := json.Unmarshal(raw, &params); err != nil {
		return false, err
	}
	var fits bool
	err = database.WithOrgTx(ctx, f.pool, in.Scope, func(tx pgx.Tx) error {
		if err := f.requesters.CheckRequesterTx(ctx, tx, in.Scope, in.Requester, f.spec.kind, f.spec.permission); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SET TRANSACTION READ ONLY`); err != nil {
			return err
		}
		query, args, _ := accountingSource(in.Scope.OrgID().String(), basis, in.AsOf, params)
		statement := "SELECT NOT EXISTS(SELECT 1 FROM organizations o CROSS JOIN LATERAL (" + query + ") eligible WHERE o.org_id=$1::uuid OFFSET $5::bigint LIMIT 1)"
		return tx.QueryRow(ctx, statement, append(args, limit)...).Scan(&fits)
	})
	return fits, err
}

func accountingSource(org, basis string, asOf time.Time, params map[string]any) (string, []any, string) {
	var order string
	start, _ := params["period_start"].(string)
	end, _ := params["period_end"].(string)
	var query string
	args := []any{org, start, end, asOf}
	if basis == "COMPETENCE" {
		// Stream the same reviewed costs used by the KPI and summary queries.
		args = []any{org, asOf, start, end}
		query = `SELECT id,origin_kind,category,asset_id,reporting_day,occurred_at,paid_centavos,company_centavos,review_state
 FROM (` + intelligence.ReviewedCosts + `) costs WHERE review_state='APPROVED'
 `
		order = ` ORDER BY d.reporting_day COLLATE "C", d.occurred_at, d.id COLLATE "C", d.origin_kind COLLATE "C"`
	} else {
		query = `
			SELECT id::text, origin_kind, kind, ''::text, reporting_day::text, paid_at, settled_centavos, settled_centavos, state
			FROM (
			  SELECT id, 'PAYABLE_STATEMENT' AS origin_kind, kind, (created_at AT TIME ZONE COALESCE(o.time_zone,'America/Sao_Paulo'))::date AS reporting_day,
			         created_at AS paid_at, settled_centavos, state
			  FROM org_payable_statements WHERE org_id=$1::uuid AND state='SETTLED' AND updated_at<=$4
			) c
			WHERE paid_at<=$4 AND (NULLIF($2,'')::date IS NULL OR reporting_day>=NULLIF($2,'')::date)
			  AND (NULLIF($3,'')::date IS NULL OR reporting_day<=NULLIF($3,'')::date)
			`
		order = ` ORDER BY d.paid_at, d.id COLLATE "C"`
	}
	return query, args, order
}

func produceAccountingCSV(ctx context.Context, tx pgx.Tx, sink *domain.Sink, manifest *domain.ListBasis, basis string, params map[string]any) error {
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
	// The lateral join binds the cash calendar and manifest to exactly the
	// data snapshot, including a header for a period with no entries.
	source, args, order := accountingSource(manifest.OrganizationID, basis, manifest.AsOf, params)
	query := `SELECT statement_timestamp(),COALESCE(o.display_name,''),COALESCE(o.time_zone,'America/Sao_Paulo'),d.*
 FROM organizations o LEFT JOIN LATERAL (` + source + `) d ON true WHERE o.org_id=$1::uuid` + order
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return exportapp.ErrUnavailable
	}
	if err := rows.Scan(&manifest.GeneratedAt, &manifest.OrganizationName, &manifest.OrganizationTimeZone, nil, nil, nil, nil, nil, nil, nil, nil, nil); err != nil {
		return err
	}
	for rows.RawValues()[3] != nil {
		var id, origin, cat, aid, rday, st string
		var paid, comp int64
		var at time.Time
		if err := rows.Scan(nil, nil, nil, &id, &origin, &cat, &aid, &rday, &at, &paid, &comp, &st); err != nil {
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
		if !rows.Next() {
			break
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
