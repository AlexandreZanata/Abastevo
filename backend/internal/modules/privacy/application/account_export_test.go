package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
)

type fakeAccountExports struct {
	request  domain.AccountExport
	chunks   [][]byte
	gone     int // appends accepted before the account disappears; 0 = never
	finished bool
}

func (f *fakeAccountExports) Create(context.Context, domain.AccountExport, time.Time, func(context.Context, pgx.Tx) error) (domain.AccountExport, bool, error) {
	return f.request, false, nil
}
func (f *fakeAccountExports) Load(context.Context, string) (domain.AccountExport, error) {
	return f.request, nil
}
func (f *fakeAccountExports) Find(context.Context, string, string) (domain.AccountExport, error) {
	return f.request, nil
}
func (f *fakeAccountExports) Append(_ context.Context, _ domain.AccountExport, _ string, seq int, body []byte) error {
	if f.gone > 0 && len(f.chunks) >= f.gone {
		return domain.ErrExportGone
	}
	if seq != len(f.chunks) || len(body) == 0 || len(body) > domain.AccountExportChunkBytes {
		return fmt.Errorf("bad chunk %d of %d bytes", seq, len(body))
	}
	f.chunks = append(f.chunks, slices.Clone(body))
	return nil
}
func (f *fakeAccountExports) Finish(_ context.Context, r domain.AccountExport) error {
	f.request, f.finished = r, true
	return nil
}
func (f *fakeAccountExports) Discard(ctx context.Context, _, _ string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	f.chunks = nil
	return nil
}
func (f *fakeAccountExports) Chunk(_ context.Context, _ domain.AccountExport, seq int) ([]byte, error) {
	return f.chunks[seq], nil
}

type fakeSource struct {
	rows     map[string]int
	size     int
	maxAsked int
}

func (s *fakeSource) Sections() []AccountSection {
	return []AccountSection{{Name: "profile", Lists: []string{"account"}}, {Name: "ledger", Lists: []string{"records", "gaps"}}}
}

func (s *fakeSource) Page(_ context.Context, account, section, list string, after []string, limit int) ([]json.RawMessage, []string, error) {
	if account != "account-1" {
		return nil, nil, errors.New("foreign owner")
	}
	s.maxAsked = max(s.maxAsked, limit)
	start := 0
	if after != nil {
		start, _ = strconv.Atoi(after[0])
	}
	var out []json.RawMessage
	for i := start; i < s.rows[section+"."+list] && len(out) < limit; i++ {
		out = append(out, json.RawMessage(fmt.Sprintf(`{"n":%d,"pad":"%0*d"}`, i, s.size, 0)))
	}
	return out, []string{strconv.Itoa(start + len(out))}, nil
}

type builtDocument struct {
	Format    string                                  `json:"format"`
	AccountID string                                  `json:"account_id"`
	Sections  map[string]map[string][]json.RawMessage `json:"sections"`
	Capped    []string                                `json:"capped"`
	Missing   []string                                `json:"not_included"`
}

func buildAccount(t *testing.T, store *fakeAccountExports, source *fakeSource) builtDocument {
	t.Helper()
	now := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	store.request = domain.AccountExport{ID: "export-1", AccountID: "account-1", Status: domain.StatusRequested, RequestedAt: now}
	p := AccountExportPorts{Clock: func() time.Time { return now }, NewID: func() (string, error) { return "attempt-1", nil }, Store: store, Source: source}
	if err := BuildAccountExport(context.Background(), p, "export-1"); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	for _, chunk := range store.chunks {
		raw = append(raw, chunk...)
	}
	sum := sha256.Sum256(raw)
	if !store.finished || store.request.Status != domain.StatusReady || store.request.SizeBytes != int64(len(raw)) ||
		store.request.SHA256 != hex.EncodeToString(sum[:]) || store.request.Chunks != len(store.chunks) ||
		!store.request.ExpiresAt.Equal(now.Add(domain.DownloadTTL)) {
		t.Fatalf("request not finished as built: %+v", store.request)
	}
	var document builtDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("document is not JSON: %v", err)
	}
	return document
}

func TestBuildAccountExportStreamsEveryPageInBoundedParts(t *testing.T) {
	store, source := &fakeAccountExports{}, &fakeSource{size: 200, rows: map[string]int{"profile.account": 1, "ledger.records": 4321}}
	document := buildAccount(t, store, source)
	if document.Format != domain.AccountExportFormat || document.AccountID != "account-1" {
		t.Fatalf("envelope %+v", document)
	}
	if len(document.Sections["ledger"]["records"]) != 4321 || len(document.Sections["ledger"]["gaps"]) != 0 || document.Sections["ledger"]["gaps"] == nil {
		t.Fatal("ledger lists incomplete")
	}
	if len(store.chunks) < 4 || source.maxAsked > domain.AccountExportPageSize || len(document.Capped) != 0 || len(document.Missing) == 0 {
		t.Fatalf("chunks=%d page=%d capped=%v", len(store.chunks), source.maxAsked, document.Capped)
	}
}

func TestBuildAccountExportNamesCappedLists(t *testing.T) {
	store, source := &fakeAccountExports{}, &fakeSource{size: 1, rows: map[string]int{"ledger.records": domain.AccountExportMaxRows + 1, "ledger.gaps": domain.AccountExportMaxRows}}
	document := buildAccount(t, store, source)
	if len(document.Sections["ledger"]["records"]) != domain.AccountExportMaxRows || !slices.Equal(document.Capped, []string{"ledger.records"}) {
		t.Fatalf("capped %v", document.Capped)
	}
	store, source = &fakeAccountExports{}, &fakeSource{size: 8 << 10, rows: map[string]int{"ledger.records": 5000, "ledger.gaps": 5}}
	document = buildAccount(t, store, source)
	if store.request.SizeBytes > domain.AccountExportMaxBytes || !slices.Equal(document.Capped, []string{"ledger.records", "ledger.gaps"}) {
		t.Fatalf("size=%d capped=%v", store.request.SizeBytes, document.Capped)
	}
}

func openRequest() domain.AccountExport {
	return domain.AccountExport{ID: "export-1", AccountID: "account-1", Status: domain.StatusRequested, RequestedAt: time.Now()}
}

func TestBuildAccountExportStopsWhenTheAccountIsGone(t *testing.T) {
	store := &fakeAccountExports{gone: 1, request: openRequest()}
	p := AccountExportPorts{NewID: func() (string, error) { return "attempt-1", nil }, Store: store, Source: &fakeSource{size: 200, rows: map[string]int{"ledger.records": 4000}}}
	if err := BuildAccountExport(context.Background(), p, "export-1"); err != nil {
		t.Fatal("an erased account must end the job", err)
	}
	if store.finished || len(store.chunks) != 0 {
		t.Fatal("bytes survived the erasure")
	}
}

// A worker that stops mid-build still removes what it wrote, and the job stays
// failed so another delivery builds again.
func TestBuildAccountExportDropsItsPartsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &fakeAccountExports{request: openRequest()}
	source := &fakeSource{size: 200, rows: map[string]int{"ledger.records": 4000}}
	p := AccountExportPorts{NewID: func() (string, error) { return "attempt-1", nil }, Store: store,
		Source: cancellingSource{source, func() {
			if len(store.chunks) > 0 {
				cancel()
			}
		}}}
	if err := BuildAccountExport(ctx, p, "export-1"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled build", err)
	}
	if store.finished || len(store.chunks) != 0 {
		t.Fatal("parts left behind", len(store.chunks))
	}
}

// cancellingSource runs a hook before each page and then honors the context.
type cancellingSource struct {
	*fakeSource
	before func()
}

func (s cancellingSource) Page(ctx context.Context, account, section, list string, after []string, limit int) ([]json.RawMessage, []string, error) {
	s.before()
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	return s.fakeSource.Page(ctx, account, section, list, after, limit)
}

func TestOpenAccountExportRefusesWhatIsNotReady(t *testing.T) {
	now := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		request domain.AccountExport
		want    error
	}{
		"building": {domain.AccountExport{Status: domain.StatusRequested, RequestedAt: now}, domain.ErrBadState},
		"failed":   {domain.AccountExport{Status: domain.StatusFailed}, domain.ErrBadState},
		"expired":  {domain.AccountExport{Status: domain.StatusReady, ExpiresAt: now, Chunks: 1}, domain.ErrExpired},
		"replaced": {domain.AccountExport{Status: domain.StatusReady, ExpiresAt: now.Add(time.Hour)}, domain.ErrExpired},
	} {
		p := AccountExportPorts{Clock: func() time.Time { return now }, Store: &fakeAccountExports{request: tc.request}}
		if _, err := OpenAccountExport(context.Background(), p, "account-1", "export-1"); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
