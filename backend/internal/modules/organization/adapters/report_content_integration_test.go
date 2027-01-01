//go:build integration

package adapters_test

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
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	intelligencepg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	exportapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	exports "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

// reportRights is a requester who still holds the rights of the report; the
// rights themselves are proven by the export suites.
type reportRights struct{}

func (reportRights) CheckRequesterTx(context.Context, pgx.Tx, kernel.OrgScope, exportapp.Requester, string, permissions.Permission) error {
	return nil
}

func reportContent(t *testing.T, fx legalFixtureState, kind string, asOf time.Time, limits exports.Limits, filters ...[]byte) (exports.File, error) {
	t.Helper()
	registry, err := exportapp.NewRegistry(intelligencepg.ExportFormats(fx.f.Runtime, reportRights{})...)
	if err != nil {
		t.Fatal(err)
	}
	format, ok := registry.Lookup(kind)
	if !ok {
		t.Fatal("kind is not admitted", kind)
	}
	sink, err := exports.NewSink(limits)
	if err != nil {
		t.Fatal(err)
	}
	params := []byte(`{}`)
	if len(filters) > 0 {
		params = filters[0]
	}
	if err := format.Produce(t.Context(), exportapp.ProduceInput{Scope: fx.scope, ExportID: onboardingID(t), Requester: exportapp.Requester{AccountID: fx.actor.AccountID, MembershipID: fx.member}, Parameters: params, AsOf: asOf}, sink); err != nil {
		return exports.File{}, err
	}
	return sink.Result()
}

func databaseInstant(t *testing.T, fx legalFixtureState) time.Time {
	t.Helper()
	var at time.Time
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT clock_timestamp()`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at.UTC()
}

// B-BR-EMP-585, BR-RPT-015, BR-AMD-002: the logbook lists the completed trips
// with an approval in effect at its instant and says what it is not.
func TestTripLogbookListsTripsApprovedAtItsInstant(t *testing.T) {
	x := tripAmendFixture(t)
	d, at := x.assignedDriver(t)
	logbook := func(asOf time.Time) string {
		t.Helper()
		file, err := reportContent(t, x.legalFixtureState, intelligencepg.TripLogbookPDFKind, asOf, exports.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(file.Bytes, []byte("not a time or journey record")) {
			t.Fatal("logbook without its notice")
		}
		return string(file.Bytes)
	}
	if empty := logbook(databaseInstant(t, x.legalFixtureState)); strings.Contains(empty, "trip=") || !strings.Contains(empty, "No approved and completed trip") {
		t.Fatal("empty logbook")
	}
	trip := func(hour int) string {
		t.Helper()
		start := at.Add(time.Duration(hour) * time.Hour)
		id, _ := x.completed(t, d, start)
		return id
	}
	submitted := func(hour int) string {
		t.Helper()
		id := trip(hour)
		x.submitted(t, d, id, at.Add(time.Duration(hour)*time.Hour+90*time.Minute))
		return id
	}
	approved, waiting, refused, returned, late, draft := submitted(0), submitted(2), submitted(4), submitted(6), submitted(8), trip(10)
	x.approve(t, x.owner(), approved, 1)
	for id, decision := range map[string]review.Kind{refused: review.Reject, returned: review.Return} {
		if _, _, err := x.decide(x.scope, x.owner(), id, 1, decision, "Synthetic decision", onboardingID(t)); err != nil {
			t.Fatal(decision, err)
		}
	}
	amended := x.measuredTrip(t, d, at.Add(12*time.Hour))
	x.approve(t, x.owner(), amended, 1)
	if _, _, err := x.propose(x.reviews, x.manager, amended, 1, nil, odometer(184_600_000), "Synthetic correction", onboardingID(t)); err != nil {
		t.Fatal("amendment", err)
	}
	cancelled := x.startOp(t, d, at.Add(16*time.Hour), absentReading)
	ack, err := x.process(t, d, cancelled)
	x.accepted(t, cancelled, ack, err, 1, 0)
	open := tripOf(cancelled)

	asOf := databaseInstant(t, x.legalFixtureState)
	x.approve(t, x.owner(), late, 1)
	check := func(asOf time.Time, listed map[string]bool) {
		t.Helper()
		text := logbook(asOf)
		if got := strings.Count(text, "trip="); got != len(listed) {
			t.Errorf("logbook lists %d trips, want %d", got, len(listed))
		}
		for name, id := range map[string]string{"approved": approved, "waiting": waiting, "refused": refused, "returned": returned, "late": late, "draft": draft, "amended": amended, "open": open} {
			if strings.Contains(text, "trip="+id) != listed[id] {
				t.Errorf("%s trip: listed=%v, want %v", name, !listed[id], listed[id])
			}
		}
	}
	check(asOf, map[string]bool{approved: true, amended: true})
	for _, sample := range []struct {
		asset, start, end string
		rows              bool
	}{
		{x.vehicle.AssetID, "2000-01-01", "2099-12-31", true},
		{onboardingID(t), "2000-01-01", "2099-12-31", false},
		{x.vehicle.AssetID, "2000-01-01", "2000-01-02", false},
	} {
		params, err := json.Marshal(map[string]string{"period_start": sample.start, "period_end": sample.end, "asset_id": sample.asset})
		if err != nil {
			t.Fatal(err)
		}
		file, err := reportContent(t, x.legalFixtureState, intelligencepg.TripLogbookPDFKind, asOf, exports.DefaultLimits(), params)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(file.Bytes, []byte("volume=1 first=1 last=2 sha256=")) != sample.rows || bytes.Contains(file.Bytes, []byte("volume=")) != sample.rows {
			t.Fatal("wrong period, vehicle or cutoff in logbook index")
		}
	}
	check(databaseInstant(t, x.legalFixtureState), map[string]bool{approved: true, amended: true, late: true})
}

// BR-RPT-007 and BR-TIME-004 use the day fixed at intake, even if headquarters
// moves across the date line before a finance user requests an index.
func TestFuelingStatementRetainsReportingDayAfterZoneChange(t *testing.T) {
	a := fuelingAmendsFixture(t)
	id, at := a.buy(t, "80000", "51920", "184190000", nil)
	day := a.read(t, id)["reporting_day"].(string)
	zone := "Pacific/Kiritimati"
	if at.UTC().Add(14*time.Hour).Format(time.DateOnly) == day {
		zone = "Pacific/Pago_Pago"
	}
	if err := settingsSchemaWrite(t, a.legalFixtureState, `jsonb_set(v.settings_values,'{time_zone}','"`+zone+`"')`, true); err != nil {
		t.Fatal(err)
	}
	var local string
	if err := a.f.Admin.QueryRow(t.Context(), `SELECT ($2::timestamptz AT TIME ZONE time_zone)::date::text FROM organizations WHERE org_id=$1`, a.scope.OrgID().String(), at).Scan(&local); err != nil || local == day {
		t.Fatal("expected distinct reporting and headquarters dates", err)
	}
	checkStatementDay(t, a.legalFixtureState, a.vehicle.AssetID, day, true)
	checkStatementDay(t, a.legalFixtureState, a.vehicle.AssetID, local, false)
}

func checkStatementDay(t *testing.T, fx legalFixtureState, asset, day string, present bool) {
	t.Helper()
	params, err := json.Marshal(map[string]string{"period_start": day, "period_end": day, "asset_id": asset})
	if err != nil {
		t.Fatal(err)
	}
	file, err := reportContent(t, fx, intelligencepg.FuelingStatementPDFKind, databaseInstant(t, fx), exports.DefaultLimits(), params)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(file.Bytes, []byte("volume=1 first=1 last=1 sha256=")) != present || bytes.Contains(file.Bytes, []byte("volume=")) != present {
		t.Errorf("fueling statement on %s: expected single entry=%t", day, present)
	}
}

// BR-RPT-012, B-BR-EMP-585: the complete package holds every audit event up to
// its instant, and its manifest says what each table shows.
func TestCompletePackageHoldsEveryAuditEventUpToItsInstant(t *testing.T) {
	// A package spans multiple modules. Use the same reviewed login as
	// the real export worker, with no supplemental permissions.
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	fx := legalFixture(t)
	role := pgx.Identifier{fx.f.RuntimeRole}.Sanitize()
	if _, err := fx.f.Admin.Exec(t.Context(), "GRANT SELECT ON org_fuel_tanks,org_work_orders,org_findings TO "+role); err != nil {
		t.Fatal(err)
	}
	record := func(count int) {
		t.Helper()
		if err := unitSchemaExec(t, fx, `INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash,recorded_at)
 SELECT $1::uuid,gen_random_uuid(),$2::uuid,'rpt.export.requested','export',gen_random_uuid(),repeat('a',64),clock_timestamp() FROM generate_series(1,$3::int)`, fx.scope.OrgID().String(), fx.actor.AccountID, count); err != nil {
			t.Fatal(err)
		}
	}
	record(1200)
	asOf := databaseInstant(t, fx)
	record(3)
	rows, err := fx.f.Admin.Query(t.Context(), `SELECT operation_id::text FROM org_audit_events WHERE org_id=$1 AND recorded_at<=$2 ORDER BY recorded_at,operation_id`, fx.scope.OrgID().String(), asOf)
	if err != nil {
		t.Fatal(err)
	}
	want, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(want) < 1200 {
		t.Fatal("audit fixture", len(want), err)
	}
	file, err := reportContent(t, fx, intelligencepg.FullOrganizationZIPKind, asOf, exports.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(file.Bytes), int64(len(file.Bytes)))
	if err != nil {
		t.Fatal(err)
	}
	contents := map[string][]byte{}
	for _, entry := range archive.File {
		r, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		if contents[entry.Name], err = io.ReadAll(r); err != nil {
			t.Fatal(err)
		}
	}
	table, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(contents["audit_events.csv"], []byte(exports.ByteOrderMark)))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(table) != len(want)+1 {
		t.Fatalf("package holds %d audit events, want %d", len(table)-1, len(want))
	}
	for i, id := range want {
		if table[i+1][0] != id {
			t.Fatal("audit events out of order", i)
		}
	}
	var manifest struct {
		Files []struct {
			Name, SHA256 string
			Rows, Bytes  int64
			ContentBasis string `json:"content_basis"`
		}
	}
	if err := json.Unmarshal(contents[exports.ListManifestName], &manifest); err != nil || len(manifest.Files) != 38 {
		t.Fatal("manifest", err, len(manifest.Files))
	}
	for _, listed := range manifest.Files {
		sum := sha256.Sum256(contents[listed.Name])
		if listed.SHA256 != hex.EncodeToString(sum[:]) || listed.Bytes != int64(len(contents[listed.Name])) {
			t.Fatal("manifest digest", listed.Name)
		}
		moment := "generated_at"
		if listed.Name == "audit_events.csv" {
			moment = "as_of"
		}
		if !strings.Contains(listed.ContentBasis, moment) {
			t.Fatal("manifest does not state the moment of a table", listed.Name, listed.ContentBasis)
		}
	}
	// A ceiling refuses the whole package; it never shortens a table.
	limits := exports.DefaultLimits()
	limits.Rows = int64(len(want)) - 1
	if _, err := reportContent(t, fx, intelligencepg.FullOrganizationZIPKind, asOf, limits); !errors.Is(err, exports.ErrTooLarge) {
		t.Fatal("package above the row ceiling", err)
	}
	limits = exports.DefaultLimits()
	limits.Bytes = int64(len(file.Bytes)) / 2
	if _, err := reportContent(t, fx, intelligencepg.FullOrganizationZIPKind, asOf, limits); !errors.Is(err, exports.ErrTooLarge) {
		t.Fatal("package above the byte ceiling", err)
	}
}
