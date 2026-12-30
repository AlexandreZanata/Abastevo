//go:build integration

package adapters

import (
	"bytes"
	"context"
	"encoding/base32"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	qadmin "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/admin"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5/pgxpool"
)

type factorHarness struct {
	*teamHarness
	now time.Time
	// keys are the personal keys by member id; the owner has no id.
	keys map[string]string
}

func (h *factorHarness) member(name string, roles ...string) (string, string) {
	h.t.Helper()
	id, key := h.teamHarness.member(name, roles...)
	h.keys[id] = key
	return id, key
}

// start is one new enrolment with the person's key typed again.
func (h *factorHarness) start(session app.Session) (app.Enrolment, error) {
	return h.store.BeginSecondFactor(context.Background(), h.at(session), h.service.KeyProof(h.keys[session.MemberID]), "synthetic")
}

func newFactor(t *testing.T) *factorHarness {
	h := &factorHarness{teamHarness: newTeam(t), now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC), keys: map[string]string{"": syntheticKey('o')}}
	h.store.Sealer = sealer(t, 1)
	return h
}

func sealer(t *testing.T, fill byte) *domain.SecretSealer {
	t.Helper()
	s, err := domain.NewSecretSealer(bytes.Repeat([]byte{fill}, domain.SealingKeyBytes))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// at is one change of the session's own factor at the harness time.
func (h *factorHarness) at(session app.Session) app.Mutation {
	m := h.command(session, domain.OwnSession, "second-factor")
	m.Now = h.now
	return m
}

func (h *factorHarness) code(secret []byte) string {
	return domain.TOTPCode(secret, domain.TOTPStep(h.now))
}

// later moves past the step that was just used.
func (h *factorHarness) later(d time.Duration) { h.now = h.now.Add(d) }

func (h *factorHarness) begin(session app.Session) []byte {
	h.t.Helper()
	secret, _ := h.enrolment(session)
	return secret
}

func (h *factorHarness) enrolment(session app.Session) ([]byte, []string) {
	h.t.Helper()
	enrolment, err := h.start(session)
	if err != nil {
		h.t.Fatal(err)
	}
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(enrolment.Secret)
	if err != nil || len(secret) != domain.TOTPSecretBytes || !strings.Contains(enrolment.URI, "secret="+enrolment.Secret) {
		h.t.Fatal("unusable enrolment")
	}
	return secret, enrolment.RecoveryCodes
}

func (h *factorHarness) enrol(session app.Session) ([]byte, []string) {
	h.t.Helper()
	secret, codes := h.enrolment(session)
	if err := h.store.ConfirmSecondFactor(context.Background(), h.at(session), h.code(secret)); err != nil {
		h.t.Fatal(err)
	}
	h.later(time.Minute)
	return secret, codes
}

// check is the judgement that a login makes, in its own transaction.
func (h *factorHarness) check(member, code string) (asked, ok bool, err error) {
	ctx := context.Background()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return false, false, err
	}
	defer rollback(tx)
	asked, ok, err = h.store.checkSecondFactor(ctx, qadmin.New(tx), app.SecondFactorProof{MemberID: member, Code: code, IPHash: hashIP("198.51.100.9")}, h.now)
	if err != nil {
		return asked, ok, err
	}
	return asked, ok, tx.Commit(ctx)
}

func (h *factorHarness) count(sql string, args ...any) (n int) {
	h.t.Helper()
	if err := h.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

func (h *factorHarness) audits(action string) int {
	return h.count("SELECT count(*) FROM admin_audit_events WHERE action=$1", action)
}

func (h *factorHarness) state(member string) app.SecondFactor {
	h.t.Helper()
	state, err := h.store.SecondFactorStatus(context.Background(), member)
	if err != nil {
		h.t.Fatal(err)
	}
	return state
}

func wrongCode(right string) string {
	return string('0'+(right[0]-'0'+1)%10) + right[1:]
}

// B-BR-BO-62..64 and 67.
func TestSecondFactorEnrolment(t *testing.T) {
	h := newFactor(t)
	ctx := context.Background()
	if state := h.state(""); state.State != app.SecondFactorOff {
		t.Fatalf("state=%+v", state)
	}
	if err := h.store.ConfirmSecondFactor(ctx, h.at(h.owner), "000000"); !errors.Is(err, domain.ErrState) {
		t.Fatalf("confirm without start: %v", err)
	}
	first := h.begin(h.owner)
	if state := h.state(""); state.State != app.SecondFactorPending {
		t.Fatalf("state=%+v", state)
	}
	if asked, _, err := h.check("", h.code(first)); asked || err != nil {
		t.Fatalf("a pending factor was asked: %v %v", asked, err)
	}
	// A new start replaces the pending secret.
	secret, codes := h.enrolment(h.owner)
	if asked, _, err := h.check("", codes[0]); asked || err != nil {
		t.Fatalf("a pending factor was asked: %v %v", asked, err)
	}
	if h.count("SELECT count(*) FROM admin_recovery_codes") != domain.RecoveryCodeCount {
		t.Fatal("a new start must replace the codes of the pending one")
	}
	if err := h.store.ConfirmSecondFactor(ctx, h.at(h.owner), h.code(first)); !errors.Is(err, domain.ErrCodeRefused) {
		t.Fatalf("replaced secret confirmed: %v", err)
	}
	confirmation := h.code(secret)
	err := h.store.ConfirmSecondFactor(ctx, h.at(h.owner), confirmation)
	if err != nil || len(codes) != domain.RecoveryCodeCount {
		t.Fatalf("codes=%d err=%v", len(codes), err)
	}
	if state := h.state(""); state.State != app.SecondFactorActive || state.RecoveryLeft != domain.RecoveryCodeCount {
		t.Fatalf("state=%+v", state)
	}
	if asked, ok, err := h.check("", confirmation); !asked || ok || err != nil {
		t.Fatalf("the confirmation code was accepted again: %v %v %v", asked, ok, err)
	}
	if _, err := h.start(h.owner); !errors.Is(err, domain.ErrState) {
		t.Fatalf("start over a confirmed factor: %v", err)
	}
	if err := h.store.ConfirmSecondFactor(ctx, h.at(h.owner), confirmation); !errors.Is(err, domain.ErrState) {
		t.Fatalf("second confirmation: %v", err)
	}
	// Nothing readable is stored, in the tables or in the audit.
	var stored []byte
	if err := h.pool.QueryRow(ctx, "SELECT sealed_secret FROM admin_second_factors").Scan(&stored); err != nil || bytes.Contains(stored, secret) {
		t.Fatalf("secret stored in the clear: %v", err)
	}
	var dump string
	if err := h.pool.QueryRow(ctx, `SELECT coalesce((SELECT string_agg(c::text, ' ') FROM admin_recovery_codes c), '') ||
		coalesce((SELECT string_agg(e::text, ' ') FROM admin_audit_events e), '')`).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	for _, code := range codes {
		normalized, _ := domain.NormalizeRecoveryCode(code)
		if strings.Contains(dump, code) || strings.Contains(dump, normalized) {
			t.Fatal("a recovery code was stored or audited")
		}
	}
	for _, never := range []string{confirmation, domain.EncodeTOTPSecret(secret)} {
		if strings.Contains(dump, never) && len(never) > 6 {
			t.Fatal("the secret reached the audit")
		}
	}
	if h.audits(auditFactorBegin) != 2 || h.audits(auditFactorConfirm) != 1 || h.audits(auditFactorRefused) != 1 || h.audits(auditFactorReplayed) != 1 {
		t.Fatalf("audit begin=%d confirm=%d refused=%d", h.audits(auditFactorBegin), h.audits(auditFactorConfirm), h.audits(auditFactorRefused))
	}
}

// B-BR-BO-60: without the key nothing exists and nothing is asked.
func TestSecondFactorOffWithoutKey(t *testing.T) {
	h := newFactor(t)
	ctx := context.Background()
	secret, _ := h.enrol(h.owner)
	h.store.Sealer = nil
	if _, err := h.store.SecondFactorStatus(ctx, ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("status: %v", err)
	}
	if _, err := h.start(h.owner); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("begin: %v", err)
	}
	if err := h.store.ConfirmSecondFactor(ctx, h.at(h.owner), h.code(secret)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("confirm: %v", err)
	}
	if err := h.store.DisableSecondFactor(ctx, h.at(h.owner), h.code(secret)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disable: %v", err)
	}
	if asked, _, err := h.check("", ""); asked || err != nil {
		t.Fatalf("asked with the feature off: %v %v", asked, err)
	}
}

// B-BR-BO-61 and 64.
func TestSecondFactorCodesAreSingleUse(t *testing.T) {
	h := newFactor(t)
	secret, codes := h.enrol(h.owner)
	expect := func(code string, want bool) {
		t.Helper()
		asked, ok, err := h.check("", code)
		if !asked || ok != want || err != nil {
			t.Fatalf("asked=%v ok=%v err=%v, want ok=%v", asked, ok, err, want)
		}
	}
	code := h.code(secret)
	expect(code, true)
	expect(code, false)
	expect(domain.TOTPCode(secret, domain.TOTPStep(h.now)-1), false)
	expect(domain.TOTPCode(secret, domain.TOTPStep(h.now)+1), true)
	h.later(time.Hour)
	expect(domain.TOTPCode(secret, domain.TOTPStep(h.now)+2), false)
	expect(strings.ToUpper(codes[0]), true)
	expect(codes[0], false)
	if h.state("").RecoveryLeft != domain.RecoveryCodeCount-1 || h.audits(auditFactorRecovery) != 1 {
		t.Fatalf("left=%d audit=%d", h.state("").RecoveryLeft, h.audits(auditFactorRecovery))
	}
	// Another key cannot open the secret; a recovery code still works.
	h.later(time.Hour)
	h.store.Sealer = sealer(t, 2)
	if _, ok, err := h.check("", h.code(secret)); ok || !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("another key: ok=%v err=%v", ok, err)
	}
	expect(codes[1], true)
}

// B-BR-BO-65.
func TestSecondFactorLimitsRefusedCodes(t *testing.T) {
	h := newFactor(t)
	secret, codes := h.enrol(h.owner)
	for range domain.SecondFactorFailureLimit {
		if _, ok, err := h.check("", wrongCode(h.code(secret))); ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		h.later(time.Second)
	}
	var limited *domain.RateLimitedError
	// Neither an authenticator code nor a wrong recovery code is judged.
	for _, code := range []string{h.code(secret), "aaaa-aaaa-aaaa-aaaa"} {
		if _, ok, err := h.check("", code); ok || !errors.As(err, &limited) || limited.RetryAfter <= 0 {
			t.Fatalf("locked: ok=%v err=%v", ok, err)
		}
	}
	// A missing code is no guess, so it is asked for as usual.
	if _, _, err := h.check("", ""); !errors.Is(err, domain.ErrCodeRequired) {
		t.Fatalf("no code while locked: %v", err)
	}
	// An unused recovery code cannot be guessed and keeps the way in open.
	if _, ok, err := h.check("", codes[0]); !ok || err != nil {
		t.Fatalf("recovery while locked: ok=%v err=%v", ok, err)
	}
	if h.audits(auditFactorRefused) != domain.SecondFactorFailureLimit {
		t.Fatal("refused codes are not audited once each")
	}
	for range domain.SecondFactorFailureLimit {
		_, _, _ = h.check("", wrongCode(h.code(secret)))
	}
	if _, ok, err := h.check("", h.code(secret)); ok || !errors.As(err, &limited) {
		t.Fatalf("locked again: ok=%v err=%v", ok, err)
	}
	h.later(domain.SecondFactorWindow)
	if _, ok, err := h.check("", h.code(secret)); !ok || err != nil {
		t.Fatalf("after the window: ok=%v err=%v", ok, err)
	}
	if h.count("SELECT cardinality(failed_at) FROM admin_second_factors") != 0 {
		t.Fatal("an accepted code must clear the count")
	}
}

// B-BR-BO-65: refusals of a server clock that was ahead have future times, so
// the block outlasts the window after the correction. The runbook sends the
// person to a recovery code.
func TestSecondFactorRecoveryAfterAWrongServerClock(t *testing.T) {
	h := newFactor(t)
	secret, codes := h.enrol(h.owner)
	right := h.code(secret)
	h.later(time.Hour)
	for range domain.SecondFactorFailureLimit {
		if _, ok, err := h.check("", right); ok || err != nil {
			t.Fatalf("clock ahead: ok=%v err=%v", ok, err)
		}
	}
	h.later(domain.SecondFactorWindow - time.Hour)
	var limited *domain.RateLimitedError
	if _, ok, err := h.check("", h.code(secret)); ok || !errors.As(err, &limited) || limited.RetryAfter != time.Hour {
		t.Fatalf("clock corrected, one window later: ok=%v err=%v", ok, err)
	}
	for _, code := range []string{codes[0], h.code(secret)} {
		if _, ok, err := h.check("", code); !ok || err != nil {
			t.Fatalf("the way back: ok=%v err=%v", ok, err)
		}
	}
}

// A pending enrolment keeps its count when it starts again.
func TestSecondFactorRestartKeepsTheCount(t *testing.T) {
	h := newFactor(t)
	ctx := context.Background()
	secret := h.begin(h.owner)
	for range domain.SecondFactorFailureLimit {
		if err := h.store.ConfirmSecondFactor(ctx, h.at(h.owner), wrongCode(h.code(secret))); !errors.Is(err, domain.ErrCodeRefused) {
			t.Fatal(err)
		}
	}
	secret = h.begin(h.owner)
	var limited *domain.RateLimitedError
	if err := h.store.ConfirmSecondFactor(ctx, h.at(h.owner), h.code(secret)); !errors.As(err, &limited) {
		t.Fatalf("restart cleared the limit: %v", err)
	}
}

// B-BR-BO-63, 66 and 68, and BUC-BO-14/15.
func TestSecondFactorDisableResetAndRemoval(t *testing.T) {
	h := newFactor(t)
	ctx := context.Background()
	role := h.role("Synthetic reader", string(domain.AuditRead))
	firstID, firstKey := h.member("Synthetic One", role)
	secondID, secondKey := h.member("Synthetic Two", role)
	first, second := h.login(firstKey), h.login(secondKey)

	ownerSecret, _ := h.enrol(h.owner)
	firstSecret, _ := h.enrol(first)
	_, secondCodes := h.enrol(second)
	if h.count("SELECT count(*) FROM admin_second_factors") != 3 {
		t.Fatal("one factor per person expected")
	}
	// A code of one person opens nothing for another.
	if _, ok, err := h.check(secondID, h.code(firstSecret)); ok || err != nil {
		t.Fatalf("foreign code: %v %v", ok, err)
	}
	if _, ok, err := h.check(firstID, secondCodes[0]); ok || err != nil {
		t.Fatalf("foreign recovery code: %v %v", ok, err)
	}
	if err := h.store.DisableSecondFactor(ctx, h.at(first), wrongCode(h.code(firstSecret))); !errors.Is(err, domain.ErrCodeRefused) {
		t.Fatalf("disable with a wrong code: %v", err)
	}
	if h.state(firstID).State != app.SecondFactorActive {
		t.Fatal("a wrong code disabled the factor")
	}
	if err := h.store.DisableSecondFactor(ctx, h.at(first), h.code(firstSecret)); err != nil {
		t.Fatal(err)
	}
	if h.state(firstID).State != app.SecondFactorOff || h.state("").State != app.SecondFactorActive || h.audits(auditFactorDisable) != 1 {
		t.Fatal("disable must remove only the person's own")
	}
	if err := h.store.DisableSecondFactor(ctx, h.at(first), "000000"); !errors.Is(err, domain.ErrState) {
		t.Fatalf("disable with nothing enrolled: %v", err)
	}

	if _, err := h.store.ResetSecondFactor(ctx, "", "short"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("reset without a reason: %v", err)
	}
	if _, err := h.store.ResetSecondFactor(ctx, "not-a-uuid", "synthetic reason"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("reset of a malformed id: %v", err)
	}
	// The reset works without the server key.
	h.store.Sealer = nil
	if removed, err := h.store.ResetSecondFactor(ctx, "", "synthetic reason"); !removed || err != nil {
		t.Fatalf("reset: %v %v", removed, err)
	}
	if removed, err := h.store.ResetSecondFactor(ctx, "", "synthetic reason"); removed || err != nil {
		t.Fatalf("second reset: %v %v", removed, err)
	}
	h.store.Sealer = sealer(t, 1)
	if _, ok, err := h.check(secondID, secondCodes[0]); !ok || err != nil {
		t.Fatalf("reset removed another person: %v %v", ok, err)
	}
	if asked, _, err := h.check("", h.code(ownerSecret)); asked || err != nil {
		t.Fatalf("owner still asked: %v %v", asked, err)
	}
	if h.audits(auditFactorReset) != 1 {
		t.Fatal("reset audit")
	}
	// The reset ended the owner's sessions.
	h.owner = h.login(h.keys[""])

	if _, err := h.service.SetMemberState(ctx, h.own("remove"), secondID, domain.MemberRemoved); err != nil {
		t.Fatal(err)
	}
	if h.count("SELECT count(*) FROM admin_second_factors") != 0 || h.count("SELECT count(*) FROM admin_recovery_codes") != 0 {
		t.Fatal("removal must delete the factor and its codes")
	}
	// A removed person's session can start nothing.
	if _, err := h.start(second); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("removed person: %v", err)
	}
}

// One code, many requests at once: exactly one is accepted and refused codes
// never pass the limit.
func TestSecondFactorConcurrentUse(t *testing.T) {
	h := newFactor(t)
	secret, codes := h.enrol(h.owner)
	race := func(code string) (accepted, limited int32) {
		var wg sync.WaitGroup
		var okCount, limitedCount atomic.Int32
		for range 12 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, ok, err := h.check("", code)
				var wait *domain.RateLimitedError
				switch {
				case errors.As(err, &wait):
					limitedCount.Add(1)
				case err != nil:
					t.Error(err)
				case ok:
					okCount.Add(1)
				}
			}()
		}
		wg.Wait()
		return okCount.Load(), limitedCount.Load()
	}
	// A used authenticator code is no guess; a used recovery code is, and so
	// is a wrong code.
	for _, tc := range []struct {
		code              string
		accepted, limited int32
	}{
		{h.code(secret), 1, 0},
		{codes[0], 1, 12 - 1 - domain.SecondFactorFailureLimit},
		{wrongCode(h.code(secret)), 0, 12 - domain.SecondFactorFailureLimit},
	} {
		if accepted, limited := race(tc.code); accepted != tc.accepted || limited != tc.limited {
			t.Fatalf("accepted=%d limited=%d, want %d %d", accepted, limited, tc.accepted, tc.limited)
		}
		h.later(domain.SecondFactorWindow)
	}
}

// Every statement of the second factor runs on the login that the migration
// grants, and nothing more is needed.
func TestSecondFactorUnderRuntimeGrants(t *testing.T) {
	fixture := orgtest.New(t)
	role, secret := fixture.ProvisionScriptRole(t)
	pool := fixture.ScriptRuntimePool(t, role, secret, 4)
	store := NewStore(pool)
	store.Sealer = sealer(t, 1)
	key := syntheticKey('o')
	team := &teamHarness{t: t, pool: pool, store: store, service: &app.Service{Store: store, Team: store, NewID: newUUID,
		Keys: []domain.ConfiguredKey{{Hash: domain.HashKey(key), Fingerprint: domain.Fingerprint(domain.HashKey(key))}}}}
	team.owner = team.login(key)
	h := &factorHarness{teamHarness: team, now: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC), keys: map[string]string{"": key}}
	ctx := context.Background()

	totp, codes := h.enrol(h.owner)
	if _, ok, err := h.check("", wrongCode(h.code(totp))); ok || err != nil {
		t.Fatalf("refused: %v %v", ok, err)
	}
	if _, ok, err := h.check("", codes[0]); !ok || err != nil {
		t.Fatalf("recovery: %v %v", ok, err)
	}
	if h.state("").State != app.SecondFactorActive {
		t.Fatal("state")
	}
	if err := h.store.DisableSecondFactor(ctx, h.at(h.owner), h.code(totp)); err != nil {
		t.Fatal(err)
	}
	h.enrol(h.owner)
	if removed, err := h.store.ResetSecondFactor(ctx, "", "synthetic reason"); !removed || err != nil {
		t.Fatalf("reset: %v %v", removed, err)
	}
	h.owner = h.login(key)
	id, _ := h.member("Synthetic Runtime", h.role("Synthetic reader", string(domain.AuditRead)))
	if _, err := h.service.SetMemberState(ctx, h.own("remove"), id, domain.MemberRemoved); err != nil {
		t.Fatal(err)
	}

	// The grants are needed also with the feature off: a login asks nothing of
	// the tables, but a removal does and is undone without them.
	store.Sealer = nil
	id, _ = h.member("Synthetic Second", h.role("Synthetic second reader", string(domain.AuditRead)))
	if _, err := fixture.Admin.Exec(ctx, "REVOKE ALL ON admin_second_factors, admin_recovery_codes FROM "+role); err != nil {
		t.Fatal(err)
	}
	h.owner = h.login(key)
	if _, err := h.service.SetMemberState(ctx, h.own("remove"), id, domain.MemberRemoved); !errors.Is(err, domain.ErrUnavailable) || h.find(id).State != domain.MemberActive {
		t.Fatalf("removal without the grants: %v, state %s", err, h.find(id).State)
	}
}

// B-BR-BO-60..65 and 67: what the login itself does.
func TestLoginAsksTheConfirmedSecondFactor(t *testing.T) {
	h := newFactor(t)
	id, key := h.member("Synthetic Person", h.role("synthetic role", string(domain.AuditRead)))
	person := h.login(key)
	login := func(presented, code string) error {
		t.Helper()
		_, err := h.store.Login(context.Background(), app.LoginInput{
			PresentedHash: domain.HashKey(presented), IPHash: hashIP("198.51.100.77"), Now: h.now, MemberKey: true, Code: code,
			Verify: func() (string, bool) { return "", false },
		})
		return err
	}
	sessions := func() int { return h.count("SELECT count(*) FROM admin_sessions") }
	failures := func() int {
		return h.count("SELECT COALESCE(sum(failures),0)::int FROM admin_login_attempts WHERE scope='ip'")
	}

	// A pending enrolment is never asked.
	h.begin(person)
	if err := login(key, ""); err != nil {
		t.Fatalf("pending: %v", err)
	}
	secret, recovery := h.enrol(person)
	before := sessions()

	if err := login(key, ""); !errors.Is(err, domain.ErrCodeRequired) {
		t.Fatalf("without code: %v", err)
	}
	if h.audits(auditFactorRefused) != 0 || failures() != 0 {
		t.Fatal("a missing code was counted")
	}
	seen := h.count("SELECT count(*) FROM backoffice_members WHERE id=$1 AND last_login_at=$2", id, h.now)
	if err := login(key, wrongCode(h.code(secret))); !errors.Is(err, domain.ErrCodeRefused) {
		t.Fatalf("wrong code: %v", err)
	}
	if h.audits(auditFactorRefused) != 1 || sessions() != before ||
		h.count("SELECT count(*) FROM backoffice_members WHERE id=$1 AND last_login_at=$2", id, h.now) != seen {
		t.Fatal("a refused code was not counted, or it logged in")
	}
	used := h.code(secret)
	if err := login(key, used); err != nil {
		t.Fatalf("right code: %v", err)
	}
	if err := login(key, used); !errors.Is(err, domain.ErrCodeRefused) {
		t.Fatalf("replayed code: %v", err)
	}
	h.later(time.Minute)
	if err := login(key, recovery[0]); err != nil {
		t.Fatalf("recovery code: %v", err)
	}
	if err := login(key, recovery[0]); !errors.Is(err, domain.ErrCodeRefused) {
		t.Fatalf("recovery code twice: %v", err)
	}
	for range domain.SecondFactorFailureLimit {
		_ = login(key, wrongCode(h.code(secret)))
	}
	var limited *domain.RateLimitedError
	if err := login(key, h.code(secret)); !errors.As(err, &limited) {
		t.Fatalf("locked: %v", err)
	}
	// A wrong key is refused as always, whatever code comes with it.
	if err := login("abv_staff_"+strings.Repeat("A", 43), "123456"); !errors.Is(err, domain.ErrDenied) {
		t.Fatalf("wrong key: %v", err)
	}
	// Without the server key the login is as before, enrolled or not.
	h.store.Sealer = nil
	if err := login(key, ""); err != nil {
		t.Fatalf("feature off: %v", err)
	}
}

// ADM-05: the session that the browser holds ends with the whole login, not with
// the right key alone.
func TestLogin_ADM05_AskingForACodeEndsNothing(t *testing.T) {
	h := newFactor(t)
	_, key := h.member("Synthetic Person", h.role("synthetic role", string(domain.AuditRead)))
	person := h.login(key)
	secret, _ := h.enrol(person)
	var held string
	if err := h.pool.QueryRow(context.Background(), "SELECT token_lookup FROM admin_sessions WHERE id=$1", person.ID).Scan(&held); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		code string
		want error
		live int
	}{{"", domain.ErrCodeRequired, 1}, {wrongCode(h.code(secret)), domain.ErrCodeRefused, 1}, {h.code(secret), nil, 0}} {
		_, err := h.store.Login(context.Background(), app.LoginInput{
			PresentedHash: domain.HashKey(key), IPHash: hashIP("198.51.100.77"), Now: h.now, MemberKey: true, Code: step.code, Replaces: held,
			Verify: func() (string, bool) { return "", false },
		})
		if !errors.Is(err, step.want) || h.count("SELECT count(*) FROM admin_sessions WHERE id=$1 AND revoked_at IS NULL", person.ID) != step.live {
			t.Fatalf("want %v and %d live, got %v", step.want, step.live, err)
		}
	}
}

// ADM-04 with the second factor on: only a complete login makes an address
// known to the global block; the right key alone does not.
func TestLogin_ADM04_KeyWithoutCodeLeavesTheAddressUnknown(t *testing.T) {
	h := newFactor(t)
	_, key := h.member("Synthetic Person")
	secret, _ := h.enrol(h.login(key))
	login := func(code string) error {
		_, err := h.store.Login(context.Background(), app.LoginInput{
			PresentedHash: domain.HashKey(key), IPHash: hashIP("203.0.113.62"), Now: h.now, MemberKey: true, Code: code,
			Verify: func() (string, bool) { return "", false },
		})
		return err
	}
	if err := login(""); !errors.Is(err, domain.ErrCodeRequired) {
		t.Fatalf("without code: %v", err)
	}
	failFrom(t, h.store, h.now, globalFailureLimit)
	if err := login(h.code(secret)); !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("inside the block: %v", err)
	}
	h.later(globalBlockDuration)
	if err := login(h.code(secret)); err != nil {
		t.Fatalf("after the block: %v", err)
	}
	failFrom(t, h.store, h.now, 1)
	h.later(time.Minute)
	if err := login(h.code(secret)); err != nil {
		t.Fatalf("known address inside the next block: %v", err)
	}
}

// B-BR-BO-64: confirming ends every other session of the same person, which may
// belong to someone who holds the key alone.
func TestSecondFactorConfirmEndsTheOtherSessions(t *testing.T) {
	h := newFactor(t)
	role := h.role("Synthetic reader", string(domain.AuditRead))
	id, key := h.member("Synthetic One", role)
	_, otherKey := h.member("Synthetic Two", role)
	mine, stale, bystander := h.login(key), h.login(key), h.login(otherKey)
	ownerStale := h.login(syntheticKey('o'))
	live := func(session app.Session) bool {
		return h.count("SELECT count(*) FROM admin_sessions WHERE id=$1 AND revoked_at IS NULL", session.ID) == 1
	}

	h.enrol(mine)
	if !live(mine) || live(stale) {
		t.Fatalf("member %s: own=%v other=%v", id, live(mine), live(stale))
	}
	if !live(bystander) || !live(h.owner) || !live(ownerStale) {
		t.Fatal("another person's session ended")
	}
	h.enrol(h.owner)
	if !live(h.owner) || live(ownerStale) || !live(mine) || !live(bystander) {
		t.Fatal("the owner's confirmation must end the owner's other sessions only")
	}
}

// B-BR-BO-63: a session alone starts nothing. The person's own key is typed
// again, and a wrong one counts against the login limits of the address.
func TestSecondFactorStartAsksThePersonsKey(t *testing.T) {
	h := newFactor(t)
	ctx := context.Background()
	role := h.role("Synthetic reader", string(domain.AuditRead))
	_, key := h.member("Synthetic One", role)
	_, otherKey := h.member("Synthetic Two", role)
	mine := h.login(key)
	ownerKey := h.keys[""]
	secret := h.begin(mine)

	refused := 0
	for _, tc := range []struct {
		session app.Session
		typed   string
	}{{mine, ""}, {mine, "wrong"}, {mine, otherKey}, {mine, ownerKey}, {h.owner, key}} {
		_, err := h.store.BeginSecondFactor(ctx, h.at(tc.session), h.service.KeyProof(tc.typed), "synthetic")
		if errors.Is(err, domain.ErrKeyRefused) {
			refused++
		}
	}
	if refused != domain.SecondFactorFailureLimit {
		t.Fatalf("refused=%d", refused)
	}
	if h.count("SELECT COALESCE(sum(failures),0)::int FROM admin_login_attempts WHERE scope='ip'") != 5 {
		t.Fatal("a wrong key must count against the address")
	}
	var limited *domain.RateLimitedError
	if _, err := h.start(mine); !errors.As(err, &limited) {
		t.Fatalf("a right key from a limited address: %v", err)
	}
	// The pending enrolment of the real person was never replaced.
	h.later(time.Hour)
	if err := h.store.ConfirmSecondFactor(ctx, h.at(mine), h.code(secret)); err != nil {
		t.Fatalf("confirm: %v", err)
	}
}

// B-BR-BO-68: a reset ends the person's sessions, so whoever holds one cannot
// enrol again at once.
func TestSecondFactorResetEndsTheSessions(t *testing.T) {
	h := newFactor(t)
	ctx := context.Background()
	_, key := h.member("Synthetic One", h.role("Synthetic reader", string(domain.AuditRead)))
	person := h.login(key)
	h.enrol(h.owner)
	live := func(session app.Session) bool {
		return h.count("SELECT count(*) FROM admin_sessions WHERE id=$1 AND revoked_at IS NULL", session.ID) == 1
	}
	if removed, err := h.store.ResetSecondFactor(ctx, "", "synthetic reason"); !removed || err != nil {
		t.Fatalf("reset: %v %v", removed, err)
	}
	if live(h.owner) || !live(person) {
		t.Fatalf("owner=%v person=%v", live(h.owner), live(person))
	}
	if _, err := h.start(h.owner); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("a reset session started again: %v", err)
	}
}

// B-BR-BO-68: the second server has the same command and a read-only copy, so
// its refusal says where to run the reset. A standby gives the same SQLSTATE.
func TestSecondFactorResetOnAReadOnlyCopy(t *testing.T) {
	h := newFactor(t)
	h.enrol(h.owner)
	config := h.pool.Config()
	config.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if removed, err := NewStore(pool).ResetSecondFactor(t.Context(), "", "synthetic reason"); removed || !errors.Is(err, domain.ErrReadOnlyCopy) {
		t.Fatalf("removed=%v err=%v", removed, err)
	}
	if h.state("").State != app.SecondFactorActive || h.audits(auditFactorReset) != 0 {
		t.Fatal("the refused reset changed something")
	}
}

// B-BR-BO-65: whoever holds only a session cannot keep the person out of login
// by refusing codes at disable.
func TestSecondFactorDisableHasItsOwnCount(t *testing.T) {
	h := newFactor(t)
	ctx := context.Background()
	secret, _ := h.enrol(h.owner)
	var limited *domain.RateLimitedError
	for range domain.SecondFactorFailureLimit {
		if err := h.store.DisableSecondFactor(ctx, h.at(h.owner), wrongCode(h.code(secret))); !errors.Is(err, domain.ErrCodeRefused) {
			t.Fatalf("disable: %v", err)
		}
	}
	if err := h.store.DisableSecondFactor(ctx, h.at(h.owner), h.code(secret)); !errors.As(err, &limited) {
		t.Fatalf("disable past the limit: %v", err)
	}
	if _, ok, err := h.check("", h.code(secret)); !ok || err != nil {
		t.Fatalf("login after refused disables: ok=%v err=%v", ok, err)
	}
}

// B-BR-BO-61 and 65: a right code sent a second time is refused and is no
// guess, so one command after another does not lock the person.
func TestSecondFactorReplayIsNotCounted(t *testing.T) {
	h := newFactor(t)
	secret, _ := h.enrol(h.owner)
	used := h.code(secret)
	if _, ok, err := h.check("", used); !ok || err != nil {
		t.Fatalf("first: %v %v", ok, err)
	}
	for range 2 * domain.SecondFactorFailureLimit {
		if _, ok, err := h.check("", used); ok || err != nil {
			t.Fatalf("replay: ok=%v err=%v", ok, err)
		}
	}
	if h.audits(auditFactorRefused) != 0 || h.audits(auditFactorReplayed) != 1 {
		t.Fatalf("refused=%d replayed=%d", h.audits(auditFactorRefused), h.audits(auditFactorReplayed))
	}
	h.later(time.Minute)
	if _, ok, err := h.check("", h.code(secret)); !ok || err != nil {
		t.Fatalf("the next code: ok=%v err=%v", ok, err)
	}
}

// B-BR-BO-67: a right key with no code leaves a trace, once per address in 15
// minutes, and counts nothing.
func TestSecondFactorKeyWithoutCodeIsAudited(t *testing.T) {
	h := newFactor(t)
	_, key := h.member("Synthetic One", h.role("Synthetic reader", string(domain.AuditRead)))
	h.enrol(h.login(key))
	login := func(ip string) {
		t.Helper()
		_, err := h.store.Login(context.Background(), app.LoginInput{
			PresentedHash: domain.HashKey(key), IPHash: hashIP(ip), Now: h.now, MemberKey: true,
			Verify: func() (string, bool) { return "", false },
		})
		if !errors.Is(err, domain.ErrCodeRequired) {
			t.Fatalf("without code: %v", err)
		}
	}
	sessions := h.count("SELECT count(*) FROM admin_sessions")
	for range 20 {
		login("198.51.100.90")
	}
	login("198.51.100.91")
	if got := h.audits(auditFactorRequired); got != 2 {
		t.Fatalf("audit rows %d", got)
	}
	if h.count("SELECT count(*) FROM admin_sessions") != sessions || h.count("SELECT count(*) FROM admin_login_attempts WHERE failures > 0") != 0 {
		t.Fatal("a missing code opened a session or was counted")
	}
}
