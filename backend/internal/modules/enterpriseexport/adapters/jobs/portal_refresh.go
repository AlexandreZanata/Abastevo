package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
	platformjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

const (
	RefreshKind        = "enterprise-portal-refresh"
	RefreshStateSchema = "enterprise-portal-refresh-state-v1"
	refreshLockFile    = ".portal-refresh.lock"
	refreshStateFile   = "portal-refresh-state.json"
	refreshBusyDelay   = 2 * time.Minute
	refreshLockPoll    = time.Second
	// RefreshLockWait covers the drain window of the old worker with margin.
	RefreshLockWait = 90 * time.Second
)

var ErrRefreshBusy = errors.New("enterprise portal refresh: another refresh holds the lock")

// QuietHours is the daily UTC window [From, To).
type QuietHours struct{ From, To int }

// PortalQuietHours is 23:00-02:00 in Brasilia. The morning imports start later.
var PortalQuietHours = QuietHours{From: 2, To: 5}

func (q QuietHours) open(at time.Time) bool {
	hour := at.UTC().Hour()
	return q == QuietHours{} || (hour >= q.From && hour < q.To)
}

type RefreshPayload struct {
	Version             int    `json:"version"`
	Trigger             string `json:"trigger,omitempty"`
	ObservedAt          string `json:"observed_at,omitempty"`
	ExportContentSHA256 string `json:"export_content_sha256,omitempty"`
}

type SourceStatus struct {
	RevisionID       string
	LeaseID          string
	Edition          string
	SourcePeriod     string
	SourceChecksum   string
	SourceClockValue string
	PublishedAt      string
	Status           string
	HasPublished     bool
}

type RefreshState struct {
	SchemaVersion            string `json:"schema_version"`
	LastAttemptAt            string `json:"last_attempt_at"`
	LastOutcome              string `json:"last_outcome"`
	LastError                string `json:"last_error,omitempty"`
	Trigger                  string `json:"trigger,omitempty"`
	ObservedAt               string `json:"observed_at,omitempty"`
	ExportBuiltAt            string `json:"export_built_at,omitempty"`
	PortalBuiltAt            string `json:"portal_built_at,omitempty"`
	ReleasedAt               string `json:"released_at,omitempty"`
	WithdrawnAt              string `json:"withdrawn_at,omitempty"`
	WithdrawnRevisionID      string `json:"withdrawn_revision_id,omitempty"`
	WithdrawnReason          string `json:"withdrawn_reason,omitempty"`
	ExportContentSHA256      string `json:"export_content_sha256,omitempty"`
	PortalContentSHA256      string `json:"portal_content_sha256,omitempty"`
	SourceRevisionID         string `json:"source_revision_id,omitempty"`
	SourceLeaseID            string `json:"source_lease_id,omitempty"`
	SourceEdition            string `json:"source_edition,omitempty"`
	SourceChecksum           string `json:"source_checksum,omitempty"`
	SourceClockValue         string `json:"source_clock_value,omitempty"`
	GenerationSeconds        int64  `json:"generation_seconds,omitempty"`
	ExportToReleaseSeconds   int64  `json:"export_to_release_seconds,omitempty"`
	ObservedToReleaseSeconds int64  `json:"observed_to_release_seconds,omitempty"`
	// FailedBudget is the budget key of a deterministic budget failure for
	// ExportContentSHA256; identical inputs are not regenerated.
	FailedBudget string `json:"failed_budget,omitempty"`
	// GenerationKey is portalgen.GenerationKey of the released/noop build;
	// a different key (new generator, assets, search script or options)
	// regenerates even when export and source pins are unchanged.
	GenerationKey   string `json:"generation_key,omitempty"`
	PageIndexSHA256 string `json:"page_index_sha256,omitempty"`
}

// Refresh turns the latest durable export candidate into a verified portal
// release. It coalesces unchanged export/source pins, preserves the previous
// release on any failure, and withdraws a release whose official revision is no
// longer published.
type Refresh struct {
	ExportRoot       string
	PortalRoot       string
	SiteURL          string
	SearchScriptPath string
	// LandingURL is the optional landing origin for the shared portal
	// header/footer; empty keeps the portal-only chrome.
	LandingURL string
	Indexable  bool
	// OfficialOnly restricts the pipeline to the admitted official-records
	// slice: generation, verification, promotion, rollback and withdrawal
	// all run in official-only mode, and withdrawal never falls back to a
	// full release. An official-only refresh can never emit the full portal
	// or widen the source scope.
	OfficialOnly bool
	MaxPages     int
	MaxBytes     int64
	// LockWait is how long a run waits for another process to finish, like
	// the old worker of a rollout. Then the job goes back to the queue.
	LockWait time.Duration
	// QuietHours are the hours for a refresh that brings no new data. The zero
	// value never makes one wait.
	QuietHours QuietHours
	// Log receives the cause and the phases of a run; nil keeps it silent.
	Log      platformjobs.Logger
	Pressure func() bool

	Now      func() time.Time
	Status   func(context.Context) (SourceStatus, error)
	Generate func(portalgen.Options) (portalgen.Result, error)
	Promote  func(portalgen.PromoteOptions) (portalgen.ReleaseState, error)
	Current  func(root, siteURL string, officialOnly bool) (portalgen.Release, portalgen.ReleaseState, error)
	Withdraw func(portalgen.WithdrawOptions) (portalgen.ReleaseState, error)
}

func (Refresh) Kind() string { return RefreshKind }
func (Refresh) Version() int { return 1 }

func (r Refresh) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r Refresh) Handle(ctx context.Context, job platformjobs.Job) error {
	if r.ExportRoot == "" || r.PortalRoot == "" || r.SiteURL == "" {
		return fmt.Errorf("enterprise portal refresh: export root, portal root and site URL are required")
	}
	if r.ExportRoot == r.PortalRoot {
		return fmt.Errorf("enterprise portal refresh: export and portal roots must differ")
	}
	var payload RefreshPayload
	if len(job.Payload) > 0 {
		if err := json.Unmarshal(job.Payload, &payload); err != nil || payload.Version != 1 {
			return fmt.Errorf("enterprise portal refresh: bad payload")
		}
		if payload.ObservedAt != "" {
			if _, err := time.Parse(time.RFC3339, payload.ObservedAt); err != nil {
				return fmt.Errorf("enterprise portal refresh: bad observed_at")
			}
		}
	}
	if err := ensureRefreshRoot(r.PortalRoot); err != nil {
		return err
	}
	unlock, err := waitRefreshLock(ctx, r.PortalRoot, r.LockWait)
	if errors.Is(err, ErrRefreshBusy) {
		return platformjobs.Postpone(err, refreshBusyDelay)
	}
	if err != nil {
		return err
	}
	defer unlock()
	now := r.now()
	refresh, _ := loadRefreshState(r.PortalRoot)
	state, ok := LoadState(r.ExportRoot)
	if !ok || !state.Valid() {
		return r.recordNoop(refresh, now, payload, State{}, portalgen.Release{}, "awaiting-export")
	}
	repaired, err := portalgen.Recover(portalgen.RecoverOptions{RootDir: r.PortalRoot, SiteURL: r.SiteURL, OfficialOnly: r.OfficialOnly, Now: r.Now})
	if errors.Is(err, portalgen.ErrReleaseBusy) {
		return platformjobs.Postpone(err, refreshBusyDelay)
	}
	if err != nil {
		return r.fail(ctx, refresh, now, payload, state, err)
	}
	if repaired && r.Log != nil {
		r.Log.Warn(ctx, "portal.refresh.state-repaired", "the last change of the live release was interrupted; its state is repaired")
	}
	current, releases, err := r.current()
	if errors.Is(err, portalgen.ErrNoCurrentRelease) {
		current = portalgen.Release{}
		if loaded, ok := portalgen.LoadReleaseState(r.PortalRoot); ok {
			releases = loaded
		}
	} else if err != nil {
		return r.fail(ctx, refresh, now, payload, state, err)
	}
	status := SourceStatus{HasPublished: true}
	if r.Status != nil {
		status, err = r.Status(ctx)
		if err != nil {
			return r.fail(ctx, refresh, now, payload, state, err)
		}
	}
	if !status.HasPublished {
		if current.ContentSHA256 != "" && current.OfficialRevisionID != "" {
			return r.withdraw(ctx, refresh, now, payload, state, current, releases, status)
		}
		if state.Official != nil {
			return r.recordNoop(refresh, now, payload, state, current, "source-unavailable")
		}
		// A price-only export remains publishable while the official source is
		// absent; no official claim is added.
	} else if r.Status != nil {
		if state.Official == nil || state.Official.RevisionID != status.RevisionID {
			return r.recordNoop(refresh, now, payload, state, current, "awaiting-export")
		}
	}
	if r.OfficialOnly && state.Official == nil {
		return r.fail(ctx, refresh, now, payload, state, fmt.Errorf("enterprise portal refresh: official-only refresh requires a published official revision"))
	}
	genOpts := portalgen.Options{
		Indexable: r.Indexable, SiteURL: r.SiteURL, SearchScriptPath: r.SearchScriptPath,
		LandingURL: r.LandingURL, MaxPages: r.MaxPages, MaxBytes: r.MaxBytes, OfficialOnly: r.OfficialOnly,
		Context: ctx,
	}
	if err := r.pinLanding(&genOpts); err != nil {
		return r.fail(ctx, refresh, now, payload, state, err)
	}
	generationKey, err := portalgen.GenerationKey(genOpts)
	if err != nil {
		return r.fail(ctx, refresh, now, payload, state, err)
	}
	inputs := newCandidateRecord(generationKey, state)
	servingKey := portalgen.ServingKey(genOpts)
	live := current.ContentSHA256 != "" && releaseInputs(current).sameInputs(inputs)
	if !live && refresh.provesInputs(inputs, state, current) {
		live = true
		r.recordInputs(ctx, current.ContentSHA256, inputs.release(servingKey))
	}
	if live {
		refresh.GenerationKey = generationKey
		if err := r.recordNoop(refresh, now, payload, state, current, "noop"); err != nil {
			return err
		}
		clearRefreshRequest(r.PortalRoot)
		r.cleanCandidates(ctx, "")
		return nil
	}
	if refresh.LastOutcome == "failed" && refresh.FailedBudget != "" &&
		refresh.FailedBudget == r.budgetKey() &&
		state.ContentSHA256 == refresh.ExportContentSHA256 && sameRefreshPin(refresh, state.Official) {
		// Same snapshot, same budgets: regenerating would fail identically.
		return r.fail(ctx, refresh, now, payload, state, &portalgen.BudgetError{Msg: refresh.LastError})
	}
	_, _, finished := reusableCandidate(r.PortalRoot, inputs)
	if !finished && !r.QuietHours.open(now) && sameDataAndServing(current, inputs, servingKey) && !refreshRequested(r.PortalRoot) {
		return r.recordNoop(refresh, now, payload, state, current, "deferred")
	}
	r.logStart(ctx, current, inputs, servingKey, finished)
	genOpts.Reuse = r.reuse(refresh, current)
	genOpts.Pressure = r.Pressure
	keep, err := r.publish(ctx, refreshRun{
		refresh: refresh, now: now, payload: payload, state: state, status: status,
		options: genOpts, inputs: inputs, servingKey: servingKey,
	})
	if err == nil {
		clearRefreshRequest(r.PortalRoot)
	}
	// Leftovers go after the receipt: removing them takes minutes, and the
	// release must not wait for that. A shutdown leaves them to the next run.
	started := r.now()
	r.cleanCandidates(ctx, keep)
	if ctx.Err() == nil {
		r.logPhase(ctx, "cleanup", r.now().Sub(started))
	}
	return err
}

func (r Refresh) cleanCandidates(ctx context.Context, keep string) {
	r.logIgnored(ctx, "portal.refresh.cleanup-failed", "old portal builds stay on disk; the next run tries again",
		cleanRefreshCandidates(ctx, r.PortalRoot, keep))
}

func (r Refresh) recordInputs(ctx context.Context, content string, inputs portalgen.ReleaseInputs) {
	r.logIgnored(ctx, "portal.refresh.inputs-unrecorded", "the inputs of the live release are not stored; the next run tries again",
		portalgen.RecordInputs(r.PortalRoot, content, inputs))
}

// refreshRun is one run that has to change the live release.
type refreshRun struct {
	refresh RefreshState
	now     time.Time
	payload RefreshPayload
	state   State
	status  SourceStatus
	options portalgen.Options
	inputs  candidateRecord

	servingKey string
}

// publish promotes a finished candidate of an earlier run, or generates one.
// It returns the candidate that the next run can still use, if any.
func (r Refresh) publish(ctx context.Context, run refreshRun) (string, error) {
	if candidate, record, ok := reusableCandidate(r.PortalRoot, run.inputs); ok {
		err := r.promoteCandidate(ctx, run, candidate, record)
		if !errors.Is(err, portalgen.ErrReleaseCandidate) || ctx.Err() != nil {
			return r.settleCandidate(ctx, run, candidate, err)
		}
		r.logIgnored(ctx, "portal.refresh.build-damaged", "the finished build is not usable; it is built again", err)
		_ = dropCandidate(ctx, candidate)
	}
	candidate, err := refreshCandidateDir(r.PortalRoot, run.now)
	if err != nil {
		return "", r.fail(ctx, run.refresh, run.now, run.payload, run.state, err)
	}
	started := r.now()
	run.options.SnapshotDir, run.options.OutputDir = run.state.CandidateDir, candidate
	generated, err := r.generate(run.options)
	if err != nil {
		return r.settleCandidate(ctx, run, candidate, err)
	}
	built := r.now()
	r.logPhase(ctx, "generate", built.Sub(started))
	record := run.inputs
	record.ContentSHA256 = generated.ContentSHA256
	record.PageIndexSHA256 = r.storeIndex(ctx, run.options.Reuse, generated.Pages)
	run.options.Reuse = nil
	record.BuiltAt = built.UTC().Format(time.RFC3339)
	record.GenerationSeconds = secondsBetweenTimes(started, built)
	if err := writeCandidateRecord(candidate, record); err != nil {
		return r.settleCandidate(ctx, run, candidate, err)
	}
	return r.settleCandidate(ctx, run, candidate, r.promoteCandidate(ctx, run, candidate, record))
}

// settleCandidate decides what a run leaves: a finished candidate survives a
// shutdown and a busy release lock, and nothing else.
func (r Refresh) settleCandidate(ctx context.Context, run refreshRun, candidate string, err error) (string, error) {
	switch {
	case err == nil:
		return "", nil
	case ctx.Err() != nil:
		return candidate, ctx.Err()
	case errors.Is(err, portalgen.ErrReleaseBusy):
		return candidate, platformjobs.Postpone(err, refreshBusyDelay)
	}
	return "", r.fail(ctx, run.refresh, run.now, run.payload, run.state, err)
}

// Resolve the signed landing once. The script and the optional index
// must come from the same release, even if current changes mid-build.
func (r Refresh) pinLanding(opts *portalgen.Options) error {
	if r.OfficialOnly || r.SearchScriptPath == "" || r.LandingURL == "" || strings.TrimRight(r.LandingURL, "/") != strings.TrimRight(r.SiteURL, "/") {
		return nil
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(r.SearchScriptPath))
	if err != nil {
		return fmt.Errorf("enterprise portal refresh: resolve landing: %w", err)
	}
	opts.SearchScriptPath = filepath.Join(root, filepath.Base(r.SearchScriptPath))
	path := filepath.Join(root, "mercado", "routes.json")
	if info, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil // Older landing without market pages.
	} else if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("enterprise portal refresh: invalid landing market index")
	}
	opts.MarketRoutes, err = portalgen.ReadMarketRoutes(path)
	return err
}

// promoteCandidate makes the candidate live and writes the receipt.
func (r Refresh) promoteCandidate(ctx context.Context, run refreshRun, candidate string, record candidateRecord) error {
	landing := portalgen.Options{SearchScriptPath: r.SearchScriptPath}
	if err := r.pinLanding(&landing); err != nil {
		return err
	}
	if run.options.SearchScriptPath != landing.SearchScriptPath || !maps.Equal(run.options.MarketRoutes, landing.MarketRoutes) {
		return fmt.Errorf("enterprise portal refresh: landing changed during preparation")
	}
	current, _, err := r.current()
	if errors.Is(err, portalgen.ErrNoCurrentRelease) {
		current = portalgen.Release{}
	} else if err != nil {
		return err
	}
	trigger, observed := refreshObservation(run.payload, run.state, run.now)
	refresh := run.refresh
	refresh.SchemaVersion = RefreshStateSchema
	refresh.LastAttemptAt = run.now.UTC().Format(time.RFC3339)
	refresh.LastError = ""
	refresh.Trigger = trigger
	refresh.ObservedAt = observed
	refresh.ExportBuiltAt = run.state.BuiltAt
	refresh.PortalBuiltAt = record.BuiltAt
	refresh.ExportContentSHA256 = run.state.ContentSHA256
	refresh.PortalContentSHA256 = record.ContentSHA256
	refresh.GenerationSeconds = record.GenerationSeconds
	refresh.GenerationKey = record.GenerationKey
	refresh.PageIndexSHA256 = record.PageIndexSHA256
	fillRefreshSource(&refresh, run.state.Official, run.status)
	if current.ContentSHA256 == record.ContentSHA256 {
		r.recordInputs(ctx, current.ContentSHA256, record.release(run.servingKey))
		refresh.LastOutcome = "noop"
		refresh.ReleasedAt = current.PromotedAt
		return writeRefreshState(r.PortalRoot, refresh)
	}
	promoted, err := r.promote(portalgen.PromoteOptions{
		ArtifactDir: candidate, RootDir: r.PortalRoot, SiteURL: r.SiteURL,
		Fence: true, ExpectedCurrent: current.ContentSHA256, OfficialOnly: r.OfficialOnly,
		Inputs: record.release(run.servingKey), Context: ctx,
		Phase: func(name string, took time.Duration) { r.logPhase(ctx, name, took) },
	})
	// A failed cleanup of older releases leaves the new release live; it is
	// recorded on the receipt and retried by the next promotion.
	if errors.Is(err, portalgen.ErrReleasePrune) && promoted.Current == record.ContentSHA256 {
		r.logIgnored(ctx, "portal.refresh.prune-failed", "older releases stay on disk; the next promotion tries again", err)
		refresh.LastError = truncateRefreshError(err.Error())
		err = nil
	}
	if err != nil {
		return err
	}
	if promoted.Current != record.ContentSHA256 {
		return fmt.Errorf("enterprise portal refresh: promoted release mismatch")
	}
	released := r.now()
	refresh.LastOutcome = "released"
	refresh.ReleasedAt = released.UTC().Format(time.RFC3339)
	refresh.WithdrawnAt = ""
	refresh.WithdrawnRevisionID = ""
	refresh.WithdrawnReason = ""
	// Only the first release of an export says how long its data took.
	refresh.ExportToReleaseSeconds, refresh.ObservedToReleaseSeconds = 0, 0
	if current.ExportContentSHA256 != record.ExportContentSHA256 {
		refresh.ExportToReleaseSeconds = secondsBetween(run.state.BuiltAt, released)
		refresh.ObservedToReleaseSeconds = secondsBetween(observed, released)
	}
	return writeRefreshState(r.PortalRoot, refresh)
}

// releaseInputs reads the build inputs from the live release entry.
func releaseInputs(release portalgen.Release) candidateRecord {
	return candidateRecord{
		SchemaVersion: candidateRecordSchema, GenerationKey: release.GenerationKey,
		ExportContentSHA256: release.ExportContentSHA256,
		SourceRevisionID:    release.OfficialRevisionID, SourceLeaseID: release.OfficialLeaseID,
		SourceEdition: release.OfficialEdition, SourceChecksum: release.OfficialSourceChecksum,
	}
}

// sameDataAndServing reports whether a refresh would change nothing but the
// design of the live pages.
func sameDataAndServing(current portalgen.Release, inputs candidateRecord, servingKey string) bool {
	live := releaseInputs(current)
	live.GenerationKey = inputs.GenerationKey
	return current.ContentSHA256 != "" && current.ServingKey == servingKey && live.sameInputs(inputs)
}

func refreshRequested(root string) bool {
	_, err := os.Lstat(filepath.Join(root, portalgen.RefreshRequestFile))
	return err == nil
}

// clearRefreshRequest ends a request. A failure only repeats a cheap check.
func clearRefreshRequest(root string) {
	_ = os.Remove(filepath.Join(root, portalgen.RefreshRequestFile))
}

// provesInputs reads them from the receipt, for a release promoted before
// release entries carried their inputs.
func (refresh RefreshState) provesInputs(inputs candidateRecord, state State, current portalgen.Release) bool {
	return (refresh.LastOutcome == "released" || refresh.LastOutcome == "noop") &&
		refresh.GenerationKey == inputs.GenerationKey &&
		refresh.ExportContentSHA256 == inputs.ExportContentSHA256 &&
		sameRefreshPin(refresh, state.Official) &&
		current.ContentSHA256 != "" && current.ContentSHA256 == refresh.PortalContentSHA256
}

func (r Refresh) current() (portalgen.Release, portalgen.ReleaseState, error) {
	var current portalgen.Release
	var releases portalgen.ReleaseState
	var err error
	if r.Current != nil {
		current, releases, err = r.Current(r.PortalRoot, r.SiteURL, r.OfficialOnly)
	} else if r.OfficialOnly {
		current, releases, err = portalgen.CurrentRelease(r.PortalRoot, r.SiteURL, true)
	} else {
		current, releases, err = portalgen.CurrentReleaseHeader(r.PortalRoot)
	}
	if errors.Is(err, portalgen.ErrReleaseState) {
		if _, ok := portalgen.LoadReleaseState(r.PortalRoot); !ok {
			return portalgen.Release{}, portalgen.ReleaseState{}, nil
		}
	}
	return current, releases, err
}

func (r Refresh) generate(opts portalgen.Options) (portalgen.Result, error) {
	if r.Generate != nil {
		return r.Generate(opts)
	}
	return portalgen.Generate(opts)
}

func (r Refresh) promote(opts portalgen.PromoteOptions) (portalgen.ReleaseState, error) {
	if r.Promote != nil {
		return r.Promote(opts)
	}
	return portalgen.Promote(opts)
}

func (r Refresh) withdrawRelease(opts portalgen.WithdrawOptions) (portalgen.ReleaseState, error) {
	if r.Withdraw != nil {
		return r.Withdraw(opts)
	}
	return portalgen.Withdraw(opts)
}

func (r Refresh) withdraw(ctx context.Context, refresh RefreshState, now time.Time, payload RefreshPayload, state State, current portalgen.Release, releases portalgen.ReleaseState, status SourceStatus) error {
	// The withdrawal reason is classified from the authoritative source
	// state, never inferred from the outage itself: only an explicit
	// source-side "withdrawn" marker revokes the official identity. A
	// temporary outage or operational pause records no revocation, so the
	// same content stays eligible for a future release.
	reason := ""
	if status.Status == "withdrawn" {
		reason = "revoked-source"
	}
	// An official-only pipeline must never fall back to a full release:
	// withdrawal removes the pointer (404) instead of serving wider scope.
	fallback := ""
	if !r.OfficialOnly {
		fallback = portalgen.WithdrawalFallback(releases, current.ContentSHA256)
	}
	if _, err := r.withdrawRelease(portalgen.WithdrawOptions{
		RootDir: r.PortalRoot, Fallback: fallback, SiteURL: r.SiteURL,
		OfficialOnly: r.OfficialOnly, Reason: reason,
	}); err != nil {
		return r.fail(ctx, refresh, now, payload, state, err)
	}
	trigger, observed := refreshObservation(payload, state, now)
	refresh.SchemaVersion = RefreshStateSchema
	refresh.LastAttemptAt = now.UTC().Format(time.RFC3339)
	refresh.LastOutcome = "withdrawn"
	refresh.LastError = ""
	refresh.Trigger = trigger
	refresh.ObservedAt = observed
	refresh.ExportBuiltAt = state.BuiltAt
	refresh.WithdrawnAt = now.UTC().Format(time.RFC3339)
	refresh.WithdrawnRevisionID = current.OfficialRevisionID
	if reason != "" {
		refresh.WithdrawnReason = reason
	}
	refresh.PortalContentSHA256 = current.ContentSHA256
	refresh.ReleasedAt = current.PromotedAt
	refresh.ExportContentSHA256 = state.ContentSHA256
	fillRefreshSource(&refresh, state.Official, SourceStatus{RevisionID: current.OfficialRevisionID, LeaseID: current.OfficialLeaseID, Edition: current.OfficialEdition, SourceChecksum: current.OfficialSourceChecksum})
	return writeRefreshState(r.PortalRoot, refresh)
}

func (r Refresh) budgetKey() string {
	return portalgen.BudgetKey(r.MaxPages, r.MaxBytes)
}

// fail records the failure on the receipt. A shutdown is not an outcome: it
// leaves the receipt alone, and the next run starts from what is on disk.
func (r Refresh) fail(ctx context.Context, refresh RefreshState, now time.Time, payload RefreshPayload, state State, cause error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	trigger, observed := refreshObservation(payload, state, now)
	refresh.SchemaVersion = RefreshStateSchema
	refresh.LastAttemptAt = now.UTC().Format(time.RFC3339)
	refresh.LastOutcome = "failed"
	refresh.LastError = truncateRefreshError(cause.Error())
	refresh.FailedBudget = ""
	var budget *portalgen.BudgetError
	if errors.As(cause, &budget) {
		refresh.FailedBudget = r.budgetKey()
	}
	refresh.Trigger = trigger
	refresh.ObservedAt = observed
	if state.SchemaVersion != "" {
		refresh.ExportBuiltAt = state.BuiltAt
		refresh.ExportContentSHA256 = state.ContentSHA256
		fillRefreshSource(&refresh, state.Official, SourceStatus{})
	}
	if err := writeRefreshState(r.PortalRoot, refresh); err != nil {
		return fmt.Errorf("%w (receipt: %v)", cause, err)
	}
	return cause
}

func (r Refresh) recordNoop(refresh RefreshState, now time.Time, payload RefreshPayload, state State, current portalgen.Release, outcome string) error {
	trigger, observed := refreshObservation(payload, state, now)
	refresh.SchemaVersion = RefreshStateSchema
	refresh.LastAttemptAt = now.UTC().Format(time.RFC3339)
	refresh.LastOutcome = outcome
	refresh.LastError = ""
	refresh.Trigger = trigger
	refresh.ObservedAt = observed
	if state.SchemaVersion != "" {
		refresh.ExportBuiltAt = state.BuiltAt
		refresh.ExportContentSHA256 = state.ContentSHA256
		fillRefreshSource(&refresh, state.Official, SourceStatus{})
	}
	if current.ContentSHA256 != "" {
		refresh.PortalContentSHA256 = current.ContentSHA256
		refresh.ReleasedAt = current.PromotedAt
	}
	return writeRefreshState(r.PortalRoot, refresh)
}

func refreshObservation(payload RefreshPayload, state State, now time.Time) (string, string) {
	trigger := payload.Trigger
	if trigger == "" {
		trigger = "reconcile"
	}
	observed := payload.ObservedAt
	if observed == "" {
		observed = state.ObservedAt
	}
	if observed == "" {
		observed = state.BuiltAt
	}
	if _, err := time.Parse(time.RFC3339, observed); err != nil {
		observed = now.UTC().Format(time.RFC3339)
	}
	return trigger, observed
}

func fillRefreshSource(refresh *RefreshState, official *OfficialPin, status SourceStatus) {
	if official != nil {
		refresh.SourceRevisionID = official.RevisionID
		refresh.SourceLeaseID = official.LeaseID
		refresh.SourceEdition = official.Edition
		refresh.SourceChecksum = official.SourceChecksum
		refresh.SourceClockValue = official.SourceClockValue
		return
	}
	refresh.SourceRevisionID = status.RevisionID
	refresh.SourceLeaseID = status.LeaseID
	refresh.SourceEdition = status.Edition
	refresh.SourceChecksum = status.SourceChecksum
	refresh.SourceClockValue = status.SourceClockValue
}

func sameRefreshPin(refresh RefreshState, official *OfficialPin) bool {
	if official == nil {
		return refresh.SourceRevisionID == "" && refresh.SourceLeaseID == "" && refresh.SourceChecksum == ""
	}
	return refresh.SourceRevisionID == official.RevisionID &&
		refresh.SourceLeaseID == official.LeaseID &&
		refresh.SourceEdition == official.Edition &&
		refresh.SourceChecksum == official.SourceChecksum
}

func loadRefreshState(root string) (RefreshState, bool) {
	raw, err := os.ReadFile(filepath.Join(root, refreshStateFile))
	if err != nil {
		return RefreshState{}, false
	}
	var state RefreshState
	if err := json.Unmarshal(raw, &state); err != nil || state.SchemaVersion != RefreshStateSchema {
		return RefreshState{}, false
	}
	return state, true
}

func writeRefreshState(root string, state RefreshState) error {
	if state.SchemaVersion != RefreshStateSchema {
		return fmt.Errorf("enterprise portal refresh: bad state schema")
	}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return writePrivateFile(root, ".refresh-state-*.tmp", refreshStateFile, raw)
}

// writePrivateFile replaces dir/name atomically and durably.
func writePrivateFile(dir, pattern, target string, raw []byte) error {
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		_ = tmp.Close()
		if !ok {
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o600); err != nil {
		return err
	}
	if err := os.Rename(name, filepath.Join(dir, target)); err != nil {
		return err
	}
	ok = true
	return syncRefreshDir(dir)
}

func ensureRefreshRoot(root string) error {
	if info, err := os.Lstat(root); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("enterprise portal refresh: root must not be a symlink")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Join(root, refreshCandidates), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return err
	}
	return os.Chmod(filepath.Join(root, refreshCandidates), 0o700)
}

func waitRefreshLock(ctx context.Context, root string, wait time.Duration) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		unlock, err := lockRefresh(root)
		if !errors.Is(err, ErrRefreshBusy) || !time.Now().Before(deadline) {
			return unlock, err
		}
		select {
		case <-ctx.Done():
		case <-time.After(refreshLockPoll):
		}
	}
}

func lockRefresh(root string) (func(), error) {
	file, err := os.OpenFile(filepath.Join(root, refreshLockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrRefreshBusy
		}
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
	}, nil
}

func secondsBetween(start string, end time.Time) int64 {
	at, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return 0
	}
	return secondsBetweenTimes(at, end)
}

func secondsBetweenTimes(start, end time.Time) int64 {
	if end.Before(start) {
		return 0
	}
	return int64(end.Sub(start).Round(time.Second) / time.Second)
}

func truncateRefreshError(value string) string {
	if len(value) > 512 {
		return value[:512]
	}
	return value
}

func syncRefreshDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
