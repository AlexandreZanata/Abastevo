package e2e

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// PublishWeek publishes the survey that ended two days ago, as the weekly
// import does: station 1 at 5.850. It becomes the current survey.
func (o Operator) PublishWeek(ctx context.Context) (start, end string, err error) {
	const run, revision = "b0000000-0000-4000-8000-000000000006", "c0000000-0000-4000-8000-000000000006"
	start, end = daysAgo(8), daysAgo(2)
	return start, end, pgx.BeginFunc(ctx, o.Pool, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		batch.Queue(`INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status)
			VALUES ($1, 'https://source.test.invalid/survey-6.xlsx', repeat('6', 64), 'e2e', 'completed')`, run)
		batch.Queue(`INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, published_at, status)
			VALUES ($1, $2, $3::text::date, $4::text::date, now(), 'published')`, revision, run, start, end)
		batch.Queue(`INSERT INTO official_station_prices (id, revision_id, station_id, fuel_product, unit, amount_milli_brl, raw_price_text, collected_on, source_row)
			VALUES (gen_random_uuid(), $1, $2, 'GASOLINE_REGULAR', 'L', 5850, '5,85', $3::text::date, 1)`, revision, stationOne, daysAgo(4))
		batch.Queue(`INSERT INTO official_current_revisions (survey_start, survey_end, revision_id) VALUES ($1::text::date, $2::text::date, $3)`, start, end, revision)
		return tx.SendBatch(ctx, batch).Close()
	})
}

// finishJob runs one job and waits until the worker has done it.
func (o Operator) finishJob(t T, kind string) {
	t.Helper()
	if err := o.RunJob(t.Context(), kind); err != nil {
		t.Fatalf("queue %s: %v", kind, err)
	}
	Eventually(t, 30*time.Second, "the worker did not finish "+kind, func() bool {
		var waiting int
		if err := o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM job_queue WHERE kind = $1 AND status <> 'done'", kind).Scan(&waiting); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		return waiting == 0
	})
}

func (o Operator) weekNotices(t T) {
	t.Helper()
	o.finishJob(t, "anp-week-notice")
}

// notices follows what reaches a person: the verdict on a price that they
// sent, and one push to every phone when the ANP publishes a new week.
func notices(t T, target *Target) {
	author, neighbour := NewMember(t, target), NewMember(t, target)
	inbox := func(m *Member) Answer {
		t.Helper()
		return m.Post("/v1/notifications/list", m.Session()).Want(http.StatusOK)
	}
	inbox(author).Is("items", []any{}, "unread", 0)

	price := Body{"client_submission_id": NewID(t), "station_id": stationID(2), "fuel_product": "GASOLINE_REGULAR",
		"price": Body{"amount_milli_brl": 5890, "currency": "BRL", "unit": "L"}, "condition": Body{"kind": "STANDARD"}}
	request := author.Device.Signed(http.MethodPost, "/v1/observations", price)
	request.Header.Set("Idempotency-Key", NewID(t))
	observation := author.Send(request).Want(http.StatusCreated).Text("id")
	Eventually(t, 30*time.Second, "no verdict on the price reached its author", func() bool { return inbox(author).Number("unread") > 0 })
	list := inbox(author).Is("unread", 1, "items.0.kind", "contribution.validated", "items.0.read", false, "items.0.payload.observation_id", observation,
		"items.0.payload.station_id", stationID(2), "items.0.payload.station_name", "Posto Ensaio 2", "items.0.payload.fuel", "GASOLINE_REGULAR")
	inbox(neighbour).Is("items", []any{}, "unread", 0)

	// Nobody confirms their own price; a neighbour does.
	confirm := func(d *Device) Answer {
		return d.SignedPost("/v1/observations/"+observation+"/confirmations", Body{"client_submission_id": NewID(t)})
	}
	confirm(author.Device).Refused(http.StatusForbidden, "")
	confirm(neighbour.Device).Want(http.StatusCreated)

	// Another account cannot mark the notice as read.
	mark := Body{"operation_id": NewID(t), "notification_ids": []string{list.Text("items.0.notification_id")}}
	author.Post("/v1/notifications/read", author.Session().With(mark)).Refused(http.StatusUnauthorized, "notifications.auth-required")
	neighbour.Signed("/v1/notifications/read", mark).Want(http.StatusOK).Is("marked", 0)
	inbox(author).Is("unread", 1)
	author.Signed("/v1/notifications/read", mark).Want(http.StatusOK).Is("marked", 1)
	inbox(author).Is("unread", 0, "items.0.read", true)

	// The first run only records the week that is already public.
	target.Operator.weekNotices(t)
	if sent := target.Stack.Provider.Pushes(); len(sent) != 0 {
		t.Errorf("an old week was announced: %v", sent)
	}
	start, end, err := target.Operator.PublishWeek(t.Context())
	if err != nil {
		t.Fatalf("publish a week: %v", err)
	}
	author.Get("/v1/stations/"+stationOne+"/prices?fuel_product=GASOLINE_REGULAR").Want(http.StatusOK).Is("items.0.official.amount_milli_brl", 5850)
	target.Operator.weekNotices(t)
	target.Operator.weekNotices(t)
	want := fmt.Sprint([]Push{{Project: pushProject, Topic: "anp_week", Data: map[string]string{"kind": "anp_week", "v": "1", "survey_start": start, "survey_end": end}}})
	if sent := fmt.Sprint(target.Stack.Provider.Pushes()); sent != want {
		t.Errorf("the phones received %s, want %s", sent, want)
	}
}
