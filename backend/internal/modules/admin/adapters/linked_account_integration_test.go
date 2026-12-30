//go:build integration

package adapters

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

// B-BR-CTB-15: a session names the app account of its person as it is now, and
// an unknown session is refused, never read as "no account".
func TestLinkedAccount_CTB15_OfTheSession(t *testing.T) {
	h := newTeam(t)
	ctx := context.Background()
	account, _ := newUUID()
	if _, err := h.pool.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES($1,'synthetic-linked','active')", account); err != nil {
		t.Fatal(err)
	}
	role := h.role("Curadoria", "contributors.manage")
	id, key := h.member("Ana", role)
	person := h.login(key)
	linked := func(session string) (got string, err error) {
		err = h.store.RunInTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			got, err = h.store.LinkedAccount(ctx, tx, session)
			return err
		})
		return got, err
	}
	for name, session := range map[string]string{"owner": h.owner.ID, "person without an account": person.ID} {
		if got, err := linked(session); got != "" || err != nil {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	if _, err := h.service.EditMember(ctx, h.own("link"), app.MemberInput{ID: id, Revision: h.find(id).Revision, Name: "Ana", RoleIDs: []string{role}, AccountID: account}); err != nil {
		t.Fatal(err)
	}
	if got, err := linked(person.ID); got != account || err != nil {
		t.Errorf("linked person: %q, %v", got, err)
	}
	unknown, _ := newUUID()
	for _, session := range []string{unknown, "", "x"} {
		if got, err := linked(session); got != "" || !errors.Is(err, domain.ErrUnauthorized) {
			t.Errorf("session %q: %q, %v", session, got, err)
		}
	}
}
