package adapters

import (
	"context"
	"errors"
	"io"
	"time"

	qadmin "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/admin"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	factorTarget = "backoffice_second_factor"

	auditFactorBegin    = "admin.second_factor.begin"
	auditFactorConfirm  = "admin.second_factor.confirm"
	auditFactorDisable  = "admin.second_factor.disable"
	auditFactorReset    = "admin.second_factor.reset"
	auditFactorRefused  = "admin.second_factor.refused"
	auditFactorRecovery = "admin.second_factor.recovery_used"
	auditFactorReplayed = "admin.second_factor.replayed"
	auditFactorRequired = "admin.second_factor.required"
)

// factorSubject is the audit target of one person.
func factorSubject(member string) string {
	if member == "" {
		return "owner"
	}
	return member
}

// SecondFactorStatus is the state of one person's second factor.
func (s *Store) SecondFactorStatus(ctx context.Context, member string) (app.SecondFactor, error) {
	if s == nil || s.Pool == nil {
		return app.SecondFactor{}, domain.ErrUnavailable
	}
	if s.Sealer == nil {
		return app.SecondFactor{}, domain.ErrNotFound
	}
	row, err := qadmin.New(s.Pool).SecondFactorStatus(ctx, uid(member))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return app.SecondFactor{State: app.SecondFactorOff}, nil
	case err != nil:
		return app.SecondFactor{}, domain.ErrUnavailable
	case !row.ConfirmedAt.Valid:
		return app.SecondFactor{State: app.SecondFactorPending}, nil
	}
	return app.SecondFactor{State: app.SecondFactorActive, RecoveryLeft: int(row.RecoveryLeft)}, nil
}

// BeginSecondFactor starts the enrolment of the person of the session
// (B-BR-BO-63). The person types their key again, under the login limits, so a
// session alone cannot bind an authenticator.
func (s *Store) BeginSecondFactor(ctx context.Context, m app.Mutation, proof app.KeyProof, account string) (app.Enrolment, error) {
	var out app.Enrolment
	if err := s.ownReady(m); err != nil {
		return out, err
	}
	if !domain.ValidHash(proof.PresentedHash) || proof.Verify == nil {
		return out, domain.ErrInvalid
	}
	secret := make([]byte, domain.TOTPSecretBytes)
	err := s.attempt(ctx, m.ClientIPHash, m.RequestID, m.Now, func(q *qadmin.Queries) (bool, error) {
		m.Need = domain.OwnSession
		if err := confirmLive(ctx, q, m); err != nil {
			return false, err
		}
		actor, err := q.MutationActor(ctx, uid(m.SessionID))
		if err != nil {
			return false, domain.ErrUnavailable
		}
		member := idstr(actor)
		if ok, err := ownKey(ctx, q, member, proof, m.Now); err != nil || !ok {
			return false, err
		}
		if _, err := io.ReadFull(s.Random, secret); err != nil {
			return false, domain.ErrUnavailable
		}
		sealed, err := s.Sealer.Seal(s.Random, member, secret)
		if err != nil {
			return false, err
		}
		id, err := s.NewID()
		if err != nil {
			return false, domain.ErrUnavailable
		}
		factor, err := q.StartSecondFactor(ctx, qadmin.StartSecondFactorParams{ID: uid(id), MemberID: actor, SealedSecret: sealed, CreatedAt: stamp(m.Now)})
		if errors.Is(err, pgx.ErrNoRows) {
			return false, domain.ErrState
		}
		if err != nil {
			return false, domain.ErrUnavailable
		}
		codes, err := s.newRecoveryCodes(ctx, q, factor)
		if err != nil {
			return false, err
		}
		out = app.Enrolment{Secret: domain.EncodeTOTPSecret(secret), URI: domain.TOTPURI(secret, account), RecoveryCodes: codes}
		return true, factorAudit(ctx, q, auditFactorBegin, proofOf(m, member, ""), m.Reason)
	})
	// The limiter answers a wrong key as a refused login, which the panel
	// would read as a lost session.
	if errors.Is(err, domain.ErrDenied) {
		err = domain.ErrKeyRefused
	}
	if err != nil {
		return app.Enrolment{}, err
	}
	return out, nil
}

// ownKey reports whether the typed key is the one of the person of the session.
func ownKey(ctx context.Context, q *qadmin.Queries, member string, proof app.KeyProof, now time.Time) (bool, error) {
	owner := proof.Verify()
	if member == "" || owner || !proof.MemberKey {
		return member == "" && owner, nil
	}
	row, err := q.MemberByKey(ctx, qadmin.MemberByKeyParams{KeyHash: text(proof.PresentedHash), Now: stamp(now)})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, domain.ErrUnavailable
	}
	return idstr(row.ID) == member, nil
}

// newRecoveryCodes replaces the codes of a pending factor and answers them
// once. They open nothing until the factor is confirmed.
func (s *Store) newRecoveryCodes(ctx context.Context, q *qadmin.Queries, factor pgtype.UUID) ([]string, error) {
	hashes := make([]string, domain.RecoveryCodeCount)
	codes := make([]string, domain.RecoveryCodeCount)
	raw := make([]byte, domain.RecoveryCodeBytes)
	for i := range codes {
		if _, err := io.ReadFull(s.Random, raw); err != nil {
			return nil, domain.ErrUnavailable
		}
		codes[i] = domain.NewRecoveryCode(raw)
		normalized, ok := domain.NormalizeRecoveryCode(codes[i])
		if !ok {
			return nil, domain.ErrUnavailable
		}
		hashes[i] = domain.HashRecoveryCode(normalized)
	}
	if err := q.DeleteRecoveryCodes(ctx, factor); err != nil {
		return nil, domain.ErrUnavailable
	}
	if err := q.AddRecoveryCodes(ctx, qadmin.AddRecoveryCodesParams{FactorID: factor, CodeHashes: hashes}); err != nil {
		return nil, domain.ErrUnavailable
	}
	return codes, nil
}

// ConfirmSecondFactor turns a pending enrolment on with a valid code
// (B-BR-BO-64). Nothing that the person still needs is in the answer, so a lost
// one locks nobody out.
func (s *Store) ConfirmSecondFactor(ctx context.Context, m app.Mutation, code string) error {
	refused := false
	err := s.ownFactor(ctx, m, func(q *qadmin.Queries, member string) error {
		row, err := q.LockSecondFactor(ctx, uid(member))
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrState
		}
		if err != nil {
			return domain.ErrUnavailable
		}
		if row.ConfirmedAt.Valid {
			return domain.ErrState
		}
		failures := times(row.FailedAt)
		if retry, locked := domain.SecondFactorLocked(failures, m.Now); locked {
			return &domain.RateLimitedError{RetryAfter: retry}
		}
		secret, err := s.Sealer.Open(member, row.SealedSecret)
		if err != nil {
			return err
		}
		step, ok := domain.MatchTOTP(secret, code, m.Now, row.LastUsedStep)
		if !ok {
			refused = true
			return refuse(ctx, q, row.ID, failures, proofOf(m, member, code), m.Now)
		}
		if err := q.ConfirmSecondFactor(ctx, qadmin.ConfirmSecondFactorParams{ConfirmedAt: stamp(m.Now), LastUsedStep: step, ID: row.ID}); err != nil {
			return domain.ErrUnavailable
		}
		// A session opened with the key alone may not outlive the factor.
		if _, err := q.RevokePersonSessions(ctx, qadmin.RevokePersonSessionsParams{Now: stamp(m.Now), MemberID: uid(member), KeepID: uid(m.SessionID)}); err != nil {
			return domain.ErrUnavailable
		}
		return factorAudit(ctx, q, auditFactorConfirm, proofOf(m, member, ""), m.Reason)
	})
	if err == nil && refused {
		return domain.ErrCodeRefused
	}
	return err
}

// DisableSecondFactor needs a code of the factor that it removes
// (B-BR-BO-66).
func (s *Store) DisableSecondFactor(ctx context.Context, m app.Mutation, code string) error {
	refused := false
	err := s.ownFactor(ctx, m, func(q *qadmin.Queries, member string) error {
		proof := proofOf(m, member, code)
		proof.Disabling = true
		asked, ok, err := s.checkSecondFactor(ctx, q, proof, m.Now)
		if err != nil {
			return err
		}
		if !asked {
			return domain.ErrState
		}
		if !ok {
			refused = true
			return nil
		}
		if _, err := q.DeleteSecondFactor(ctx, uid(member)); err != nil {
			return domain.ErrUnavailable
		}
		return factorAudit(ctx, q, auditFactorDisable, proofOf(m, member, ""), m.Reason)
	})
	if err == nil && refused {
		return domain.ErrCodeRefused
	}
	return err
}

// ResetSecondFactor is the operator's way out for a person who lost the
// authenticator and the recovery codes (B-BR-BO-68). It needs no server key and
// reports whether there was anything to remove.
func (s *Store) ResetSecondFactor(ctx context.Context, member, reason string) (bool, error) {
	if s == nil || s.Pool == nil {
		return false, domain.ErrUnavailable
	}
	if (member != "" && !domain.ValidUUID(member)) || !domain.ValidReason(reason) {
		return false, domain.ErrInvalid
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, domain.ErrUnavailable
	}
	defer rollback(tx)
	q := qadmin.New(tx)
	n, err := q.DeleteSecondFactor(ctx, uid(member))
	var refusal *pgconn.PgError
	const readOnly = "25006" // read_only_sql_transaction
	if errors.As(err, &refusal) && refusal.Code == readOnly {
		return false, domain.ErrReadOnlyCopy
	}
	if err != nil {
		return false, domain.ErrUnavailable
	}
	if n == 0 {
		return false, nil
	}
	if _, err := q.RevokePersonSessions(ctx, qadmin.RevokePersonSessionsParams{Now: stamp(time.Now()), MemberID: uid(member)}); err != nil {
		return false, domain.ErrUnavailable
	}
	if err := factorAudit(ctx, q, auditFactorReset, app.SecondFactorProof{MemberID: member}, reason); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, domain.ErrUnavailable
	}
	return true, nil
}

// checkSecondFactor judges one code inside the caller's transaction, holding
// the person's row. asked is false for a person with nothing confirmed, or
// with the feature off. A refused code is counted and audited, so the caller
// must commit also when ok is false. Disable counts its refusals apart from
// login (B-BR-BO-65).
func (s *Store) checkSecondFactor(ctx context.Context, q *qadmin.Queries, proof app.SecondFactorProof, now time.Time) (asked, ok bool, err error) {
	if s.Sealer == nil {
		return false, false, nil
	}
	row, err := q.LockSecondFactor(ctx, uid(proof.MemberID))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !row.ConfirmedAt.Valid) {
		return false, false, nil
	}
	if err != nil {
		return false, false, domain.ErrUnavailable
	}
	// A missing code is no guess, so it is asked for also during a lock.
	if proof.Code == "" {
		return true, false, domain.ErrCodeRequired
	}
	failures := times(row.FailedAt)
	if proof.Disabling {
		failures = times(row.DisableFailedAt)
	}
	retry, locked := domain.SecondFactorLocked(failures, now)
	// A recovery code needs no server key, so it still works after the key
	// was replaced by mistake. It cannot be guessed, so a lock does not stop
	// an unused one.
	if normalized, is := domain.NormalizeRecoveryCode(proof.Code); is {
		n, err := q.UseRecoveryCode(ctx, qadmin.UseRecoveryCodeParams{UsedAt: stamp(now), FactorID: row.ID, CodeHash: domain.HashRecoveryCode(normalized)})
		if err != nil {
			return true, false, domain.ErrUnavailable
		}
		if n == 1 {
			if err := q.SetSecondFactorFailures(ctx, qadmin.SetSecondFactorFailuresParams{FailedAt: []pgtype.Timestamptz{}, ID: row.ID}); err != nil {
				return true, false, domain.ErrUnavailable
			}
			return true, true, factorAudit(ctx, q, auditFactorRecovery, proof, "")
		}
		if locked {
			return true, false, &domain.RateLimitedError{RetryAfter: retry}
		}
		return true, false, refuse(ctx, q, row.ID, failures, proof, now)
	}
	if locked {
		return true, false, &domain.RateLimitedError{RetryAfter: retry}
	}
	secret, err := s.Sealer.Open(proof.MemberID, row.SealedSecret)
	if err != nil {
		return true, false, err
	}
	step, matched := domain.MatchTOTP(secret, proof.Code, now, row.LastUsedStep)
	if !matched {
		// A right code whose step was used is no guess: one command after
		// another sends it again.
		if _, known := domain.MatchTOTP(secret, proof.Code, now, 0); known {
			return true, false, auditOnce(ctx, q, auditFactorReplayed, proof)
		}
		return true, false, refuse(ctx, q, row.ID, failures, proof, now)
	}
	if err := q.AcceptSecondFactorCode(ctx, qadmin.AcceptSecondFactorCodeParams{LastUsedStep: step, ID: row.ID}); err != nil {
		return true, false, domain.ErrUnavailable
	}
	return true, true, nil
}

// ownFactor runs one change of the second factor of the person who holds the
// session. It does not use the idempotency table: a refused code must commit
// its count, and no stored answer may carry a secret.
func (s *Store) ownFactor(ctx context.Context, m app.Mutation, fn func(*qadmin.Queries, string) error) error {
	if err := s.ownReady(m); err != nil {
		return err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return domain.ErrUnavailable
	}
	defer rollback(tx)
	m.Need = domain.OwnSession
	if err := confirmActor(ctx, tx, m); err != nil {
		return err
	}
	q := qadmin.New(tx)
	member, err := q.MutationActor(ctx, uid(m.SessionID))
	if err != nil {
		return domain.ErrUnavailable
	}
	if err := fn(q, idstr(member)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.ErrUnavailable
	}
	return nil
}

// ownReady refuses a change that cannot run at all.
func (s *Store) ownReady(m app.Mutation) error {
	if s == nil || s.Pool == nil || s.NewID == nil || s.Random == nil {
		return domain.ErrUnavailable
	}
	if s.Sealer == nil {
		return domain.ErrNotFound
	}
	if !domain.ValidUUID(m.SessionID) || m.Now.IsZero() {
		return domain.ErrInvalid
	}
	return nil
}

func proofOf(m app.Mutation, member, code string) app.SecondFactorProof {
	return app.SecondFactorProof{MemberID: member, Code: code, SessionID: m.SessionID, RequestID: m.RequestID, IPHash: m.ClientIPHash}
}

// refuse counts one refused code and audits it.
func refuse(ctx context.Context, q *qadmin.Queries, factor pgtype.UUID, failures []time.Time, proof app.SecondFactorProof, now time.Time) error {
	recent := append(domain.RecentFailures(failures, now), now)
	stored := make([]pgtype.Timestamptz, len(recent))
	for i, at := range recent {
		stored[i] = stamp(at)
	}
	var err error
	if proof.Disabling {
		err = q.SetSecondFactorDisableFailures(ctx, qadmin.SetSecondFactorDisableFailuresParams{DisableFailedAt: stored, ID: factor})
	} else {
		err = q.SetSecondFactorFailures(ctx, qadmin.SetSecondFactorFailuresParams{FailedAt: stored, ID: factor})
	}
	if err != nil {
		return domain.ErrUnavailable
	}
	return factorAudit(ctx, q, auditFactorRefused, proof, "")
}

// auditOnce records an event that may repeat, without one row for each time.
func auditOnce(ctx context.Context, q *qadmin.Queries, action string, proof app.SecondFactorProof) error {
	if err := q.InsertAuditOnce(ctx, qadmin.InsertAuditOnceParams{
		SessionID: uid(proof.SessionID), Action: action, TargetType: factorTarget, TargetID: factorSubject(proof.MemberID),
		RequestID: proof.RequestID, ClientIpHash: proof.IPHash,
	}); err != nil {
		return domain.ErrUnavailable
	}
	return nil
}

func factorAudit(ctx context.Context, q *qadmin.Queries, action string, proof app.SecondFactorProof, reason string) error {
	if err := q.InsertAudit(ctx, qadmin.InsertAuditParams{
		SessionID: uid(proof.SessionID), Action: action, TargetType: factorTarget, TargetID: factorSubject(proof.MemberID),
		Reason: reason, RequestID: proof.RequestID, ClientIpHash: proof.IPHash,
	}); err != nil {
		return domain.ErrUnavailable
	}
	return nil
}

func times(stored []pgtype.Timestamptz) []time.Time {
	out := make([]time.Time, 0, len(stored))
	for _, at := range stored {
		if at.Valid {
			out = append(out, at.Time)
		}
	}
	return out
}
