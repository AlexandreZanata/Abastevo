package jobs

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	quality "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/quality"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters/native"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/application"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// LiveDiscovery plans bounded chunks from the live official PMQC listing.
// Every run fetches the verified page, inspects the next listed archive
// (bounds and member enumeration live behind Inspect), plans its monthly
// members against the ledger and enqueues one import job per new or
// corrected edition. A durable cursor walks the listing archive by archive;
// converged enqueues never charge the budget, so a bounded run can never
// starve later members, and the cursor only advances once the inspected
// archive was fully planned. No listing entry with an unpublished href is
// ever invented.
//
// An archive that cannot be read fails the job with its name, and the next
// readable one is planned all the same (B-BR-PMQC-03).
type LiveDiscovery struct {
	Pool    *pgxpool.Pool
	Source  string
	Stream  string
	List    func(ctx context.Context) ([]native.ArchiveRef, error)
	Inspect func(ctx context.Context, ref native.ArchiveRef) ([]application.InventoryEntry, error)
	Enqueue func(ctx context.Context, payload ImportPayload, dedupe string) (platformjobs.EnqueueResult, error)
	// MaxEnqueues bounds created jobs per run; it must exceed the members of
	// any real archive so one inspection completes, and exists only to keep a
	// pathological listing finite.
	MaxEnqueues int
}

func (LiveDiscovery) Kind() string { return "quality-discovery" }

// Version implements jobs.Handler.
func (LiveDiscovery) Version() int { return 1 }

func (d LiveDiscovery) maxEnqueues() int {
	if d.MaxEnqueues <= 0 {
		return 16
	}
	return d.MaxEnqueues
}

func liveDiscoveryError(code string) error { return errors.New("live discovery: " + code) }

// maxInspections bounds the downloads of one run, also when no archive can be read.
const maxInspections = 3

// Handle inspects the archives after the durable cursor until one can be read,
// and enqueues its planned members. The cursor advances only after the whole
// inspected archive was planned; an archive whose planned imports exceeded the
// defensive cap is re-inspected next run, where already-created jobs converge
// and no longer charge the budget. A bad archive is asked for again by each
// attempt of the job, and the last one leaves it behind.
func (d LiveDiscovery) Handle(ctx context.Context, job platformjobs.Job) error {
	if d.Pool == nil || d.List == nil || d.Inspect == nil || d.Enqueue == nil || d.Source == "" || d.Stream == "" {
		return liveDiscoveryError("ports unavailable")
	}
	refs, err := d.List(ctx)
	if err != nil {
		return err
	}
	refs, err = uniqueRefs(refs)
	if err != nil {
		return err
	}
	q := quality.New(d.Pool)
	next, err := d.nextRefs(ctx, q, refs)
	if err != nil {
		return err
	}
	var bad []string
	passed := ""
	for _, ref := range next {
		entries, err := d.Inspect(ctx, ref)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			bad = append(bad, path.Base(ref.URL)+": "+err.Error())
			passed = ref.Cursor()
			continue
		}
		complete, err := d.plan(ctx, q, ref, refs, entries)
		if err != nil {
			return err
		}
		if complete {
			passed = ref.Cursor()
		}
		break
	}
	lastAttempt := job.MaxAttempts > 0 && job.Attempts >= job.MaxAttempts
	if passed != "" && (len(bad) == 0 || lastAttempt) {
		if err := q.SetDiscoveryCursor(ctx, quality.SetDiscoveryCursorParams{Kind: d.Kind(), CursorUrl: passed}); err != nil {
			return err
		}
	}
	if len(bad) > 0 {
		return liveDiscoveryError("archive not read: " + strings.Join(bad, "; "))
	}
	return nil
}

// plan enqueues the months of one archive and tells whether all of them were
// planned within the budget of the run.
func (d LiveDiscovery) plan(ctx context.Context, q *quality.Queries, ref native.ArchiveRef, refs []native.ArchiveRef, entries []application.InventoryEntry) (bool, error) {
	recorded, err := recordedEditions(ctx, q, d.Source, d.Stream)
	if err != nil {
		return false, err
	}
	if ref.IsAnnual() {
		var listed []string
		for _, other := range refs {
			if !other.IsAnnual() {
				listed = append(listed, other.Year+"-"+other.Month)
			}
		}
		entries = application.FromAnnualArchive(entries, listed, recorded)
	}
	enqueued := 0
	for _, plan := range application.PlanBackfill(entries, recorded) {
		if plan.Action != application.PlanImportNew && plan.Action != application.PlanCorrect {
			continue
		}
		if enqueued >= d.maxEnqueues() {
			return false, nil
		}
		entry := findEntry(entries, plan.Label)
		result, eerr := d.Enqueue(ctx, ImportPayload{
			Version: 1, Source: d.Source, Stream: d.Stream,
			Edition: plan.Label, URL: entry.URL, SHA256: entry.SHA256, Member: entry.Member,
		}, discoveryDedupe(d.Source, d.Stream, plan.Label, entry))
		if eerr != nil {
			return false, eerr
		}
		if result.Created {
			enqueued++
		}
	}
	return true, nil
}

// nextRefs gives the listed archives that one run may ask for: those after the
// durable cursor, going back to the first once the whole listing was covered.
func (d LiveDiscovery) nextRefs(ctx context.Context, q *quality.Queries, refs []native.ArchiveRef) ([]native.ArchiveRef, error) {
	cursor, err := q.GetDiscoveryCursor(ctx, d.Kind())
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	first := max(0, slices.IndexFunc(refs, func(ref native.ArchiveRef) bool { return ref.Cursor() > cursor.CursorUrl }))
	order := slices.Concat(refs[first:], refs[:first])
	return order[:min(len(order), maxInspections)], nil
}

// uniqueRefs re-checks verified URL uniqueness so a page assembled from
// several sources can never duplicate one archive in a single run.
func uniqueRefs(refs []native.ArchiveRef) ([]native.ArchiveRef, error) {
	if len(refs) == 0 {
		return nil, liveDiscoveryError("listing empty")
	}
	seen := map[string]bool{}
	out := make([]native.ArchiveRef, 0, len(refs))
	for _, ref := range refs {
		if native.ValidateURL(ref.URL) != nil || seen[ref.URL] {
			return nil, liveDiscoveryError("listing reference refused")
		}
		seen[ref.URL] = true
		out = append(out, ref)
	}
	return out, nil
}

// readerVersion counts the forms that the readers of the three sources learned.
// Raise it with every change that accepts a file refused before: discovery then
// queues the refused files once more, because a dead import keeps its key for ever
// and the same bytes would never be read again (B-BR-QUALITY-01). A published file
// is not queued again, whatever this number is.
const readerVersion = "reader-2"

func discoveryDedupe(source, stream, label string, entry application.InventoryEntry) string {
	return strings.Join([]string{source, stream, label, application.ResourceIdentity(entry.SHA256, entry.Member), readerVersion}, "\x1f")
}
