package e2e

import (
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

// emailAccount signs up with an e-mail code, loses the key and recovers the
// account with another code.
func emailAccount(t T, target *Target) {
	provider := target.Stack.Provider
	c := NewClient(t, target)
	address := "driver-" + hex.EncodeToString(randomBytes(t, 6)) + "@test.invalid"
	ask := func(address, purpose string) {
		t.Helper()
		c.Post("/v1/accounts/email/codes", Body{"email": address, "purpose": purpose, "locale": "pt-BR"}).Want(http.StatusAccepted).Is("status", "sent")
	}
	ask(address, "signup")
	code := provider.Code(t, address, 1)
	ask(address, "signup") // within a minute: the same answer, and no second message
	if sent := len(provider.Mail(address)); sent != 1 {
		t.Errorf("%d messages within one minute", sent)
	}

	wrong := "000000"
	if code == wrong {
		wrong = "000001"
	}
	signUp := Body{"name": "Motorista Ensaio", "email": address, "code": code}
	c.Post("/v1/accounts/keys/signup", signUp.With(Body{"code": wrong})).Refused(http.StatusUnauthorized, "account.code-unknown")
	created := c.Post("/v1/accounts/keys/signup", signUp).Want(http.StatusCreated).Is("created", true, "account.public_name", "Motorista Ensaio")
	c.Post("/v1/accounts/keys/signup", signUp).Refused(http.StatusUnauthorized, "account.code-consumed")

	first := &Account{Client: c, Key: created.Text("account_key")}
	first.adopt(created)
	first.Post("/v1/accounts/profile", first.Session()).Want(http.StatusOK).Is("account_id", first.ID, "public_name", "Motorista Ensaio",
		"profile_complete", true, "recovery_email_hint", "d***@test.invalid", "has_account_key", true)
	phone := &Account{Client: NewClient(t, target), Key: first.Key}
	phone.SignIn("")
	if phone.ID != first.ID {
		t.Errorf("the key opened account %s, want %s", phone.ID, first.ID)
	}

	// An address without an account gets the same public answer, and its owner
	// learns only with the code that there is nothing to recover.
	stranger := "nobody-" + hex.EncodeToString(randomBytes(t, 6)) + "@test.invalid"
	ask(stranger, "recovery")
	c.Post("/v1/accounts/recovery", Body{"email": stranger, "code": provider.Code(t, stranger, 1)}).Refused(http.StatusNotFound, "account.recovery-no-account")

	ask(address, "recovery")
	proof := Body{"email": address, "code": provider.Code(t, address, 2)}
	recovered := c.Post("/v1/accounts/recovery", proof).Want(http.StatusOK).Is("account.account_id", first.ID, "sessions_revoked", true)
	c.Post("/v1/accounts/recovery", proof).Refused(http.StatusUnauthorized, "account.code-consumed")
	for _, old := range []*Account{first, phone} {
		old.Post("/v1/accounts/profile", old.Session()).Refused(http.StatusUnauthorized, "account.session-revoked")
	}
	c.Post("/v1/accounts/keys/login", Body{"account_key": first.Key}).Refused(http.StatusUnauthorized, "account.key-invalid")
	again := &Account{Client: c, Key: recovered.Text("account_key")}
	again.SignIn("")
	again.Post("/v1/accounts/profile", again.Session()).Want(http.StatusOK).Is("account_id", first.ID, "public_name", "Motorista Ensaio")
}

// keyAccount is an account without e-mail: its sessions rotate, a phone joins
// it with the real key ceremony, and the deletion ends everything.
func keyAccount(t T, target *Target) {
	a := NewAccount(t, target, "")
	old := *a
	rotated := a.Post("/v1/accounts/sessions/refresh", Body{"family_id": a.Family, "refresh_token": a.Refresh}).Want(http.StatusOK).Is("session.family_id", a.Family, "session.account_id", a.ID)
	a.Access, a.Refresh = rotated.Text("session.access_token"), rotated.Text("session.refresh_token")
	a.Post("/v1/accounts/profile", a.Session()).Want(http.StatusOK).Is("account_id", a.ID, "has_account_key", true, "recovery_email_hint", nil)
	// A rotated token that comes back was copied: the whole family ends.
	a.Post("/v1/accounts/sessions/refresh", Body{"family_id": old.Family, "refresh_token": old.Refresh}).Refused(http.StatusUnauthorized, "account.session-reuse-revoked")
	a.Post("/v1/accounts/profile", a.Session()).Refused(http.StatusUnauthorized, "account.session-revoked")
	a.SignIn("")

	phone, thief, stranger := NewDevice(t, target), NewDevice(t, target), NewAccount(t, target, "")
	bind := func(account *Account, contributor, proof string) Answer {
		t.Helper()
		return account.Post("/v1/accounts/bindings/bind", account.Session().With(Body{"contributor_id": contributor, "proof": proof}))
	}
	soon := time.Now().Unix() + 240
	for what, proof := range map[string]string{
		"another phone":     thief.BindProof(a.ID, soon),
		"another account":   phone.BindProof(stranger.ID, soon),
		"an expired proof":  phone.BindProof(a.ID, time.Now().Unix()-1),
		"a long-lived one":  phone.BindProof(a.ID, time.Now().Unix()+3600),
		"another signature": strings.Join(append(strings.Split(phone.BindProof(a.ID, soon), ".")[:2], strings.Split(thief.BindProof(a.ID, soon), ".")[2]), "."),
	} {
		if answer := bind(a, phone.Contributor, proof); answer.Status != http.StatusUnauthorized {
			t.Errorf("%s joined the account: %d %s", what, answer.Status, answer.Raw)
		}
	}
	a.Post("/v1/accounts/bindings/list", a.Session()).Want(http.StatusOK).Is("bindings", []any{})
	a.Bind(phone).Want(http.StatusOK).Is("binding.contributor_id", phone.Contributor, "binding.key_fingerprint", phone.Fingerprint)
	a.Bind(phone).Want(http.StatusOK)
	if joined := a.Post("/v1/accounts/bindings/list", a.Session()).Want(http.StatusOK).Is("bindings.0.contributor_id", phone.Contributor); joined.Size("bindings") != 1 {
		t.Errorf("one phone, %d bindings", joined.Size("bindings"))
	}
	bind(stranger, phone.Contributor, phone.BindProof(stranger.ID, soon)).Refused(http.StatusForbidden, "account.binding-cross-account-refused")

	a.Post("/v1/accounts/bindings/unbind", a.Session().With(Body{"contributor_id": phone.Contributor})).Want(http.StatusOK)
	a.Post("/v1/accounts/bindings/list", a.Session()).Want(http.StatusOK).Is("bindings", []any{})
	a.Bind(phone).Want(http.StatusOK)

	a.Post("/v1/accounts/deletion", a.Session()).Want(http.StatusOK).Is("status", "deleted")
	a.Post("/v1/accounts/profile", a.Session()).Refused(http.StatusGone, "account.account-deleted")
	a.Post("/v1/accounts/keys/login", Body{"account_key": a.Key}).Refused(http.StatusUnauthorized, "account.key-invalid")
	stranger.Post("/v1/accounts/profile", stranger.Session()).Want(http.StatusOK).Is("account_id", stranger.ID)
}
