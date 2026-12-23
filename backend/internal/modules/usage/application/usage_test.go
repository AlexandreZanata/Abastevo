package application

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
)

type fakeStore struct {
	mu      sync.Mutex
	saved   map[Key]int64
	purges  []string
	fail    error
	created map[string]int64
	paid    int64
	asked   [2]string
}

func (s *fakeStore) Add(_ context.Context, counts map[Key]int64, purgeBefore string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	if s.saved == nil {
		s.saved = map[Key]int64{}
	}
	for key, n := range counts {
		s.saved[key] += n
	}
	if purgeBefore != "" {
		s.purges = append(s.purges, purgeBefore)
	}
	return nil
}

func (s *fakeStore) StepCounts(_ context.Context, from, to string) (map[Key]int64, error) {
	s.asked = [2]string{from, to}
	return s.saved, s.fail
}

func (s *fakeStore) AccountsCreated(context.Context, string, string) (map[string]int64, error) {
	return s.created, s.fail
}

func (s *fakeStore) ActivePaidAccounts(context.Context, time.Time) (int64, error) {
	return s.paid, s.fail
}

func at(value string) func() time.Time {
	t, _ := time.Parse(time.RFC3339, value)
	return func() time.Time { return t }
}

func TestRecorderCountsListedRequestsAndFlushesThemOnce(t *testing.T) {
	store := &fakeStore{}
	rec := &Recorder{Store: store, Now: at("2026-12-18T15:00:00Z")}
	rec.Observe(http.MethodGet, "/v1/stations/nearby", 200)
	rec.Observe(http.MethodGet, "/v1/stations/nearby", 200)
	rec.Observe(http.MethodPost, "/v1/premium/status", 200)
	rec.Observe(http.MethodGet, "/v1/stations/nearby", 500)
	rec.Observe(http.MethodGet, "/v1/forum/posts", 200)
	if err := rec.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := map[Key]int64{
		{"2026-12-18", domain.PriceReads}:          2,
		{"2026-12-18", domain.PremiumStatusChecks}: 1,
	}
	if !reflect.DeepEqual(store.saved, want) {
		t.Errorf("saved = %v", store.saved)
	}
	if !reflect.DeepEqual(store.purges, []string{"2025-11-13"}) {
		t.Errorf("purges = %v, want the day 400 days back", store.purges)
	}
	if err := rec.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.saved, want) || len(store.purges) != 1 {
		t.Errorf("a second flush wrote again: %v, purges %v", store.saved, store.purges)
	}
}

func TestRecorderKeepsCountsWhenTheWriteFails(t *testing.T) {
	store := &fakeStore{fail: errors.New("db down")}
	rec := &Recorder{Store: store, Now: at("2026-12-18T15:00:00Z")}
	rec.Observe(http.MethodGet, "/v1/prices/ranking", 200)
	if err := rec.Flush(context.Background()); err == nil {
		t.Fatal("a failed write reported success")
	}
	rec.Observe(http.MethodGet, "/v1/prices/ranking", 200)
	store.fail = nil
	if err := rec.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := store.saved[Key{"2026-12-18", domain.PriceReads}]; got != 2 {
		t.Errorf("saved after retry = %d, want 2", got)
	}
}

func TestRecorderIsSafeUnderConcurrentRequestsAndFlushes(t *testing.T) {
	store := &fakeStore{}
	rec := &Recorder{Store: store, Now: at("2026-12-18T15:00:00Z")}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 500; j++ {
				rec.Observe(http.MethodGet, "/v1/stations/{station_id}", 200)
				if j%100 == 0 {
					_ = rec.Flush(context.Background())
				}
			}
		}()
	}
	wg.Wait()
	if err := rec.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := store.saved[Key{"2026-12-18", domain.PriceReads}]; got != 4000 {
		t.Errorf("saved = %d, want 4000", got)
	}
}

func TestRunFlushesOnStop(t *testing.T) {
	store := &fakeStore{}
	rec := &Recorder{Store: store, Now: at("2026-12-18T15:00:00Z")}
	rec.Observe(http.MethodGet, "/v1/premium/catalog", 200)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { rec.Run(ctx, time.Hour); close(done) }()
	cancel()
	<-done
	if got := store.saved[Key{"2026-12-18", domain.PremiumCatalogReads}]; got != 1 {
		t.Errorf("saved on stop = %d", got)
	}
}

func TestReportHasEveryDayNewestFirst(t *testing.T) {
	store := &fakeStore{
		saved: map[Key]int64{
			{"2026-12-18", domain.PriceReads}:            7,
			{"2026-12-16", domain.PurchaseVerifications}: 1,
		},
		created: map[string]int64{"2026-12-17": 2},
		paid:    3,
	}
	service := Service{Store: store, Now: at("2026-12-18T15:00:00Z")}
	report, err := service.Report(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	if store.asked != [2]string{"2026-12-16", "2026-12-18"} {
		t.Errorf("window = %v", store.asked)
	}
	days := []string{}
	for _, row := range report.Days {
		days = append(days, row.Day)
	}
	if !reflect.DeepEqual(days, []string{"2026-12-18", "2026-12-17", "2026-12-16"}) {
		t.Fatalf("days = %v", days)
	}
	if report.Days[0].Steps[domain.PriceReads] != 7 || report.Days[0].Steps[domain.PremiumStatusChecks] != 0 || len(report.Days[0].Steps) != 4 {
		t.Errorf("today = %+v", report.Days[0])
	}
	if report.Days[1].AccountsCreated != 2 || report.Days[2].Steps[domain.PurchaseVerifications] != 1 || report.ActivePaidAccounts != 3 {
		t.Errorf("report = %+v", report)
	}
	for _, days := range []int{0, -1, domain.MaxReportDays + 1} {
		if _, err := service.Report(context.Background(), days); !errors.Is(err, ErrInvalidWindow) {
			t.Errorf("Report(%d) err = %v", days, err)
		}
	}
	store.fail = errors.New("db down")
	if _, err := service.Report(context.Background(), 3); err == nil {
		t.Error("a failed read reported success")
	}
}

// A database that stays away for ever must not fill the memory: a day that the
// table itself would no longer keep leaves the pending counts too.
func TestRecorderForgetsPendingDaysPastRetention(t *testing.T) {
	store := &fakeStore{fail: errors.New("primary away")}
	now := at("2026-12-18T15:00:00Z")()
	rec := &Recorder{Store: store, Now: func() time.Time { return now }}
	for range domain.RetentionDays + 50 {
		rec.Count(domain.PriceReads)
		if err := rec.Flush(context.Background()); err == nil {
			t.Fatal("a failed write reported success")
		}
		now = now.AddDate(0, 0, 1)
	}
	if got := len(rec.pending); got != domain.RetentionDays+1 {
		t.Fatalf("%d pending days, want %d", got, domain.RetentionDays+1)
	}
	store.fail = nil
	rec.Count(domain.PriceReads)
	if err := rec.Flush(context.Background()); err != nil || len(rec.pending) != 0 {
		t.Fatalf("flush after the outage: %v, %d pending", err, len(rec.pending))
	}
}

// silentStore never answers, like a primary behind a link that swallows packets.
type silentStore struct {
	fakeStore
	calls chan struct{}
}

func (s *silentStore) Add(ctx context.Context, _ map[Key]int64, _ string) error {
	s.calls <- struct{}{}
	<-ctx.Done()
	return ctx.Err()
}

func TestRunGivesUpASilentWriteBeforeTheNextOneIsDue(t *testing.T) {
	store := &silentStore{calls: make(chan struct{}, 100)}
	rec := &Recorder{Store: store, Now: at("2026-12-18T15:00:00Z")}
	rec.Count(domain.PriceReads)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go rec.Run(ctx, 20*time.Millisecond)
	for i := range 3 {
		select {
		case <-store.calls:
		case <-time.After(2 * time.Second):
			t.Fatalf("write %d never started: the one before still waits", i+1)
		}
	}
}
