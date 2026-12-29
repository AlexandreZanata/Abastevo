package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
)

// Caller is the server-resolved contributor: identity plus the attribution
// token that owns sessions. The client never supplies either.
type Caller struct {
	ContributorID string
	Fingerprint   string
	KeyID         string
	Token         string
}

var (
	ErrPhotoCaptureIneligible = errors.New("evidence: photo capture not eligible")
	ErrUnauthorized           = errors.New("evidence: authentication required")
	ErrQuotaDenied            = errors.New("evidence: quota exceeded")
	ErrStorageUnavailable     = errors.New("evidence: storage not configured")
	ErrConflict               = errors.New("evidence: same key, different intent")
	ErrSessionNotFound        = errors.New("evidence: unknown session")
	ErrReservationFailed      = errors.New("evidence: reservation failed")
	ErrEnforcementUnhealthy   = errors.New("evidence: retention enforcement unhealthy")
)

// MaxReservesPerDay bounds photo reservations per contributor per UTC day
// (abuse-signal defaults): issuance quotas cap bandwidth abuse, and the
// worker verifies actual bytes afterward regardless of declared intent.
const MaxReservesPerDay = 10

// MaxReserveBytesPerDay bounds live reserved bytes per contributor per
// UTC day (SEC03-A): ten full-size sessions. Expired and terminal
// sessions release their bytes; created-today rows keep counting
// toward MaxReservesPerDay.
const MaxReserveBytesPerDay = int64(MaxReservesPerDay) * domain.MaxUploadBytes

// UploadLease is how long one transfer attempt owns its session. A later
// attempt may claim it afterwards, so a transfer must have ended by then.
const UploadLease = 30 * time.Second

// QuotaDeniedError carries the retry delay for 429 mapping.
type QuotaDeniedError struct {
	RetryAfter time.Duration
}

func (e *QuotaDeniedError) Error() string { return ErrQuotaDenied.Error() }

// Unwrap matches ErrQuotaDenied so handlers map by errors.Is.
func (e *QuotaDeniedError) Unwrap() error { return ErrQuotaDenied }

// Ports declares every collaborator with stdlib-shaped signatures. The
// store port converges retries on the contributor-scoped natural key and
// conflicts on divergent payloads; the presign port mints the short
// direct-upload authorization (fresh on every call, including replays,
// since URLs expire). Enforcement is the intake circuit breaker
// (B-BR-M04): nil means healthy (preserves existing callers); a set
// port refusing means overdue copies exist and intake stops until the
// sweeper catches up.
type Ports struct {
	Clock                func() time.Time
	NewID                func() (string, error)
	NewKey               func() (string, error)
	CheckQuota           func(ctx context.Context, subject, operation string) (time.Duration, error)
	Presign              func(ctx context.Context, key, mime string, maxBytes int64, deadline time.Time) (url string, headers map[string]string, expires time.Time, err error)
	AuthorizeUpload      func(context.Context, domain.Session) (string, map[string]string, time.Time, error)
	Store                Store
	Enforcement          func(ctx context.Context) error
	ValidatePhotoCapture func(context.Context, Caller, Intent) (time.Time, error)
	BindPhotoCapture     func(context.Context, Caller, Intent, string, time.Time) error
}

// Store is the owned persistence port for reservations: one atomic
// budget-checked insert-or-converge. Identical retries converge on
// the winner without consuming budget (readable even at full quota);
// divergent payloads conflict; fresh rows admit only inside the
// count and live-byte budgets. The SQL implementation holds all of
// it in one transaction; fakes mirror that contract.
type Store interface {
	ReserveSession(ctx context.Context, s domain.Session, budget domain.ReserveBudget) (stored domain.Session, replayed bool, err error)
}

// Intent carries the client-declared upload intent: submission ID, media
// description and hash claim. No contributor identity and no object key.
type Intent struct {
	ClientSessionID              string
	MIME                         string
	DeclaredBytes                int64
	ClaimedSHA256                string
	PhotoCaptureID               string
	StationID                    string
	CapturedAt                   time.Time
	OCREvaluationConsentRevision int64
}

// Result is the safe reservation acknowledgment: identifiers, bounds
// and one fresh short upload authorization. It carries no object key
// beyond what the presigned URL itself binds.
type Result struct {
	SessionID       string
	ExpiresAt       time.Time
	MaxBytes        int64
	URL             string
	URLExpiresAt    time.Time
	RequiredHeaders map[string]string
	Replayed        bool
}

// Reserve checks authentication and quota first — exhausted quota grants
// no reservation — then converges identical retries on the natural key and
// persists one owned session with a server-generated quarantine key.
func Reserve(ctx context.Context, p Ports, caller Caller, in Intent) (Result, error) {
	if caller.ContributorID == "" || caller.Token == "" {
		return Result{}, ErrUnauthorized
	}
	if strings.TrimSpace(in.ClientSessionID) == "" {
		return Result{}, domain.ErrInvalidSession
	}
	photo := in.PhotoCaptureID != "" || in.StationID != "" || !in.CapturedAt.IsZero()
	var captureDeadline time.Time
	if photo {
		if in.PhotoCaptureID == "" || in.StationID == "" || in.CapturedAt.IsZero() || caller.KeyID == "" ||
			p.ValidatePhotoCapture == nil || p.BindPhotoCapture == nil {
			return Result{}, ErrPhotoCaptureIneligible
		}
		var err error
		captureDeadline, err = p.ValidatePhotoCapture(ctx, caller, in)
		if err != nil {
			return Result{}, err
		}
		if !p.Clock().Before(captureDeadline) {
			return Result{}, ErrPhotoCaptureIneligible
		}
	}
	// Intake breaker before quota burn: overdue copies mean the
	// enforcement loop is behind, so no new bytes enter storage.
	if p.Enforcement != nil {
		if err := p.Enforcement(ctx); err != nil {
			return Result{}, err
		}
	}
	if _, err := p.CheckQuota(ctx, caller.ContributorID, "write"); err != nil {
		return Result{}, err
	}
	now := p.Clock()
	id, err := p.NewID()
	if err != nil {
		return Result{}, err
	}
	key, err := p.NewKey()
	if err != nil {
		return Result{}, err
	}
	built, _, err := domain.NewSession(domain.Params{
		ID: id, ContributorRef: caller.Token,
		ClientSessionID: in.ClientSessionID, MIME: in.MIME,
		DeclaredBytes: in.DeclaredBytes, ClaimedSHA256: in.ClaimedSHA256,
		QuarantineKey: key, CreatedAt: now, PolicyVersion: domain.PolicyV1,
		PhotoCaptureID: in.PhotoCaptureID,
	})
	if err != nil {
		return Result{}, err
	}
	if photo {
		if captureDeadline.Before(built.ExpiresAt) {
			built.ExpiresAt = captureDeadline
		}
		if in.OCREvaluationConsentRevision > 0 && in.OCREvaluationConsentRevision <= domain.MaxOCREvaluationConsentRevision {
			built.OCREvaluationConsentRevision = in.OCREvaluationConsentRevision
		}
	}
	// SEC03-A: quota, natural-key admission and byte reservation
	// complete atomically in the store. Identical replays converge
	// on the winner even at full quota; divergent bodies conflict.
	stored, replayed, err := p.Store.ReserveSession(ctx, built, domain.ReserveBudget{
		Now: now, DayStart: dayStart(now),
		MaxCount: MaxReservesPerDay, MaxBytes: MaxReserveBytesPerDay,
	})
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return Result{}, ErrConflict
		}
		if errors.Is(err, domain.ErrQuotaDenied) {
			next := dayStart(now).Add(24 * time.Hour)
			return Result{}, &QuotaDeniedError{RetryAfter: next.Sub(now)}
		}
		return Result{}, err
	}
	if !now.Before(stored.ExpiresAt) || stored.Status != domain.StateIssued {
		return Result{}, domain.ErrBadTransition
	}
	if stored.PhotoCaptureID != in.PhotoCaptureID {
		return Result{}, ErrConflict
	}
	if photo {
		if stored.ExpiresAt.After(captureDeadline) {
			return Result{}, ErrPhotoCaptureIneligible
		}
		if err := p.BindPhotoCapture(ctx, caller, in, stored.ID, now); err != nil {
			return Result{}, err
		}
	}
	var bundleURL string
	var headers map[string]string
	var urlExpires time.Time
	if p.AuthorizeUpload != nil {
		bundleURL, headers, urlExpires, err = p.AuthorizeUpload(ctx, stored)
	} else if p.Presign != nil {
		// Compatibility for internal test compositions; production exclusively
		// supplies the bounded API ingress capability.
		bundleURL, headers, urlExpires, err = p.Presign(ctx, stored.QuarantineKey, stored.MIME, stored.MaxBytes, stored.ExpiresAt)
	} else {
		return Result{}, ErrStorageUnavailable
	}
	if err != nil {
		return Result{}, err
	}
	if !urlExpires.After(now) || urlExpires.After(stored.ExpiresAt) {
		return Result{}, ErrReservationFailed
	}
	return Result{
		SessionID: stored.ID, ExpiresAt: stored.ExpiresAt, MaxBytes: stored.MaxBytes,
		URL: bundleURL, URLExpiresAt: urlExpires,
		RequiredHeaders: headers, Replayed: replayed,
	}, nil
}

// dayStart truncates to the current UTC date for the daily photo budget.
func dayStart(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
