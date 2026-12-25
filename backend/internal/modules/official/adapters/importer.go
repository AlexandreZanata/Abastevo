package adapters

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// Importer stages and publishes official revisions.
type Importer struct {
	pool *pgxpool.Pool
}

// NewImporter wires the owned generated queries to a pool.
func NewImporter(pool *pgxpool.Pool) *Importer {
	return &Importer{pool: pool}
}

func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	hexed := hex.EncodeToString(b[:])
	return hexed[0:8] + "-" + hexed[8:12] + "-" + hexed[12:16] + "-" +
		hexed[16:20] + "-" + hexed[20:32], nil
}

func mustUUID(text string) (pgtype.UUID, error) {
	clean := strings.ReplaceAll(text, "-", "")
	raw, err := hex.DecodeString(clean)
	if err != nil || len(raw) != 16 {
		return pgtype.UUID{}, errors.New("adapters: malformed UUID")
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

func pgDate(t time.Time) pgtype.Date {
	return pgtype.Date{Time: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

// lockSurveyWindow serializes every decision that can publish or repoint one
// survey window. A transaction-scoped advisory lock covers the first
// publication too: FOR UPDATE alone cannot lock a pointer row that does not
// exist yet. Begin, Stage and Finish all take this lock before the revision
// row, so their lock order has no cycle.
func lockSurveyWindow(ctx context.Context, tx pgx.Tx, surveyStart, surveyEnd time.Time) error {
	key := "official-window:" + pgDate(surveyStart).Time.Format("2006-01-02") + ":" + pgDate(surveyEnd).Time.Format("2006-01-02")
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", key)
	return err
}

// BeginResult opens one import attempt.
type BeginResult struct {
	RunID            string
	RevisionID       string
	NoOp             bool
	ExistingRevision string
	// Held says that an earlier, equal run was refused, and Refused why. The
	// first releases did not keep the reason.
	Held        bool
	Refused     string
	SurveyStart time.Time
	SurveyEnd   time.Time
}

// BeginRun records an import run and its staging revision atomically, or
// converges on an already attempted identical triple instead of crashing:
//   - completed: no-op, the accepted revision stands;
//   - failed (terminal verdict recorded): no-op, the recorded outcome stands;
//   - running: resume or adopt the same run: an orphaned run (no revision,
//     e.g. interrupted between the two inserts before this transaction
//     existed) gains its staging revision here, validated against the
//     persisted published state, never just the retry parameters.
//
// Run and revision are created in one transaction fenced by an advisory
// lock on the import identity, so concurrent identical begins converge on
// a single run+revision pair and a cancelled attempt persists nothing.
// Restaging is idempotent; a concurrent duplicate converges on the same
// revision and its FinishRun fails visibly once the first commits.
//
// A failed earlier run never blocks a retry: only new bytes (or a new parser
// version) open a new attempt.
func (im *Importer) BeginRun(ctx context.Context, key domain.ImportKey, surveyStart, surveyEnd time.Time) (BeginResult, error) {
	tx, err := im.pool.Begin(ctx)
	if err != nil {
		return BeginResult{}, err
	}
	// Rollback is a no-op after a successful commit. Every error path
	// below leaves no partial run behind.
	defer func() { _ = tx.Rollback(ctx) }()
	q := official.New(tx)
	identity := key.SourceURL + "\n" + key.SourceChecksum + "\n" + key.ParserVersion
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", identity); err != nil {
		return BeginResult{}, err
	}
	if existing, err := q.GetImportRunByIdentity(ctx, official.GetImportRunByIdentityParams{
		SourceUrl:      key.SourceURL,
		SourceChecksum: key.SourceChecksum,
		ParserVersion:  key.ParserVersion,
	}); err == nil {
		res, err := convergeImportRun(ctx, tx, q, key, existing, surveyStart, surveyEnd)
		if err != nil {
			return BeginResult{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return BeginResult{}, err
		}
		return res, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return BeginResult{}, err
	}
	runText, err := newUUIDv4()
	if err != nil {
		return BeginResult{}, err
	}
	runID, err := mustUUID(runText)
	if err != nil {
		return BeginResult{}, err
	}
	created, err := q.CreateImportRunIfAbsent(ctx, official.CreateImportRunIfAbsentParams{
		ID:             runID,
		SourceUrl:      key.SourceURL,
		SourceChecksum: key.SourceChecksum,
		ParserVersion:  key.ParserVersion,
	})
	if err != nil {
		return BeginResult{}, err
	}
	if created == 0 {
		// The identity lock normally makes this unreachable, but an
		// ON CONFLICT no-op never aborts the transaction: re-read the
		// winner and converge on its persisted state.
		existing, rerr := q.GetImportRunByIdentity(ctx, official.GetImportRunByIdentityParams{
			SourceUrl:      key.SourceURL,
			SourceChecksum: key.SourceChecksum,
			ParserVersion:  key.ParserVersion,
		})
		if rerr != nil {
			return BeginResult{}, rerr
		}
		res, rerr := convergeImportRun(ctx, tx, q, key, existing, surveyStart, surveyEnd)
		if rerr != nil {
			return BeginResult{}, rerr
		}
		if err := tx.Commit(ctx); err != nil {
			return BeginResult{}, err
		}
		return res, nil
	}
	if err := lockSurveyWindow(ctx, tx, surveyStart, surveyEnd); err != nil {
		return BeginResult{}, err
	}
	revText, err := openStagingRevision(ctx, q, runID, surveyStart, surveyEnd)
	if err != nil {
		return BeginResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return BeginResult{}, err
	}
	return BeginResult{
		RunID: runText, RevisionID: revText,
		SurveyStart: surveyStart, SurveyEnd: surveyEnd,
	}, nil
}

// openStagingRevision creates the staging revision for a run, binding its
// supersession edge to the persisted published state — never just to the
// retry parameters. A corrected import supersedes the latest published
// revision for the same survey window; an older-week correction never
// supersedes a newer week merely because it was published later.
func openStagingRevision(ctx context.Context, q *official.Queries, runID pgtype.UUID, surveyStart, surveyEnd time.Time) (string, error) {
	revText, err := newUUIDv4()
	if err != nil {
		return "", err
	}
	revID, err := mustUUID(revText)
	if err != nil {
		return "", err
	}
	var supersedes pgtype.UUID
	if latest, err := q.GetLatestPublishedRevisionForWindow(ctx, official.GetLatestPublishedRevisionForWindowParams{
		SurveyStart: pgDate(surveyStart),
		SurveyEnd:   pgDate(surveyEnd),
	}); err == nil {
		supersedes = latest.ID
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if _, err := q.CreateRevision(ctx, official.CreateRevisionParams{
		ID:                   revID,
		ImportRunID:          runID,
		SurveyStart:          pgDate(surveyStart),
		SurveyEnd:            pgDate(surveyEnd),
		SupersedesRevisionID: supersedes,
	}); err != nil {
		return "", err
	}
	return revText, nil
}

// convergeImportRun resolves an already recorded identical import triple to
// a no-op (terminal verdict recorded) or to a resume of its staging run. A
// running attempt without a revision — an orphan left by an interruption
// between the two inserts — is adopted here: the missing staging revision
// is created with its supersession edge validated against the persisted
// published state, so an incomplete state is never silently completed.
func convergeImportRun(ctx context.Context, tx pgx.Tx, q *official.Queries, key domain.ImportKey, existing official.GetImportRunByIdentityRow, surveyStart, surveyEnd time.Time) (BeginResult, error) {
	switch existing.Status {
	case domain.RunCompleted, domain.RunFailed:
		reason, held := refusal(existing)
		return BeginResult{NoOp: true, ExistingRevision: "", Held: held, Refused: reason}, nil
	default:
		rev, err := q.GetRevisionByRun(ctx, existing.ID)
		if err == nil {
			if err := requireSameSurveyWindow(rev, surveyStart, surveyEnd); err != nil {
				return BeginResult{}, err
			}
			if err := lockSurveyWindow(ctx, tx, rev.SurveyStart.Time, rev.SurveyEnd.Time); err != nil {
				return BeginResult{}, err
			}
			locked, err := q.LockRevision(ctx, rev.ID)
			if err != nil {
				return BeginResult{}, err
			}
			if locked.Status != domain.RevisionStaging {
				return BeginResult{}, fmt.Errorf("adapters: import of %s already %s", key.SourceURL, locked.Status)
			}
			return BeginResult{
				RunID: uuidString(existing.ID), RevisionID: uuidString(locked.ID),
				SurveyStart: locked.SurveyStart.Time, SurveyEnd: locked.SurveyEnd.Time,
			}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return BeginResult{}, err
		}
		if err := lockSurveyWindow(ctx, tx, surveyStart, surveyEnd); err != nil {
			return BeginResult{}, err
		}
		revText, err := openStagingRevision(ctx, q, existing.ID, surveyStart, surveyEnd)
		if err != nil {
			return BeginResult{}, err
		}
		return BeginResult{
			RunID: uuidString(existing.ID), RevisionID: revText,
			SurveyStart: surveyStart, SurveyEnd: surveyEnd,
		}, nil
	}
}

// refusal reads why a run was refused. Older runs do not name it.
func refusal(run official.GetImportRunByIdentityRow) (reason string, held bool) {
	var evidence struct {
		Refused string `json:"refused"`
	}
	_ = json.Unmarshal(run.ErrorSummary, &evidence)
	return evidence.Refused, run.Status == domain.RunFailed
}

// Refusal reports whether this content was already refused, and why.
func (im *Importer) Refusal(ctx context.Context, key domain.ImportKey) (reason string, held bool, err error) {
	run, err := official.New(im.pool).GetImportRunByIdentity(ctx, official.GetImportRunByIdentityParams{
		SourceUrl:      key.SourceURL,
		SourceChecksum: key.SourceChecksum,
		ParserVersion:  key.ParserVersion,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	reason, held = refusal(run)
	return reason, held, nil
}

// requireSameSurveyWindow rejects a retry that reuses the import identity for
// a different period. The persisted revision owns the window; returning the
// caller's dates would silently stage facts under the wrong week.
func requireSameSurveyWindow(rev official.OfficialRevision, surveyStart, surveyEnd time.Time) error {
	start := pgDate(surveyStart)
	end := pgDate(surveyEnd)
	if rev.SurveyStart.Time.Format("2006-01-02") != start.Time.Format("2006-01-02") ||
		rev.SurveyEnd.Time.Format("2006-01-02") != end.Time.Format("2006-01-02") {
		return fmt.Errorf("adapters: import already has survey window %s..%s, requested %s..%s",
			rev.SurveyStart.Time.Format("2006-01-02"), rev.SurveyEnd.Time.Format("2006-01-02"),
			start.Time.Format("2006-01-02"), end.Time.Format("2006-01-02"))
	}
	return nil
}

// stageChunk bounds the rows of one insert statement.
const stageChunk = 5000

// StageBatch stores validated rows of one revision in one transaction, counting
// staged rows and quarantining conflicting duplicates instead of overwriting.
// Restaging identical rows is a no-op. Tallies accumulate in q for the finish
// verdict. The rows already staged are read once and the new ones are inserted
// together, so a whole survey week costs a few statements (B-BR-HIST-02).
func (im *Importer) StageBatch(ctx context.Context, revisionID string, rows []domain.PriceRow, q *domain.QuarantineTally) (int64, error) {
	revUUID, err := mustUUID(revisionID)
	if err != nil {
		return 0, domain.ErrUnknownRevision
	}
	head, err := official.New(im.pool).GetRevision(ctx, revUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, domain.ErrUnknownRevision
		}
		return 0, err
	}
	tx, err := im.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockSurveyWindow(ctx, tx, head.SurveyStart.Time, head.SurveyEnd.Time); err != nil {
		return 0, err
	}
	qq := official.New(tx)
	rev, err := qq.LockRevision(ctx, revUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, domain.ErrUnknownRevision
		}
		return 0, err
	}
	if rev.Status != domain.RevisionStaging {
		return 0, fmt.Errorf("%w: revision %s is %s", domain.ErrRevisionFrozen, revisionID, rev.Status)
	}
	stored, err := qq.ListStagedRows(ctx, revUUID)
	if err != nil {
		return 0, err
	}
	bySource := make(map[int32]official.ListStagedRowsRow, len(stored))
	// Every stored row of one price key has the same amount: a different one
	// was quarantined when it arrived.
	amounts := make(map[priceKey]int64, len(stored)+len(rows))
	for _, row := range stored {
		bySource[row.SourceRow] = row
		amounts[priceKey{row.StationID, row.FuelProduct, row.Unit, dayText(row.CollectedOn.Time)}] = row.AmountMilliBrl
	}
	// A batch either commits whole or leaves the revision untouched. Tallies
	// are merged only after commit so a rejected batch cannot inflate the
	// caller's review counts.
	var local domain.QuarantineTally
	var staged int64
	fresh := official.StageStationPricesParams{RevisionID: revUUID}
	for _, row := range rows {
		stationUUID, err := mustUUID(row.StationID)
		if err != nil {
			return 0, err
		}
		source := int32(row.SourceRow)
		if existing, ok := bySource[source]; ok {
			if !sameStagedRow(existing, stationUUID, row) {
				return 0, fmt.Errorf("%w: revision %s source row %d", domain.ErrDivergentRestage, revisionID, row.SourceRow)
			}
			staged++
			continue
		}
		key := priceKey{stationUUID, row.Product, row.Unit, dayText(row.CollectedOn)}
		if amount, ok := amounts[key]; ok && amount != row.AmountMilli {
			local.Add("conflicting-duplicate", row.StationID+"/"+row.Product)
			continue
		}
		amounts[key] = row.AmountMilli
		bySource[source] = official.ListStagedRowsRow{
			SourceRow: source, StationID: stationUUID, FuelProduct: row.Product, Unit: row.Unit,
			AmountMilliBrl: row.AmountMilli, RawPriceText: row.RawText, CollectedOn: pgDate(row.CollectedOn),
		}
		id, err := newUUIDv7(time.Now())
		if err != nil {
			return 0, err
		}
		fresh.Ids = append(fresh.Ids, id)
		fresh.StationIds = append(fresh.StationIds, stationUUID)
		fresh.FuelProducts = append(fresh.FuelProducts, row.Product)
		fresh.Units = append(fresh.Units, row.Unit)
		fresh.Amounts = append(fresh.Amounts, row.AmountMilli)
		fresh.RawPriceTexts = append(fresh.RawPriceTexts, row.RawText)
		fresh.CollectedDays = append(fresh.CollectedDays, pgDate(row.CollectedOn))
		fresh.SourceRows = append(fresh.SourceRows, source)
		staged++
	}
	for from := 0; from < len(fresh.Ids); from += stageChunk {
		to := min(from+stageChunk, len(fresh.Ids))
		inserted, err := qq.StageStationPrices(ctx, official.StageStationPricesParams{
			RevisionID: revUUID, Ids: fresh.Ids[from:to], StationIds: fresh.StationIds[from:to],
			FuelProducts: fresh.FuelProducts[from:to], Units: fresh.Units[from:to],
			Amounts: fresh.Amounts[from:to], RawPriceTexts: fresh.RawPriceTexts[from:to],
			CollectedDays: fresh.CollectedDays[from:to], SourceRows: fresh.SourceRows[from:to],
		})
		if err != nil {
			return 0, err
		}
		if inserted != int64(to-from) {
			return 0, fmt.Errorf("adapters: staged %d of %d rows", inserted, to-from)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	mergeTally(q, local)
	return staged, nil
}

// priceKey is one price of one station on one day.
type priceKey struct {
	station   pgtype.UUID
	product   string
	unit      string
	collected string
}

func dayText(t time.Time) string { return t.Format("2006-01-02") }

// newUUIDv7 mints a time-ordered identifier, so the rows of a week sit together
// at the end of the primary key instead of touching all of its pages.
func newUUIDv7(now time.Time) (pgtype.UUID, error) {
	id := pgtype.UUID{Valid: true}
	if _, err := rand.Read(id.Bytes[6:]); err != nil {
		return pgtype.UUID{}, err
	}
	ms := uint64(now.UnixMilli())
	for i := range 6 {
		id.Bytes[i] = byte(ms >> (40 - 8*i))
	}
	id.Bytes[6] = id.Bytes[6]&0x0f | 0x70
	id.Bytes[8] = id.Bytes[8]&0x3f | 0x80
	return id, nil
}

func sameStagedRow(existing official.ListStagedRowsRow, station pgtype.UUID, row domain.PriceRow) bool {
	return existing.StationID == station &&
		existing.FuelProduct == row.Product &&
		existing.Unit == row.Unit &&
		existing.AmountMilliBrl == row.AmountMilli &&
		existing.RawPriceText == row.RawText &&
		existing.CollectedOn.Valid &&
		dayText(existing.CollectedOn.Time) == dayText(row.CollectedOn)
}

func mergeTally(dst *domain.QuarantineTally, src domain.QuarantineTally) {
	if len(src.Counts) > 0 {
		if dst.Counts == nil {
			dst.Counts = map[string]int64{}
		}
		for reason, count := range src.Counts {
			dst.Counts[reason] += count
		}
	}
	for _, sample := range src.Samples {
		if len(dst.Samples) >= 20 {
			break
		}
		dst.Samples = append(dst.Samples, sample)
	}
}

// FinishResult reports the publication outcome.
type FinishResult struct {
	Verdict    domain.Verdict
	RevisionID string
	Published  bool
}

// FinishRun validates staged counts against the review gate and, on
// publish, marks the run and revision and switches the per-survey pointer
// in a single transaction. The survey-window advisory lock serializes the
// read of the predecessor, eligibility, publication and pointer switch, so
// two competing finishes can never both publish against the same state.
// Staging writes take the same lock and revision row, freezing the reviewed
// set once the terminal decision commits. Anything that does not publish
// leaves the pointer untouched; an interrupted transaction leaves no
// partial run, revision or pointer change.
func (im *Importer) FinishRun(ctx context.Context, runID, revisionID string, q *domain.QuarantineTally) (FinishResult, error) {
	return im.FinishWeek(ctx, runID, revisionID, q, nil)
}

// FinishWeek is FinishRun with the city averages of the same sheet. They are
// stored in the publishing transaction, or not at all.
func (im *Importer) FinishWeek(ctx context.Context, runID, revisionID string, q *domain.QuarantineTally, cities *CitySnapshot) (FinishResult, error) {
	return im.finishWeek(ctx, runID, revisionID, q, cities, false)
}

// FinishPastWeek is FinishWeek for a week that arrives out of order. Its rows are
// compared only with the week right before it: when that one is still missing,
// an older one says nothing about this week (B-BR-HIST-11).
func (im *Importer) FinishPastWeek(ctx context.Context, runID, revisionID string, q *domain.QuarantineTally, cities *CitySnapshot) (FinishResult, error) {
	return im.finishWeek(ctx, runID, revisionID, q, cities, true)
}

func (im *Importer) finishWeek(ctx context.Context, runID, revisionID string, q *domain.QuarantineTally, cities *CitySnapshot, past bool) (FinishResult, error) {
	revUUID, err := mustUUID(revisionID)
	if err != nil {
		return FinishResult{}, domain.ErrUnknownRevision
	}
	runUUID, err := mustUUID(runID)
	if err != nil {
		return FinishResult{}, err
	}
	head, err := official.New(im.pool).GetRevision(ctx, revUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return FinishResult{}, domain.ErrUnknownRevision
		}
		return FinishResult{}, err
	}
	if head.ImportRunID != runUUID {
		return FinishResult{}, fmt.Errorf("adapters: revision %s does not belong to run %s", revisionID, runID)
	}
	tx, err := im.pool.Begin(ctx)
	if err != nil {
		return FinishResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockSurveyWindow(ctx, tx, head.SurveyStart.Time, head.SurveyEnd.Time); err != nil {
		return FinishResult{}, err
	}
	tq := official.New(tx)
	rev, err := tq.LockRevision(ctx, revUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return FinishResult{}, domain.ErrUnknownRevision
		}
		return FinishResult{}, err
	}
	if rev.ImportRunID != runUUID {
		return FinishResult{}, fmt.Errorf("adapters: revision %s does not belong to run %s", revisionID, runID)
	}
	run, err := tq.GetImportRunByID(ctx, runUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return FinishResult{}, fmt.Errorf("adapters: run %s does not exist", runID)
		}
		return FinishResult{}, err
	}
	switch rev.Status {
	case domain.RevisionPublished:
		// A duplicate finish of the same revision is idempotent only while
		// it is still the window's current facts.
		if err := requireTerminalRun(run.Status, domain.RunCompleted); err != nil {
			return FinishResult{}, err
		}
		current, currentExists, err := currentPointer(ctx, tq, rev)
		if err != nil {
			return FinishResult{}, err
		}
		if currentExists && current == revUUID {
			if err := tx.Commit(ctx); err != nil {
				return FinishResult{}, err
			}
			return FinishResult{Verdict: domain.Verdict{Publish: true}, RevisionID: revisionID, Published: true}, nil
		}
		return FinishResult{Verdict: domain.Verdict{Reason: "not-current"}, RevisionID: revisionID, Published: false}, nil
	case domain.RevisionSuperseded:
		if err := requireTerminalRun(run.Status, domain.RunCompleted); err != nil {
			return FinishResult{}, err
		}
		return FinishResult{Verdict: domain.Verdict{Reason: "superseded"}, RevisionID: revisionID, Published: false}, nil
	case domain.RevisionFailed, domain.RevisionNeedsReview:
		if err := requireTerminalRun(run.Status, domain.RunFailed); err != nil {
			return FinishResult{}, err
		}
		return FinishResult{Verdict: domain.Verdict{Reason: "revision-" + rev.Status}, RevisionID: revisionID, Published: false}, nil
	case domain.RevisionStaging:
		if run.Status != domain.RunRunning {
			return FinishResult{}, fmt.Errorf("adapters: run %s is %s while revision %s is staging", runID, run.Status, revisionID)
		}
	default:
		return FinishResult{}, fmt.Errorf("adapters: revision %s has unknown status %q", revisionID, rev.Status)
	}
	staged, err := tq.CountRevisionRows(ctx, revUUID)
	if err != nil {
		return FinishResult{}, err
	}
	var prevTotal int64
	hasPrev := false
	if rev.SupersedesRevisionID.Valid {
		if prev, err := tq.GetRevision(ctx, rev.SupersedesRevisionID); err == nil && prev.Status == domain.RevisionPublished {
			if n, err := tq.CountRevisionRows(ctx, rev.SupersedesRevisionID); err == nil {
				prevTotal, hasPrev = n, true
			}
		}
	} else {
		// First publication for this window: compare against the previous
		// chronological week, not whatever happened to publish most recently.
		prev, err := tq.GetLatestPublishedRevisionBeforeWindow(ctx, rev.SurveyStart)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return FinishResult{}, err
		case past && !prev.SurveyEnd.Time.AddDate(0, 0, 1).Equal(rev.SurveyStart.Time):
		default:
			if n, err := tq.CountRevisionRows(ctx, prev.ID); err == nil {
				prevTotal, hasPrev = n, true
			}
		}
	}
	current, currentExists, err := currentPointer(ctx, tq, rev)
	if err != nil {
		return FinishResult{}, err
	}
	// Only a revision built against the still-current predecessor may
	// switch the pointer. A first publication requires an empty pointer; a
	// correction requires the pointer to still name the revision it read at
	// Begin. Anything newer retires this revision as superseded instead of
	// repointing accepted facts.
	stale := false
	if rev.SupersedesRevisionID.Valid {
		stale = !currentExists || current != rev.SupersedesRevisionID
	} else {
		stale = currentExists
	}
	var unlisted int64
	for _, rows := range q.Unlisted {
		unlisted += rows
	}
	verdict := domain.ReviewSheet(staged, unlisted, q.Total(), prevTotal, hasPrev)
	counts, _ := json.Marshal(map[string]int64{"staged": staged, "quarantined": q.Total()})
	evidence := map[string]any{"reasons": q.Counts, "samples": q.Samples}
	if len(q.Admitted) > 0 {
		evidence["admitted"] = q.Admitted
	}
	if len(q.Unlisted) > 0 {
		evidence["unlisted"] = q.Unlisted
	}
	if !verdict.Publish {
		evidence["refused"] = verdict.Reason
	}
	summary, _ := json.Marshal(evidence)
	runStatus := domain.RunCompleted
	revStatus := domain.RevisionPublished
	if !verdict.Publish {
		runStatus = domain.RunFailed
		revStatus = domain.RevisionFailed
		if verdict.Reason == "quarantine-share" || verdict.Reason == "row-drop" {
			revStatus = domain.RevisionNeedsReview
		}
	}
	if verdict.Publish && stale {
		runStatus = domain.RunCompleted
		revStatus = domain.RevisionSuperseded
	}
	affected, err := tq.FinishImportRun(ctx, official.FinishImportRunParams{
		ID:           runUUID,
		Status:       runStatus,
		RowCounts:    counts,
		ErrorSummary: summary,
	})
	if err := checkedRows(affected, err, "finish import run"); err != nil {
		return FinishResult{}, err
	}
	switch {
	case !verdict.Publish:
		affected, err = tq.RejectStagingRevision(ctx, official.RejectStagingRevisionParams{
			ID:     revUUID,
			Status: revStatus,
		})
		if err := checkedRows(affected, err, "reject revision"); err != nil {
			return FinishResult{}, err
		}
	case stale:
		affected, err = tq.RetireStagingRevision(ctx, revUUID)
		if err := checkedRows(affected, err, "retire revision"); err != nil {
			return FinishResult{}, err
		}
		verdict = domain.Verdict{Reason: "superseded"}
	default:
		affected, err = tq.PublishStagingRevision(ctx, revUUID)
		if err := checkedRows(affected, err, "publish revision"); err != nil {
			return FinishResult{}, err
		}
		affected, err = tq.SwitchCurrentRevision(ctx, official.SwitchCurrentRevisionParams{
			SurveyStart: rev.SurveyStart,
			SurveyEnd:   rev.SurveyEnd,
			RevisionID:  revUUID,
		})
		if err := checkedRows(affected, err, "switch current revision"); err != nil {
			return FinishResult{}, err
		}
		if cities != nil {
			if err := storeCities(ctx, tq, rev, *cities, unlisted > 0); err != nil {
				return FinishResult{}, err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return FinishResult{}, err
	}
	return FinishResult{Verdict: verdict, RevisionID: revisionID, Published: verdict.Publish && !stale}, nil
}

func currentPointer(ctx context.Context, q *official.Queries, rev official.OfficialRevision) (pgtype.UUID, bool, error) {
	current, err := q.GetCurrentPointer(ctx, official.GetCurrentPointerParams{
		SurveyStart: rev.SurveyStart,
		SurveyEnd:   rev.SurveyEnd,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, false, nil
		}
		return pgtype.UUID{}, false, err
	}
	return current, true, nil
}

func checkedRows(affected int64, err error, action string) error {
	if err != nil {
		return err
	}
	if affected != 1 {
		return fmt.Errorf("adapters: %s affected %d rows, want 1", action, affected)
	}
	return nil
}

func requireTerminalRun(status, want string) error {
	if status != want {
		return fmt.Errorf("adapters: run is %s while revision is terminal (%s expected)", status, want)
	}
	return nil
}

// CurrentRevision returns the published revision for a survey window, or
// ErrUnknownRevision when nothing was ever published for it.
func (im *Importer) CurrentRevision(ctx context.Context, surveyStart, surveyEnd time.Time) (string, error) {
	rev, err := official.New(im.pool).GetCurrentPointer(ctx, official.GetCurrentPointerParams{
		SurveyStart: pgDate(surveyStart),
		SurveyEnd:   pgDate(surveyEnd),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", domain.ErrUnknownRevision
		}
		return "", err
	}
	return uuidString(rev), nil
}

// Sheet names the file that published prices come from. The zero Sheet means
// that the week has none.
type Sheet struct{ SourceURL, Checksum string }

// CurrentSheet returns the file behind the published prices of a survey week.
func (im *Importer) CurrentSheet(ctx context.Context, surveyStart, surveyEnd time.Time) (Sheet, error) {
	row, err := official.New(im.pool).CurrentSheet(ctx, official.CurrentSheetParams{
		SurveyStart: pgDate(surveyStart), SurveyEnd: pgDate(surveyEnd),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Sheet{}, nil
	}
	return Sheet{SourceURL: row.SourceUrl, Checksum: row.SourceChecksum}, err
}

// IsCurrentSheet reports whether the published prices of a survey week came from
// the sheet with this checksum. One that waits for review or was replaced did not.
func (im *Importer) IsCurrentSheet(ctx context.Context, surveyStart, surveyEnd time.Time, checksum string) (bool, error) {
	return official.New(im.pool).IsCurrentSheet(ctx, official.IsCurrentSheetParams{
		SurveyStart: pgDate(surveyStart), SurveyEnd: pgDate(surveyEnd), SourceChecksum: checksum,
	})
}
