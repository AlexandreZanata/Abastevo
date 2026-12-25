package domain

import (
	"errors"
	"time"
)

// Review thresholds, versioned with the gate (ANP_INGESTION stage 6).
// Comparisons are strict: exactly 1% quarantined or exactly 20% fewer rows
// still publishes; anything beyond needs an operator.
const (
	MaxQuarantineShare = 0.01
	MaxRowDropShare    = 0.20
)

// Run and revision lifecycle states.
const (
	RunRunning   = "running"
	RunCompleted = "completed"
	RunFailed    = "failed"

	RevisionStaging     = "staging"
	RevisionPublished   = "published"
	RevisionFailed      = "failed"
	RevisionNeedsReview = "needs-review"
	// RevisionSuperseded retires a staging revision whose survey window
	// moved on while it was still open: a late finish must never repoint
	// the current pointer at stale facts.
	RevisionSuperseded = "superseded"
)

var (
	ErrEmptyRevision   = errors.New("official: nothing staged to publish")
	ErrNeedsReview     = errors.New("official: operator review required")
	ErrUnknownRevision = errors.New("official: unknown revision")
	ErrDuplicateImport = errors.New("official: identical bytes already imported")
	// ErrRevisionFrozen rejects any staging write after the terminal
	// publication decision. The reviewed set is immutable once the
	// revision leaves staging.
	ErrRevisionFrozen = errors.New("official: revision is no longer mutable")
	// ErrDivergentRestage rejects a resumed batch that reuses a source row
	// number with different facts. Identical retries remain no-ops.
	ErrDivergentRestage = errors.New("official: divergent restage of a source row")
)

// Verdict is the review-gate outcome for one staged revision. Reason is the code
// of the first finding.
type Verdict struct {
	Publish  bool
	Reason   string
	Findings []Finding
	// Notices are worth telling and hold nothing.
	Notices []Finding
}

// ReviewGate decides whether staged counts may publish. prevTotal is the
// comparable published row count with hasPrev false on first import.
// Quarantine share counts quarantined rows over staged + quarantined rows.
func ReviewGate(staged, quarantined int64, prevTotal int64, hasPrev bool) Verdict {
	return ReviewSheet(staged, 0, quarantined, prevTotal, hasPrev)
}

// ReviewSheet is ReviewGate for a sheet that also holds valid rows of sellers
// out of the directory: they are part of the sheet when its quality is judged,
// and never enough to publish it.
func ReviewSheet(staged, unlisted, quarantined int64, prevTotal int64, hasPrev bool) Verdict {
	return ReviewWeek(WeekFacts{
		Staged: staged, Unlisted: unlisted, Quarantined: map[string]int64{"": quarantined}, BaseRows: prevTotal, HasBase: hasPrev,
	})
}

// ImportKey is the idempotency identity of one import attempt: same source
// bytes plus same parser version must never open a second revision.
type ImportKey struct {
	SourceURL      string
	SourceChecksum string
	ParserVersion  string
}

// PriceRow is one staged station price. Amounts arrive as validated
// milli-BRL from the kernel; the domain keeps the raw source text beside
// the exact value so evidence never depends on recomputation.
type PriceRow struct {
	StationID   string
	Product     string
	Unit        string
	AmountMilli int64
	RawText     string
	CollectedOn time.Time
	SourceRow   int
}

// QuarantineTally accumulates skip counts by reason code plus a bounded
// sample of offending rows for operator review.
type QuarantineTally struct {
	Counts  map[string]int64
	Samples []string
	// Admitted counts rows a documented source rule admitted (B-BR-002a
	// float-noise). They stage normally and never count as quarantined;
	// the run's review evidence records them apart. A row that another sheet
	// of the workbook already has is counted here and stages once.
	Admitted map[string]int64
	// Unlisted counts rows of sellers that are not in the directory
	// (B-BR-HIST-03). Only a history import leaves them out: the week keeps
	// them in its city averages and they never count as quarantined.
	Unlisted map[string]int64
	// NewFuels counts rows by a label that is in no list. The review decides
	// whether they are a new fuel or part of a broken file (B-BR-SOURCE-09).
	NewFuels map[string]int64
	// Found holds what the file itself already showed against it, and
	// UnknownColumns how many of its columns are in no list.
	Found          []Finding
	UnknownColumns int
}

// AddNewFuel records one row with a label that is in no list.
func (q *QuarantineTally) AddNewFuel(label string) {
	if q.NewFuels == nil {
		q.NewFuels = map[string]int64{}
	}
	q.NewFuels[label]++
}

// Leave records one row of a seller that is not in the directory.
func (q *QuarantineTally) Leave(product string) {
	if q.Unlisted == nil {
		q.Unlisted = map[string]int64{}
	}
	q.Unlisted[product]++
}

// Admit records one row a documented source rule admitted.
func (q *QuarantineTally) Admit(ruleCode string) {
	if q.Admitted == nil {
		q.Admitted = map[string]int64{}
	}
	q.Admitted[ruleCode]++
}

// Add records one skipped row; samples stop growing at 20 entries.
func (q *QuarantineTally) Add(reasonCode, sample string) {
	if q.Counts == nil {
		q.Counts = map[string]int64{}
	}
	q.Counts[reasonCode]++
	if len(q.Samples) < 20 {
		q.Samples = append(q.Samples, reasonCode+":"+sample)
	}
}

// Total returns the quarantined row count.
func (q *QuarantineTally) Total() int64 {
	var n int64
	for _, c := range q.Counts {
		n += c
	}
	return n
}
