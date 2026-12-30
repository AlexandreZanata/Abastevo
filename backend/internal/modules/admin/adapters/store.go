// Package adapters persists administrative sessions, login counters,
// idempotency and audit rows. SQL only runs through generated, parameterized
// queries; raw credentials never reach storage.
package adapters

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	qadmin "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/admin"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	entdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/entitlement/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	ipWindow            = 15 * time.Minute
	globalWindow        = time.Hour
	ipFailureLimit      = 5
	globalFailureLimit  = 50
	globalBlockDuration = 15 * time.Minute
	// knownAddressWindow is how long a successful login keeps its address
	// outside the global block.
	knownAddressWindow = 30 * 24 * time.Hour
)

// globalBlockRow is the sentinel window that stores the global block.
var globalBlockRow = time.Unix(0, 0).UTC()

type Store struct {
	Pool   *pgxpool.Pool
	NewID  func() (string, error)
	Random io.Reader
	// Sealer holds the server key of the second factor. Nil means that the
	// feature does not exist (B-BR-BO-60).
	Sealer *domain.SecretSealer
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{Pool: pool, NewID: newUUID, Random: rand.Reader}
}

func uid(raw string) pgtype.UUID {
	var id pgtype.UUID
	_ = id.Scan(raw)
	return id
}

func idstr(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	raw := hex.EncodeToString(id.Bytes[:])
	return raw[0:8] + "-" + raw[8:12] + "-" + raw[12:16] + "-" + raw[16:20] + "-" + raw[20:32]
}

// RecordOperatorAudit writes, in the caller's transaction, what an ops command
// changed in another module (ADM-10). It has no session, so the reason names the
// operator.
func RecordOperatorAudit(ctx context.Context, tx pgx.Tx, event app.AuditEvent) error {
	if event.Action == "" || event.TargetType == "" || event.TargetID == "" || !domain.ValidReason(event.Reason) {
		return domain.ErrInvalid
	}
	return qadmin.New(tx).InsertAudit(ctx, qadmin.InsertAuditParams{
		Action: event.Action, TargetType: event.TargetType, TargetID: event.TargetID,
		Reason: event.Reason, Before: event.Before, After: event.After,
	})
}

// unavailable keeps the cause behind ErrUnavailable, so the log can name its
// class (httpapi.NoteFailure). The text of the cause may hold a value: never
// write it to an answer or a log.
func unavailable(cause error) error { return fmt.Errorf("%w: %w", domain.ErrUnavailable, cause) }

func stamp(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC(), Valid: !t.IsZero()}
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	raw := hex.EncodeToString(b[:])
	return raw[0:8] + "-" + raw[8:12] + "-" + raw[12:16] + "-" + raw[16:20] + "-" + raw[20:32], nil
}

func token(random io.Reader, size int) (string, error) {
	raw := make([]byte, size)
	if _, err := io.ReadFull(random, raw); err != nil {
		return "", err
	}
	return domain.NewToken(raw), nil
}

// Login accepts the owner key or the personal key of a person who may work.
// Both follow the same limits, session and refusal (B-BR-BO-07).
func (s *Store) Login(ctx context.Context, in app.LoginInput) (app.LoginResult, error) {
	if s == nil || s.Pool == nil || s.NewID == nil || s.Random == nil {
		return app.LoginResult{}, domain.ErrUnavailable
	}
	if !domain.ValidHash(in.PresentedHash) || in.Verify == nil {
		return app.LoginResult{}, domain.ErrInvalid
	}
	var out app.LoginResult
	var refused error
	err := s.attempt(ctx, in.IPHash, in.RequestID, in.Now, func(q *qadmin.Queries) (bool, error) {
		fingerprint, ok := in.Verify()
		var member pgtype.UUID
		if !ok && in.MemberKey {
			row, err := q.MemberByKey(ctx, qadmin.MemberByKeyParams{KeyHash: text(in.PresentedHash), Now: stamp(in.Now)})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return false, unavailable(err)
			}
			if err == nil {
				fingerprint, member, ok = domain.Fingerprint(in.PresentedHash), row.ID, true
			}
		}
		if !ok {
			return false, nil
		}
		// The key is right. A refused code has its own limit per person and
		// must commit its count, so it is not a failure of the address.
		proof := app.SecondFactorProof{MemberID: idstr(member), Code: in.Code, RequestID: in.RequestID, IPHash: in.IPHash}
		asked, passed, err := s.checkSecondFactor(ctx, q, proof, in.Now)
		// A right key with no code proves that the key works, so it is
		// recorded, and committed like a refused code.
		if errors.Is(err, domain.ErrCodeRequired) {
			refused = err
			return true, auditOnce(ctx, q, auditFactorRequired, proof)
		}
		if err != nil {
			return false, err
		}
		if asked && !passed {
			refused = domain.ErrCodeRefused
			return true, nil
		}
		if member.Valid {
			if err := q.RecordMemberLogin(ctx, qadmin.RecordMemberLoginParams{Now: stamp(in.Now), ID: member}); err != nil {
				return false, unavailable(err)
			}
		}
		out, err = s.openSession(ctx, q, in, fingerprint, member)
		return err == nil, err
	})
	if err == nil {
		err = refused
	}
	if err != nil {
		return app.LoginResult{}, err
	}
	return out, nil
}

// attempt serializes every use of a long-lived credential on the singleton
// global window row and checks both limits before try. Only a real mismatch
// (false without an error) increments the failure counters.
func (s *Store) attempt(ctx context.Context, ipHash, requestID string, now time.Time, try func(*qadmin.Queries) (bool, error)) error {
	if !domain.ValidHash(ipHash) || now.IsZero() {
		return domain.ErrInvalid
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return unavailable(err)
	}
	defer rollback(tx)
	q := qadmin.New(tx)
	// The sentinel row holds the global block and, being locked first,
	// serializes every login so the trailing sums below are exact. Failures
	// are stored per instant, so limits are trailing windows, not clock ones.
	sentinel, err := q.LockLoginWindow(ctx, qadmin.LockLoginWindowParams{
		Scope: "global", Subject: "global", WindowStart: stamp(globalBlockRow),
	})
	if err != nil {
		return unavailable(err)
	}
	global, err := q.SumLoginFailures(ctx, qadmin.SumLoginFailuresParams{
		Scope: "global", Subject: "global", Since: stamp(now.Add(-globalWindow)),
	})
	if err != nil {
		return unavailable(err)
	}
	ip, err := q.SumLoginFailures(ctx, qadmin.SumLoginFailuresParams{
		Scope: "ip", Subject: ipHash, Since: stamp(now.Add(-ipWindow)),
	})
	if err != nil {
		return unavailable(err)
	}
	if retry, blocked, err := loginLimit(ctx, q, sentinel, ip, ipHash, now); err != nil {
		return err
	} else if blocked {
		return &domain.RateLimitedError{RetryAfter: retry}
	}
	ok, err := try(q)
	if err != nil {
		return err
	}
	if !ok {
		// Only a known address can fail inside a running block. The failure
		// counts, and the end that the others were told stays.
		startBlock := global.Failures+1 >= globalFailureLimit && !globallyBlocked(sentinel, now)
		if err := recordFailure(ctx, q, startBlock, ipHash, requestID, now); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return unavailable(err)
	}
	if !ok {
		return domain.ErrDenied
	}
	return nil
}

func recordFailure(ctx context.Context, q *qadmin.Queries, startBlock bool, ipHash, requestID string, now time.Time) error {
	failedAt := stamp(now.UTC().Truncate(time.Microsecond))
	for _, row := range []qadmin.LockLoginWindowParams{
		{Scope: "global", Subject: "global", WindowStart: failedAt},
		{Scope: "ip", Subject: ipHash, WindowStart: failedAt},
	} {
		if _, err := q.LockLoginWindow(ctx, row); err != nil {
			return unavailable(err)
		}
		if err := q.AddLoginFailure(ctx, qadmin.AddLoginFailureParams(row)); err != nil {
			return unavailable(err)
		}
	}
	if startBlock {
		if err := q.BlockLoginWindow(ctx, qadmin.BlockLoginWindowParams{
			BlockedUntil: stamp(now.Add(globalBlockDuration)),
			Scope:        "global", Subject: "global", WindowStart: stamp(globalBlockRow),
		}); err != nil {
			return unavailable(err)
		}
	}
	if err := q.InsertAudit(ctx, qadmin.InsertAuditParams{
		Action: "admin.login.failed", TargetType: "admin",
		RequestID: requestID, ClientIpHash: ipHash,
	}); err != nil {
		return unavailable(err)
	}
	return nil
}

func (s *Store) openSession(ctx context.Context, q *qadmin.Queries, in app.LoginInput, fingerprint string, member pgtype.UUID) (app.LoginResult, error) {
	sessionID, err := s.NewID()
	if err != nil || !domain.ValidUUID(sessionID) {
		return app.LoginResult{}, domain.ErrUnavailable
	}
	rawToken, err := token(s.Random, domain.SessionTokenBytes)
	if err != nil {
		return app.LoginResult{}, unavailable(err)
	}
	rawCSRF, err := token(s.Random, domain.SessionTokenBytes)
	if err != nil {
		return app.LoginResult{}, unavailable(err)
	}
	tokenSalt, err := token(s.Random, domain.SessionSaltBytes)
	if err != nil {
		return app.LoginResult{}, unavailable(err)
	}
	csrfSalt, err := token(s.Random, domain.SessionSaltBytes)
	if err != nil {
		return app.LoginResult{}, unavailable(err)
	}
	expires := in.Now.Add(domain.AbsoluteLifetime)
	if err := q.InsertSession(ctx, qadmin.InsertSessionParams{
		ID:             uid(sessionID),
		TokenLookup:    domain.LookupDigest(rawToken),
		TokenSalt:      tokenSalt,
		TokenHash:      domain.SaltedHash(tokenSalt, rawToken),
		CsrfSalt:       csrfSalt,
		CsrfHash:       domain.SaltedHash(csrfSalt, rawCSRF),
		KeyFingerprint: fingerprint,
		CreatedAt:      stamp(in.Now),
		LastSeenAt:     stamp(in.Now),
		ExpiresAt:      stamp(expires),
		MemberID:       member,
	}); err != nil {
		return app.LoginResult{}, unavailable(err)
	}
	if in.Replaces != "" {
		if err := q.RevokeReplacedSession(ctx, qadmin.RevokeReplacedSessionParams{Now: stamp(in.Now), TokenLookup: in.Replaces}); err != nil {
			return app.LoginResult{}, unavailable(err)
		}
	}
	if err := q.InsertAudit(ctx, qadmin.InsertAuditParams{
		SessionID: uid(sessionID), Action: "admin.login",
		TargetType: "admin_session", TargetID: sessionID,
		RequestID: in.RequestID, ClientIpHash: in.IPHash,
	}); err != nil {
		return app.LoginResult{}, unavailable(err)
	}
	return app.LoginResult{Token: rawToken, CSRFToken: rawCSRF, Fingerprint: fingerprint, ExpiresAt: expires}, nil
}

// loginLimit answers how long this address must wait. The global block bounds
// what unknown addresses try together, so it does not hold an address where a
// login succeeded lately; the limit per address holds everyone.
func loginLimit(ctx context.Context, q *qadmin.Queries, sentinel qadmin.LockLoginWindowRow, ip qadmin.SumLoginFailuresRow, ipHash string, now time.Time) (time.Duration, bool, error) {
	if globallyBlocked(sentinel, now) {
		known, err := q.AddressLoggedInSince(ctx, qadmin.AddressLoggedInSinceParams{
			ClientIpHash: ipHash, Since: stamp(now.Add(-knownAddressWindow)),
		})
		if err != nil {
			return 0, false, unavailable(err)
		}
		if !known {
			return retryAfter(sentinel.BlockedUntil.Time, now), true, nil
		}
	}
	if ip.Failures >= ipFailureLimit {
		return retryAfter(ip.Oldest.Time.Add(ipWindow), now), true, nil
	}
	return 0, false, nil
}

func globallyBlocked(sentinel qadmin.LockLoginWindowRow, now time.Time) bool {
	return sentinel.BlockedUntil.Valid && now.Before(sentinel.BlockedUntil.Time)
}

func retryAfter(until, now time.Time) time.Duration {
	wait := until.Sub(now)
	if wait < time.Millisecond {
		return time.Millisecond
	}
	return wait
}

func (s *Store) Authenticate(ctx context.Context, rawToken string, now time.Time) (app.Session, error) {
	if s == nil || s.Pool == nil || !domain.ValidToken(rawToken) {
		return app.Session{}, domain.ErrUnauthorized
	}
	row, err := qadmin.New(s.Pool).TouchSession(ctx, qadmin.TouchSessionParams{
		TokenLookup: domain.LookupDigest(rawToken),
		Now:         stamp(now),
		IdleCutoff:  stamp(now.Add(-domain.IdleTimeout)),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Session{}, domain.ErrUnauthorized
	}
	if err != nil {
		return app.Session{}, unavailable(err)
	}
	want := domain.SaltedHash(row.TokenSalt, rawToken)
	if subtle.ConstantTimeCompare([]byte(want), []byte(row.TokenHash)) != 1 {
		return app.Session{}, domain.ErrUnauthorized
	}
	return app.Session{
		ID:             idstr(row.ID),
		KeyFingerprint: row.KeyFingerprint,
		CSRFSalt:       row.CsrfSalt,
		CSRFHash:       row.CsrfHash,
		CreatedAt:      row.CreatedAt.Time,
		LastSeenAt:     row.LastSeenAt.Time,
		ExpiresAt:      row.ExpiresAt.Time,
		MemberID:       idstr(row.MemberID),
		MemberName:     row.MemberName,
		Permissions:    known(row.Permissions),
	}, nil
}

// known drops a stored name that the running catalog no longer has.
func known(raw []string) []domain.Permission {
	out := make([]domain.Permission, 0, len(raw))
	for _, p := range domain.Permissions {
		if slices.Contains(raw, string(p)) {
			out = append(out, p)
		}
	}
	return out
}

// confirmActor checks inside the mutation that the session is live and that
// the person still holds the power (B-BR-BO-03). The shared lock on the person
// makes a concurrent removal wait or win.
func confirmActor(ctx context.Context, tx pgx.Tx, m app.Mutation) error {
	return confirmLive(ctx, qadmin.New(tx), m)
}

func confirmLive(ctx context.Context, q *qadmin.Queries, m app.Mutation) error {
	member, err := q.MutationActor(ctx, uid(m.SessionID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrUnauthorized
	}
	if err != nil {
		return unavailable(err)
	}
	if !member.Valid {
		return nil
	}
	if _, err := q.ShareLiveMember(ctx, member); errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrUnauthorized
	} else if err != nil {
		return unavailable(err)
	}
	if _, err := q.ShareMemberRoles(ctx, member); err != nil {
		return unavailable(err)
	}
	held, err := q.MemberPermissions(ctx, member)
	if err != nil {
		return unavailable(err)
	}
	if !domain.Allowed(false, known(held), m.Need) {
		return domain.ErrForbidden
	}
	return nil
}

func (s *Store) Logout(ctx context.Context, session app.Session, m app.Mutation) (app.MutationResult, error) {
	return s.mutate(ctx, m, func(ctx context.Context, tx pgx.Tx) (app.MutationResult, []app.AuditEvent, error) {
		q := qadmin.New(tx)
		n, err := q.RevokeSession(ctx, qadmin.RevokeSessionParams{ID: uid(session.ID), Now: stamp(m.Now)})
		if err != nil {
			return app.MutationResult{}, nil, unavailable(err)
		}
		if n != 1 {
			return app.MutationResult{}, nil, domain.ErrUnauthorized
		}
		return app.MutationResult{Status: 204}, nil, nil
	})
}

func (s *Store) RevokeAll(ctx context.Context, _ app.Session, m app.Mutation) (app.MutationResult, error) {
	return s.mutate(ctx, m, func(ctx context.Context, tx pgx.Tx) (app.MutationResult, []app.AuditEvent, error) {
		if _, err := qadmin.New(tx).RevokeAllSessions(ctx, stamp(m.Now)); err != nil {
			return app.MutationResult{}, nil, unavailable(err)
		}
		return app.MutationResult{Status: 204}, nil, nil
	})
}

// Mutate is the exported transactional mutation helper used by later admin
// surfaces (grants and roles).
func (s *Store) Mutate(ctx context.Context, m app.Mutation, fn func(context.Context, pgx.Tx) (app.MutationResult, []app.AuditEvent, error)) (app.MutationResult, error) {
	return s.mutate(ctx, m, fn)
}

// RunInTx runs one read-only composition inside a bounded transaction.
func (s *Store) RunInTx(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
	if s == nil || s.Pool == nil {
		return domain.ErrUnavailable
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return unavailable(err)
	}
	defer rollback(tx)
	if err := fn(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return unavailable(err)
	}
	return nil
}

func (s *Store) SearchAccounts(ctx context.Context, query string) ([]app.Account, error) {
	if s == nil || s.Pool == nil {
		return nil, domain.ErrUnavailable
	}
	params := qadmin.SearchAccountsParams{Query: query, Prefix: likePrefix(query)}
	if domain.ValidUUID(query) {
		params.ID = uid(query)
	}
	if accountdomain.ValidEmail(query) {
		params.AddressHash = accountdomain.AddressHash(query)
	}
	rows, err := qadmin.New(s.Pool).SearchAccounts(ctx, params)
	if err != nil {
		return nil, unavailable(err)
	}
	out := make([]app.Account, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.Account{ID: idstr(row.ID), Alias: row.Alias, DisplayName: row.DisplayName.String, Status: row.Status, CreatedAt: row.CreatedAt.Time})
	}
	return out, nil
}

func (s *Store) ListAccounts(ctx context.Context, filter app.AccountFilter) ([]app.AccountRow, error) {
	if s == nil || s.Pool == nil {
		return nil, domain.ErrUnavailable
	}
	if filter.Limit < 1 || filter.Limit > 101 {
		return nil, domain.ErrInvalid
	}
	params := qadmin.ListAccountsParams{
		Query: filter.Query, Prefix: likePrefix(filter.Query), Status: filter.Status, Access: filter.Access,
		BeforeCreated: stamp(filter.BeforeCreated), BeforeID: uid(filter.BeforeID),
		PolicyVersion: entdomain.PolicyVersion, RowLimit: int32(filter.Limit),
	}
	if domain.ValidUUID(filter.Query) {
		params.ID = uid(filter.Query)
	}
	if accountdomain.ValidEmail(filter.Query) {
		params.AddressHash = accountdomain.AddressHash(filter.Query)
	}
	rows, err := qadmin.New(s.Pool).ListAccounts(ctx, params)
	if err != nil {
		return nil, unavailable(err)
	}
	out := make([]app.AccountRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, app.AccountRow{
			Account: app.Account{ID: idstr(row.ID), Alias: row.Alias, DisplayName: row.DisplayName.String, Status: row.Status, CreatedAt: row.CreatedAt.Time},
			Granted: row.Granted, Paid: row.Paid,
		})
	}
	return out, nil
}

func (s *Store) GetAccountTx(ctx context.Context, tx pgx.Tx, accountID string) (app.Account, error) {
	row, err := qadmin.New(tx).GetAccount(ctx, uid(accountID))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Account{}, domain.ErrNotFound
	}
	if err != nil {
		return app.Account{}, unavailable(err)
	}
	return app.Account{ID: idstr(row.ID), Alias: row.Alias, DisplayName: row.DisplayName.String, Status: row.Status, CreatedAt: row.CreatedAt.Time}, nil
}

func (s *Store) ListAudit(ctx context.Context, filter app.AuditFilter) ([]app.AuditRecord, error) {
	if s == nil || s.Pool == nil {
		return nil, domain.ErrUnavailable
	}
	limit := filter.Limit
	if limit < 1 || limit > 101 {
		limit = 20
	}
	action, target := pgtype.Text{}, pgtype.Text{}
	if filter.Action != "" {
		action = pgtype.Text{String: filter.Action, Valid: true}
	}
	if filter.TargetID != "" {
		target = pgtype.Text{String: filter.TargetID, Valid: true}
	}
	byOwner := filter.Member == app.AuditByOwner
	person := pgtype.UUID{}
	if filter.Member != "" && !byOwner {
		if person = uid(filter.Member); !person.Valid {
			return nil, domain.ErrInvalid
		}
	}
	rows, err := qadmin.New(s.Pool).ListAuditEvents(ctx, qadmin.ListAuditEventsParams{
		Action: action, TargetID: target, MemberID: person, ByOwner: byOwner, BeforeAt: stamp(filter.BeforeAt),
		BeforeID: pgtype.Int8{Int64: filter.BeforeID, Valid: filter.BeforeID != 0}, RowLimit: int32(limit),
	})
	if err != nil {
		return nil, unavailable(err)
	}
	out := make([]app.AuditRecord, 0, len(rows))
	for _, row := range rows {
		record := app.AuditRecord{
			ID: row.ID, At: row.At.Time, SessionID: idstr(row.SessionID), MemberID: idstr(row.MemberID), MemberName: row.MemberName,
			Action: row.Action, TargetType: row.TargetType, TargetID: row.TargetID,
			Reason: row.Reason, RequestID: row.RequestID, ClientIPHash: row.ClientIpHash,
		}
		if len(row.Before) > 0 {
			record.Before = json.RawMessage(row.Before)
		}
		if len(row.After) > 0 {
			record.After = json.RawMessage(row.After)
		}
		out = append(out, record)
	}
	return out, nil
}

func (s *Store) PaidSummaryTx(ctx context.Context, tx pgx.Tx, accountID string) (app.PaidSummary, error) {
	row, err := qadmin.New(tx).AccountPaidSummary(ctx, uid(accountID))
	if err != nil {
		return app.PaidSummary{}, unavailable(err)
	}
	summary := app.PaidSummary{State: "NONE"}
	if row.PaidActive > 0 {
		summary.State = "ACTIVE"
	}
	if row.PaidUntil.Valid {
		until := row.PaidUntil.Time
		summary.ValidUntil = &until
	}
	return summary, nil
}

func likePrefix(query string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(query) + "%"
}

// mutate reserves one idempotency key, runs fn, writes the append-only audit
// rows and stores the safe outcome in the same transaction.
func (s *Store) mutate(ctx context.Context, m app.Mutation, fn func(context.Context, pgx.Tx) (app.MutationResult, []app.AuditEvent, error)) (app.MutationResult, error) {
	return s.mutateWithProof(ctx, m, false, fn)
}

// MutateFresh revalidates current DB proof on new commands AND stored retries.
// Consumers still authenticate the configured admin key and CSRF at HTTP entry.
func (s *Store) MutateFresh(ctx context.Context, m app.Mutation, fn func(context.Context, pgx.Tx) (app.MutationResult, []app.AuditEvent, error)) (app.MutationResult, error) {
	return s.mutateWithProof(ctx, m, true, fn)
}

// ConfirmFreshTx refuses a session older than 15 minutes with ErrSignInAge while
// it is live, and with ErrUnauthorized when it ended.
func (s *Store) ConfirmFreshTx(ctx context.Context, tx pgx.Tx, sessionID string) error {
	if tx == nil || !domain.ValidUUID(sessionID) {
		return domain.ErrUnauthorized
	}
	_, e := qadmin.New(tx).LockFreshOperatorSession(ctx, uid(sessionID))
	if errors.Is(e, pgx.ErrNoRows) {
		if e = lockLiveSession(ctx, tx, sessionID); e == nil {
			e = domain.ErrSignInAge
		}
		return e
	}
	if e != nil {
		return unavailable(e)
	}
	return nil
}

func (s *Store) confirm(ctx context.Context, tx pgx.Tx, m app.Mutation, fresh bool) error {
	if fresh {
		if err := s.ConfirmFreshTx(ctx, tx, m.SessionID); err != nil {
			return err
		}
	}
	if err := confirmActor(ctx, tx, m); err != nil {
		return err
	}
	if fresh || (m.Action != "admin.grant.create" && m.Action != "admin.grant.revoke") {
		return nil
	}
	return lockLiveSession(ctx, tx, m.SessionID)
}

// lockLiveSession holds a live session until the grant commits, so logout and
// global revocation win or wait (B-BR-ADM-14). A replay needs the same
// authority as a new grant. The person's row is locked before, in the order a
// removal uses, so the two cannot deadlock.
func lockLiveSession(ctx context.Context, tx pgx.Tx, sessionID string) error {
	_, err := qadmin.New(tx).LockGrantOperator(ctx, uid(sessionID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrUnauthorized
	}
	if err != nil {
		return unavailable(err)
	}
	return nil
}

func (s *Store) mutateWithProof(ctx context.Context, m app.Mutation, fresh bool, fn func(context.Context, pgx.Tx) (app.MutationResult, []app.AuditEvent, error)) (app.MutationResult, error) {
	if s == nil || s.Pool == nil || !domain.ValidUUID(m.SessionID) || !domain.ValidUUID(m.Key) || !domain.ValidHash(m.RequestHash) {
		return app.MutationResult{}, domain.ErrInvalid
	}
	sessionID := uid(m.SessionID)
	key := uid(m.Key)
	for {
		tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
		if err != nil {
			return app.MutationResult{}, unavailable(err)
		}
		if err := s.confirm(ctx, tx, m, fresh); err != nil {
			rollback(tx)
			return app.MutationResult{}, err
		}
		q := qadmin.New(tx)
		_, err = q.ReserveMutation(ctx, qadmin.ReserveMutationParams{
			SessionID: sessionID, Key: key, Action: m.Action, RequestHash: m.RequestHash,
		})
		if err == nil {
			out, events, err := fn(ctx, tx)
			if err != nil {
				rollback(tx)
				return app.MutationResult{}, err
			}
			if len(events) == 0 {
				events = []app.AuditEvent{{Action: m.Action, TargetType: m.TargetType, TargetID: m.TargetID, Reason: m.Reason}}
			}
			for _, event := range events {
				if err := q.InsertAudit(ctx, qadmin.InsertAuditParams{
					SessionID: sessionID, Action: event.Action, TargetType: event.TargetType,
					TargetID: event.TargetID, Reason: event.Reason, Before: event.Before,
					After: event.After, RequestID: m.RequestID, ClientIpHash: m.ClientIPHash,
				}); err != nil {
					rollback(tx)
					return app.MutationResult{}, unavailable(err)
				}
			}
			if err := q.CompleteMutation(ctx, qadmin.CompleteMutationParams{
				ResponseCode: pgtype.Int4{Int32: int32(out.Status), Valid: true},
				ResponseBody: out.Body, SessionID: sessionID, Key: key,
			}); err != nil {
				rollback(tx)
				return app.MutationResult{}, unavailable(err)
			}
			if err := tx.Commit(ctx); err != nil {
				return app.MutationResult{}, unavailable(err)
			}
			return out, nil
		}
		rollback(tx)
		if !errors.Is(err, pgx.ErrNoRows) {
			return app.MutationResult{}, unavailable(err)
		}

		lockTx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
		if err != nil {
			return app.MutationResult{}, unavailable(err)
		}
		if err := s.confirm(ctx, lockTx, m, fresh); err != nil {
			rollback(lockTx)
			return app.MutationResult{}, err
		}
		stored, err := qadmin.New(lockTx).LockMutation(ctx, qadmin.LockMutationParams{SessionID: sessionID, Key: key})
		if err != nil {
			rollback(lockTx)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return app.MutationResult{}, unavailable(err)
		}
		rollback(lockTx)
		if !stored.ResponseCode.Valid {
			if err := qadmin.New(s.Pool).DeleteMutation(ctx, qadmin.DeleteMutationParams{SessionID: sessionID, Key: key}); err != nil {
				return app.MutationResult{}, unavailable(err)
			}
			continue
		}
		if stored.Action != m.Action || stored.RequestHash != m.RequestHash {
			return app.MutationResult{}, domain.ErrConflict
		}
		return app.MutationResult{Status: int(stored.ResponseCode.Int32), Body: stored.ResponseBody, Replayed: true}, nil
	}
}

// PurgeCommandAnswers removes at most limit stored answers of sessions that
// expired more than domain.AnswerRetention ago, oldest first, and reports how
// many and when the oldest session expired. Sessions and audit stay.
func (s *Store) PurgeCommandAnswers(ctx context.Context, now time.Time, limit int) (int64, time.Time, error) {
	if s == nil || s.Pool == nil {
		return 0, time.Time{}, domain.ErrUnavailable
	}
	if now.IsZero() || limit < 1 || limit > math.MaxInt32 {
		return 0, time.Time{}, domain.ErrInvalid
	}
	row, err := qadmin.New(s.Pool).PurgeCommandAnswers(ctx, qadmin.PurgeCommandAnswersParams{
		ExpiredBefore: stamp(now.Add(-domain.AnswerRetention)), Batch: int32(limit),
	})
	if err != nil {
		return 0, time.Time{}, unavailable(err)
	}
	return row.Purged, row.Oldest.Time, nil
}

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}
