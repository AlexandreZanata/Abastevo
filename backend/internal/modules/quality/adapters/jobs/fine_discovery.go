package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	quality "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/quality"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters/native"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters/prepared"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/application"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const NativeFineDiscoveryKind = "quality-sanctions-discovery"

// FineDiscovery inspects at most one listed CSV per run. The persistent cursor
// and enqueue acknowledgment share the native source lease. A crash before the
// cursor update safely retries the same deduplicated job, including dead jobs;
// it never replenishes their attempt budget.
type FineDiscovery struct {
	Pool    *pgxpool.Pool
	List    func(context.Context) (native.FineListing, error)
	Inspect func(context.Context, native.FineRef) (application.InventoryEntry, error)
	Enqueue func(context.Context, ImportPayload, string) (platformjobs.EnqueueResult, error)
	Serial  func(context.Context, func(context.Context) error) error
}

func (FineDiscovery) Kind() string { return NativeFineDiscoveryKind }
func (FineDiscovery) Version() int { return 1 }

func (d FineDiscovery) Handle(ctx context.Context, _ platformjobs.Job) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if d.Pool == nil || d.List == nil || d.Inspect == nil || d.Enqueue == nil || d.Serial == nil {
		return fineImportError("discovery ports unavailable")
	}
	return d.Serial(ctx, func(ctx context.Context) error {
		listing, e := d.List(ctx)
		unknown := unknownFineFiles(listing.Unknown)
		if len(listing.Refs) == 0 && unknown != nil {
			return unknown
		}
		if e != nil || len(listing.Refs) == 0 || len(listing.Refs) > 1000 {
			return fineImportError("listing unavailable")
		}
		return errors.Join(d.inspectNext(ctx, slices.Clone(listing.Refs)), unknown)
	})
}

// unknownFineFiles names the files of data that nobody reads, so that a renamed
// or a new one is seen while the known ones go on (B-BR-FINE-02).
func unknownFineFiles(addresses []string) error {
	const named = 5
	if len(addresses) == 0 {
		return nil
	}
	text := "unknown-address: the page points to files of data that are not in the contract, and none of them was downloaded: " +
		strings.Join(addresses[:min(named, len(addresses))], ", ")
	if more := len(addresses) - named; more > 0 {
		text += fmt.Sprintf(", and %d more", more)
	}
	return fineImportError(text)
}

func (d FineDiscovery) inspectNext(ctx context.Context, refs []native.FineRef) error {
	seen := map[string]bool{}
	for _, ref := range refs {
		if native.ValidateFineResourceSelection(ref.URL, ref.Period) != nil || seen[ref.URL] {
			return fineImportError("listing reference refused")
		}
		seen[ref.URL] = true
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].URL < refs[j].URL })
	q := quality.New(d.Pool)
	cursor, e := q.GetDiscoveryCursor(ctx, d.Kind())
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return fineImportError("discovery cursor unavailable")
	}
	next := refs[0]
	for _, ref := range refs {
		if ref.URL > cursor.CursorUrl {
			next = ref
			break
		}
	}
	entry, e := d.Inspect(ctx, next)
	if e != nil {
		return fineImportError("resource inspection unavailable")
	}
	payload := ImportPayload{Version: 1, Source: "sanctions", Stream: "sanction-v1", Edition: next.Period, URL: entry.URL, SHA256: entry.SHA256, Member: entry.Member}
	raw, e := json.Marshal(payload)
	if e != nil || entry.URL != next.URL || entry.Label != next.Period || entry.Bytes == 0 || entry.Bytes > uint64(prepared.MaxBytes) {
		return fineImportError("inspected resource identity refused")
	}
	if _, e = decodeFinePayload(raw); e != nil {
		return e
	}
	recorded, e := recordedEditions(ctx, q, payload.Source, payload.Stream)
	if e != nil {
		return fineImportError("edition ledger unavailable")
	}
	for _, plan := range application.PlanBackfill([]application.InventoryEntry{entry}, recorded) {
		if plan.Action != application.PlanImportNew && plan.Action != application.PlanCorrect {
			continue
		}
		if _, e = d.Enqueue(ctx, payload, discoveryDedupe(payload.Source, payload.Stream, payload.Edition, entry)); e != nil {
			return fineImportError("import enqueue unavailable")
		}
	}
	if e = q.SetDiscoveryCursor(ctx, quality.SetDiscoveryCursorParams{Kind: d.Kind(), CursorUrl: next.URL}); e != nil {
		return fineImportError("discovery cursor acknowledgement unavailable")
	}
	return nil
}
