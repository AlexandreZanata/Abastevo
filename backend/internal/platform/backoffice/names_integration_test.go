//go:build integration

package backoffice

import (
	"strings"
	"sync"
	"testing"

	feedback "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/feedback"
)

const (
	namedAccount = "5a000000-0000-4000-8000-000000000001"
	otherAccount = "5a000000-0000-4000-8000-000000000002"
	namedStation = "5a000000-0000-4000-8000-000000000003"
	namedComment = "5a000000-0000-4000-8000-000000000004"
	removedName  = "Synthetic Rude Name"
)

func resetPath(account string) string {
	return "/v1/admin/accounts/" + account + "/public-name/reset"
}

// seedNames stores two accounts with the same name, one station comment and
// four forum topics: two signed with the name, one with another signature and
// one of the other account.
func (p *panel) seedNames() {
	p.exec(`INSERT INTO accounts(id,alias,status,display_name) VALUES ($1,'aaaa-1111-aaaa','active',$3),($2,'bbbb-2222-bbbb','active',$3)`,
		namedAccount, otherAccount, removedName)
	p.exec(`INSERT INTO directory_stations(id,display_name,address,municipality_code,state,status) VALUES ($1,'Posto Sintético','{}','5103403','MT','ACTIVE')`, namedStation)
	p.exec(`INSERT INTO feedback_comments(id,account_id,station_id,product,depth,text,revision,created_at,updated_at,visibility)
		VALUES ($1,$2,$3,'GASOLINE',0,'comentário sintético',1,now(),now(),'visible')`, namedComment, namedAccount, namedStation)
	topic := func(account, signature, title string) {
		p.exec(`INSERT INTO forum_posts(id,kind,category,title,excerpt,body_text,author_account_id,public_alias,local_created_at,local_updated_at,publication_state,visibility,revision,comments_enabled)
			VALUES (gen_random_uuid(),'TOPIC','FUELS',$3,'','texto sintético',$1,$2,now(),now(),'PENDING_REVIEW','VISIBLE',1,true)`, account, signature, title)
	}
	topic(namedAccount, removedName, "same")
	topic(namedAccount, "synthetic  RUDE name", "other-spelling")
	topic(namedAccount, "Another Signature", "another")
	topic(otherAccount, removedName, "foreign")
}

func (p *panel) signature(title string) string {
	return p.scan(`SELECT public_alias || ' ' || revision::text FROM forum_posts WHERE title=$1`, title)
}

func (p *panel) name(account string) string {
	return p.scan(`SELECT COALESCE(display_name,'') FROM accounts WHERE id=$1`, account)
}

func (p *panel) resets() string {
	return p.scan(`SELECT count(*)::text FROM admin_audit_events WHERE action='admin.account.public-name-reset'`)
}

func TestPublicName_BO45_BO47_ResetFallsBackToTheAliasEverywhere(t *testing.T) {
	p := newPanel(t, nil)
	p.seedNames()
	moderator := p.employee("Nomes", "", "accounts.read", "accounts.names")

	p.key = "5a000000-0000-4000-8000-0000000000aa"
	body := map[string]any{"reason": "synthetic offensive name"}
	first := p.call(moderator, "POST", resetPath(namedAccount), body, 200)
	if len(first) != 2 || first["account_id"] != namedAccount || first["alias"] != "aaaa-1111-aaaa" {
		t.Fatalf("answer %v", first)
	}
	if got := p.name(namedAccount); got != "" {
		t.Fatalf("name kept: %q", got)
	}
	var id = uid(namedComment)
	view, err := feedback.New(p.suite.Pool).GetCommentView(t.Context(), id)
	if err != nil || view.Alias != "aaaa-1111-aaaa" {
		t.Fatalf("public comment line %q, %v", view.Alias, err)
	}
	for title, want := range map[string]string{
		"same": "aaaa-1111-aaaa 2", "other-spelling": "aaaa-1111-aaaa 2",
		"another": "Another Signature 1", "foreign": removedName + " 1",
	} {
		if got := p.signature(title); got != want {
			t.Errorf("topic %s signed %q, want %q", title, got, want)
		}
	}
	if got := p.name(otherAccount); got != removedName {
		t.Fatalf("another account lost its name: %q", got)
	}

	// The removed name is not copied into the append-only records (BO-47).
	records := p.scan(`SELECT COALESCE(string_agg(to_jsonb(a)::text,''),'') FROM admin_audit_events a`) +
		p.scan(`SELECT COALESCE(string_agg(convert_from(response_body,'UTF8'),''),'') FROM admin_idempotency WHERE action='admin.account.public-name-reset'`)
	if strings.Contains(strings.ToLower(records), "rude") {
		t.Fatalf("records repeat the removed name: %s", records)
	}
	if got := p.scan(`SELECT target_type || ' ' || target_id || ' ' || reason || ' ' || (before->>'had_public_name')
		FROM admin_audit_events WHERE action='admin.account.public-name-reset'`); got != "account "+namedAccount+" synthetic offensive name true" {
		t.Fatalf("audit %q", got)
	}

	// The same command answers again without a second effect (BO-48).
	p.exec(`UPDATE accounts SET display_name='Fresh Name' WHERE id=$1`, namedAccount)
	if again := p.call(moderator, "POST", resetPath(namedAccount), body, 200); again["alias"] != first["alias"] {
		t.Fatalf("replay %v", again)
	}
	if p.name(namedAccount) != "Fresh Name" || p.resets() != "1" {
		t.Fatal("a replay changed something")
	}
	p.refused(moderator, "POST", resetPath(namedAccount), map[string]any{"reason": "another synthetic reason"}, 409, "admin.conflict")
}

func TestPublicName_BO48_Refusals(t *testing.T) {
	p := newPanel(t, nil)
	p.seedNames()
	body := map[string]any{"reason": "synthetic offensive name"}

	reader := p.employee("Leitura", "", "accounts.read", "accounts.benefits", "accounts.badges", "moderation.decide", "moderation.block")
	p.refused(reader, "POST", resetPath(namedAccount), body, 403, "admin.forbidden")
	p.refused(person{}, "POST", resetPath(namedAccount), body, 401, "admin.denied")
	p.refused(p.owner, "POST", resetPath("5a000000-0000-4000-8000-0000000000ff"), body, 404, "admin.not-found")
	p.refused(p.owner, "POST", resetPath("not-a-uuid"), body, 400, "admin.invalid")
	p.refused(p.owner, "POST", resetPath(namedAccount), map[string]any{"reason": "short"}, 400, "admin.invalid")
	p.refused(p.owner, "POST", resetPath(namedAccount), map[string]any{"reason": "synthetic reason", "name": "x"}, 400, "admin.invalid")
	forged := p.owner
	forged.csrf = "forged"
	p.refused(forged, "POST", resetPath(namedAccount), body, 403, "admin.csrf")

	p.exec(`UPDATE accounts SET status='deleted' WHERE id=$1`, otherAccount)
	p.refused(p.owner, "POST", resetPath(otherAccount), body, 409, "account.no-public-name")
	if p.name(namedAccount) != removedName || p.resets() != "0" {
		t.Fatal("a refusal changed something")
	}
	// A suspended account still shows its lines, so its name can be reset.
	p.exec(`UPDATE accounts SET status='suspended' WHERE id=$1`, namedAccount)
	p.call(p.owner, "POST", resetPath(namedAccount), body, 200)
	p.refused(p.owner, "POST", resetPath(namedAccount), body, 409, "account.no-public-name")
	if p.resets() != "1" {
		t.Fatalf("audit rows %s", p.resets())
	}
}

// A person whose role was withdrawn cannot use the session that had it.
func TestPublicName_BO03_WithdrawnPersonIsRefused(t *testing.T) {
	p := newPanel(t, nil)
	p.seedNames()
	moderator := p.employee("Nomes", "", "accounts.names")
	p.call(p.owner, "POST", "/v1/admin/team/members/"+moderator.id+"/suspend", map[string]any{"reason": "synthetic reason"}, 204)
	p.refused(moderator, "POST", resetPath(namedAccount), map[string]any{"reason": "synthetic offensive name"}, 401, "admin.denied")
	if p.name(namedAccount) != removedName {
		t.Fatal("name removed")
	}
}

func TestPublicName_BO48_NameForumAndAuditCommitTogether(t *testing.T) {
	p := newPanel(t, nil)
	p.seedNames()
	p.exec(`CREATE FUNCTION refuse_name_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.action='admin.account.public-name-reset' THEN RAISE EXCEPTION 'synthetic'; END IF; RETURN NEW; END $$`)
	p.exec(`CREATE TRIGGER refuse_name_audit BEFORE INSERT ON admin_audit_events FOR EACH ROW EXECUTE FUNCTION refuse_name_audit()`)
	body := map[string]any{"reason": "synthetic offensive name"}
	p.refused(p.owner, "POST", resetPath(namedAccount), body, 503, "admin.unavailable")
	if p.name(namedAccount) != removedName || p.signature("same") != removedName+" 1" {
		t.Fatal("a failed audit left a change behind")
	}
}

func TestPublicName_BO48_ConcurrentResetsChangeOnce(t *testing.T) {
	p := newPanel(t, nil)
	p.seedNames()
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			codes[i] = p.send(p.owner, "POST", resetPath(namedAccount), map[string]any{"reason": "synthetic offensive name"}).Code
		})
	}
	wg.Wait()
	if codes[0]+codes[1] != 200+409 || p.resets() != "1" {
		t.Fatalf("codes %v, audit rows %s", codes, p.resets())
	}
}

// An account made by username sign-up has that login as its alias. The reset
// never puts it on a forum topic: the topic keeps no signature (B-BR-BO-45).
func TestPublicName_BO45_ResetNeverSignsTopicsWithAChosenLogin(t *testing.T) {
	p := newPanel(t, nil)
	p.seedNames()
	p.exec(`UPDATE accounts SET alias='syntheticlogin84' WHERE id=$1`, namedAccount)
	p.call(p.owner, "POST", resetPath(namedAccount), map[string]any{"reason": "synthetic offensive name"}, 200)
	for _, title := range []string{"same", "other-spelling"} {
		if got := p.scan(`SELECT COALESCE(public_alias,'(none)') || ' ' || revision::text FROM forum_posts WHERE title=$1`, title); got != "(none) 2" {
			t.Errorf("topic %s signed %q", title, got)
		}
	}
	if got := p.signature("another"); got != "Another Signature 1" {
		t.Errorf("another signature changed: %q", got)
	}
}

// The audit cannot be cleared, so a reason that repeats the name is refused
// before anything changes (B-BR-BO-47).
func TestPublicName_BO47_ReasonCannotKeepTheName(t *testing.T) {
	p := newPanel(t, nil)
	p.seedNames()
	p.key = "5a000000-0000-4000-8000-0000000000bb"
	quoted := map[string]any{"reason": "offensive: synthetic  RUDE name"}
	p.refused(p.owner, "POST", resetPath(namedAccount), quoted, 400, "account.reason-repeats-name")
	if w := p.send(p.owner, "POST", resetPath(namedAccount), quoted); strings.Contains(strings.ToLower(w.Body.String()), "rude") {
		t.Errorf("the refusal repeats the name: %s", w.Body)
	}
	if got := p.name(namedAccount); got != removedName {
		t.Errorf("name %q after a refusal", got)
	}
	for title, want := range map[string]string{"same": removedName + " 1", "other-spelling": "synthetic  RUDE name 1"} {
		if got := p.signature(title); got != want {
			t.Errorf("topic %s signed %q after a refusal", title, got)
		}
	}
	if kept := p.scan(`SELECT concat_ws(' ',(SELECT count(*) FROM admin_idempotency WHERE action='admin.account.public-name-reset'),
		(SELECT count(*) FROM admin_audit_events WHERE lower(admin_audit_events::text) LIKE '%rude%'))`); p.resets() != "0" || kept != "0 0" {
		t.Errorf("%s audit rows, stored commands and texts %s after a refusal", p.resets(), kept)
	}
	// The refusal leaves the key free: the same command goes on with other words.
	p.call(p.owner, "POST", resetPath(namedAccount), map[string]any{"reason": "synthetic offensive name"}, 200)
	if p.name(namedAccount) != "" || p.resets() != "1" {
		t.Error("the reworded reason did not reset the name")
	}
}
