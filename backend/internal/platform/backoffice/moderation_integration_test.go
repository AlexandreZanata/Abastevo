//go:build integration

package backoffice

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	forumpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters"
)

const (
	station = "aaaaaaaa-0000-4000-8000-000000000001"
	author  = "aaaaaaaa-0000-4000-8000-0000000000e1"
	thing   = "bbbbbbbb-0000-4000-8000-0000000000%02d"
	reviews = "cccccccc-0000-4000-8000-0000000000%02d"
)

func target(n int) string { return fmt.Sprintf(thing, n) }
func caseID(n int) string { return fmt.Sprintf(reviews, n) }

// seed stores one reported item of every type with its open case.
func (p *panel) seed() []string {
	p.t.Helper()
	types := []string{"OBSERVATION", "DISPUTE", "CONTRIBUTOR", "EVIDENCE", "COMMENT", "STATION_CLAIM", "QUALITY_REPORT", "FORUM_POST", "FORUM_COMMENT", "COMMUNITY_ACCOUNT", "DRIVER_PHOTO", "CHARGING_OBSERVATION"}
	p.exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,'reported','active')`, author)
	p.exec(`INSERT INTO community_driver_aliases(alias,account_id) VALUES ('rrrr-2222-rrrr',$1)`, author)
	p.exec(`INSERT INTO directory_stations(id,display_name,address,municipality_code,state,status) VALUES ($1,'Posto Sintético','{}','5103403','MT','ACTIVE')`, station)
	p.exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,raw_price_text,condition_kind,qualifier_key,received_at,policy_version)
		VALUES ($1,'ref-synthetic','s1',$2,'ETHANOL','LITER',3990,'3,99','ANY','',now(),'community-v1')`, target(0), station)
	for n, state := range []string{"VALIDATING", "VALIDATED"} {
		p.exec(`INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,reason_codes,policy_version,occurred_at,actor_ref)
			VALUES (gen_random_uuid(),$1,$2,$3,'{synthetic}','community-v1',now(),'policy')`, target(0), n+1, state)
	}
	p.exec(`INSERT INTO community_disputes(id,target_observation_id,contributor_ref,client_submission_id,reason,detail,status,received_at,policy_version)
		VALUES ($1,$2,'ref-other','s2','PRICE_CHANGED','subiu','OPEN',now(),'community-v1')`, target(1), target(0))
	p.exec(`INSERT INTO feedback_comments(id,account_id,station_id,product,depth,text,revision,created_at,updated_at,visibility)
		VALUES ($1,$2,$3,'ETHANOL',0,'texto ofensivo',1,now(),now(),'flagged')`, target(4), author, station)
	p.exec(`INSERT INTO quality_reports(id,account_id,kind,station_id,fuel,occurred_on,symptom,body,sample_ref,revision,status,created_at,updated_at)
		VALUES ($1,$2,'EXPERIENCE',$3,'ETHANOL',current_date,'STARTING','o carro falhou','',1,'PENDING_REVIEW',now(),now())`, target(6), author, station)
	p.exec(`INSERT INTO community_driver_photos(id,account_id,state,digest) VALUES ($1,$2,'active',decode(repeat('ab',32),'hex'))`, target(10), author)
	p.exec(`INSERT INTO charging_observations(id,account_id,connector_code,condition,observed_day,note,price_milli_brl_per_kwh)
		VALUES ($1,$2,'CCS2','STANDARD',current_date,'ligue para mim',1890)`, target(11), author)
	for n, kind := range types {
		ref := target(n)
		switch kind {
		case "CONTRIBUTOR":
			ref = "ref-synthetic"
		case "COMMUNITY_ACCOUNT":
			ref = author
		}
		p.exec(`INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,detail,opened_at,policy_version)
			VALUES ($1,$2,$3,'OPEN',CASE WHEN $2='CONTRIBUTOR' THEN 'P1' ELSE 'P2' END,'SPAM','',now()-make_interval(mins=>$4),'moderation-v1')`, caseID(n), kind, ref, 60-n)
	}
	return types
}

func TestModeration_BO20_QueueAndReportedContent(t *testing.T) {
	p := newPanel(t, nil)
	types := p.seed()
	who := p.employee("Moderação", "", "moderation.read", "moderation.decide")

	var order []string
	cursor := ""
	for {
		page := p.call(who, "GET", query("/v1/admin/moderation/cases", "limit", "4", "cursor", cursor), nil, 200)
		for _, item := range page["items"].([]any) {
			order = append(order, item.(map[string]any)["target_type"].(string))
		}
		if cursor = page["next_cursor"].(string); cursor == "" {
			break
		}
	}
	want := append([]string{"CONTRIBUTOR"}, slices.DeleteFunc(slices.Clone(types), func(s string) bool { return s == "CONTRIBUTOR" })...)
	if !slices.Equal(order, want) {
		t.Fatalf("order %v, want %v", order, want)
	}
	only := p.call(who, "GET", query("/v1/admin/moderation/cases", "target_type", "COMMENT"), nil, 200)
	if len(only["items"].([]any)) != 1 || len(only["counts"].([]any)) != len(types) {
		t.Fatalf("filter %v", only)
	}
	p.refused(who, "GET", query("/v1/admin/moderation/cases", "target_type", "ORGANIZATION"), nil, 400, "admin.invalid")
	p.refused(who, "GET", query("/v1/admin/moderation/cases", "cursor", "forged"), nil, 400, "admin.invalid")

	for n, expect := range map[int]string{
		0: "3990", 1: "subiu", 2: "contributions", 4: "texto ofensivo", 6: "o carro falhou", 9: "rrrr-2222-rrrr", 10: "photo_alias", 11: `"state":"PENDING"`,
	} {
		got := p.send(who, "GET", "/v1/admin/moderation/cases/"+caseID(n), nil)
		if got.Code != 200 || !strings.Contains(got.Body.String(), expect) {
			t.Errorf("case %d (%s): %d %s", n, types[n], got.Code, got.Body)
		}
		// The screen never learns the account behind a comment or a report.
		if types[n] != "COMMUNITY_ACCOUNT" && strings.Contains(got.Body.String(), author) {
			t.Errorf("case %d names the account", n)
		}
	}
	// Nothing left to show is an answer, not a failure.
	for _, n := range []int{3, 5, 7, 8} {
		if got := p.call(who, "GET", "/v1/admin/moderation/cases/"+caseID(n), nil, 200); got["content"] != nil {
			t.Errorf("case %d: %v", n, got["content"])
		}
	}
	p.refused(who, "GET", "/v1/admin/moderation/cases/"+target(1), nil, 404, "admin.not-found")
}

// seedForum stores one post and one comment in this state, and no case.
func (p *panel) seedForum(post, comment, kind, state, visibility string) {
	p.t.Helper()
	body, alias, writer := "texto sintético", "Motorista", any(author)
	if state == "REMOVED" {
		body, alias, writer = "", "", nil
	}
	p.exec(`INSERT INTO forum_posts(id,kind,category,title,body_text,source_id,author_account_id,public_alias,publication_state,visibility,first_publication_seq,first_published_at)
		VALUES ($1,$2,'FUELS','Assunto sintético',$3,CASE WHEN $2='EDITORIAL' THEN '00000000-0000-0000-0000-000000000001'::uuid END,
			CASE WHEN $2='TOPIC' THEN $4::uuid END,$5,$6,$7,CASE WHEN $6='PUBLISHED' THEN 1 ELSE 0 END,CASE WHEN $6='PUBLISHED' THEN now() END)`,
		post, kind, body, writer, alias, state, visibility)
	if state == "DRAFT" {
		return
	}
	p.exec(`INSERT INTO forum_comments(id,post_id,author_account_id,public_alias,sequence,body_text,publication_state,visibility,published_at,create_operation_id)
		VALUES ($1,$2,$3,$4,1,$5,$6,$7,CASE WHEN $6='PUBLISHED' THEN now() END,gen_random_uuid())`,
		comment, post, writer, alias, body, state, visibility)
}

// openCase opens one case about this item.
func (p *panel) openCase(id, kind, ref, detail string) {
	p.t.Helper()
	p.exec(`INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,detail,opened_at,policy_version)
		VALUES ($1,$2,$3,'OPEN','P2','SPAM',$4,now(),'moderation-v1')`, id, kind, ref, detail)
}

func TestModeration_BO20_ForumContentShowsItsRealState(t *testing.T) {
	p := newPanel(t, nil)
	p.exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,'reported','active')`, author)
	for n, c := range []struct{ kind, state, visibility, want string }{
		{"TOPIC", "PENDING_REVIEW", "VISIBLE", "PENDING_REVIEW"},
		{"TOPIC", "PENDING_REVIEW", "HIDDEN", "HIDDEN"},
		{"TOPIC", "PUBLISHED", "VISIBLE", "PUBLISHED"},
		{"TOPIC", "PUBLISHED", "HIDDEN", "HIDDEN"},
		{"TOPIC", "REJECTED", "VISIBLE", "REJECTED"},
		{"TOPIC", "REJECTED", "HIDDEN", "REJECTED"},
		{"TOPIC", "REMOVED", "HIDDEN", "REMOVED"},
		{"EDITORIAL", "DRAFT", "VISIBLE", "DRAFT"},
	} {
		post, comment := target(20+2*n), target(21+2*n)
		p.seedForum(post, comment, c.kind, c.state, c.visibility)
		for i, item := range []struct{ kind, id string }{{"FORUM_POST", post}, {"FORUM_COMMENT", comment}} {
			if item.kind == "FORUM_COMMENT" && c.state == "DRAFT" {
				continue // A comment has no draft.
			}
			p.openCase(caseID(20+2*n+i), item.kind, item.id, "")
			got := p.call(p.owner, "GET", "/v1/admin/moderation/cases/"+caseID(20+2*n+i), nil, 200)
			if state := got["content"].(map[string]any)["state"]; state != c.want {
				t.Errorf("%s %s and %s shows %v, want %s", item.kind, c.state, c.visibility, state, c.want)
			}
		}
	}
}

func TestModeration_BO20_ForumReportsWithoutTheReporter(t *testing.T) {
	p := newPanel(t, nil)
	p.exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,'reported','active')`, author)
	post, comment := target(40), target(41)
	p.seedForum(post, comment, "TOPIC", "PUBLISHED", "VISIBLE")
	reporter := func(n int) string { return fmt.Sprintf("dddddddd-0000-4000-8000-0000000000%02d", n) }
	report := func(n int, kind, ref, reason, detail string) {
		p.exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,$2,'active') ON CONFLICT DO NOTHING`, reporter(n), fmt.Sprintf("reporter-%02d", n))
		p.exec(`INSERT INTO forum_reports(id,account_id,target_type,target_id,reason,detail,created_at)
			VALUES (gen_random_uuid(),$1,$2,$3,$4,$5,now()+make_interval(mins=>$6))`, reporter(n), kind, ref, reason, detail, n)
	}
	report(1, "FORUM_COMMENT", comment, "SPAM", "vende curso no comentário")
	report(2, "FORUM_COMMENT", comment, "DEFAMATION", "mente sobre o posto")
	for n := 1; n <= 6; n++ {
		report(n, "FORUM_POST", post, "ILLEGAL", fmt.Sprintf("relato %d", n))
	}
	report(7, "FORUM_POST", post, "OTHER", " ")
	p.openCase(caseID(40), "FORUM_POST", post, forumpg.ReportCaseDetail)
	p.openCase(caseID(41), "FORUM_COMMENT", comment, forumpg.ReportCaseDetail)
	p.openCase(caseID(42), "COMMUNITY_ACCOUNT", author, "another fixed text")

	read := func(n int) (map[string]any, map[string]any) {
		t.Helper()
		w := p.send(p.owner, "GET", "/v1/admin/moderation/cases/"+caseID(n), nil)
		if w.Code != 200 || strings.Contains(w.Body.String(), "dddddddd-") || strings.Contains(w.Body.String(), "reporter-") {
			t.Fatalf("case %d: %d %s", n, w.Code, w.Body)
		}
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got["case"].(map[string]any), got["content"].(map[string]any)["facts"].(map[string]any)
	}
	told := func(facts map[string]any) string {
		raw, _ := json.Marshal(facts["report_details"])
		return fmt.Sprintf("%v %s", facts["reports"], raw)
	}
	item, facts := read(41)
	if got, want := told(facts), `2 [{"detail":"mente sobre o posto","reason":"DEFAMATION"},{"detail":"vende curso no comentário","reason":"SPAM"}]`; got != want || facts["post_id"] != post {
		t.Errorf("comment: %s, want %s in %v", got, want, facts)
	}
	if item["detail"] != "" {
		t.Errorf("the fixed text is shown: %v", item["detail"])
	}
	// The newest five, and a blank one only counts.
	_, facts = read(40)
	if got, want := told(facts), `7 [{"detail":"relato 6","reason":"ILLEGAL"},{"detail":"relato 5","reason":"ILLEGAL"},{"detail":"relato 4","reason":"ILLEGAL"},{"detail":"relato 3","reason":"ILLEGAL"},{"detail":"relato 2","reason":"ILLEGAL"}]`; got != want {
		t.Errorf("post: %s, want %s", got, want)
	}
	if item, _ = read(42); item["detail"] != "another fixed text" {
		t.Errorf("another text is gone: %v", item["detail"])
	}
	for _, listed := range p.call(p.owner, "GET", "/v1/admin/moderation/cases", nil, 200)["items"].([]any) {
		item := listed.(map[string]any)
		if want := map[bool]string{true: "another fixed text"}[item["target_type"] == "COMMUNITY_ACCOUNT"]; item["detail"] != want {
			t.Errorf("%v in the queue: %v", item["target_type"], item["detail"])
		}
	}
	// Erasure clears the text and the answer follows at once.
	p.exec(`UPDATE forum_reports SET detail='' WHERE account_id=$1`, reporter(2))
	if _, facts = read(41); told(facts) != `2 [{"detail":"vende curso no comentário","reason":"SPAM"}]` {
		t.Errorf("after erasure: %s", told(facts))
	}
}

func TestModeration_BO21_BO22_DecisionsApplyTheirEffects(t *testing.T) {
	p := newPanel(t, nil)
	p.seed()
	who := p.employee("Moderação", "", "moderation.read", "moderation.decide")
	decide := func(n int, action string) map[string]any {
		return p.call(who, "POST", "/v1/admin/moderation/cases/"+caseID(n)+"/decide", map[string]any{"action": action, "reason": "conteúdo contra as regras"}, 200)
	}
	if got := decide(4, "INVALIDATE"); got["status"] != "RESOLVED" {
		t.Fatalf("%v", got)
	}
	decide(10, "INVALIDATE")
	decide(0, "REVIEW")
	decide(0, "INVALIDATE")
	decide(9, "DISMISS")
	state := p.scan(`SELECT concat_ws(' ',
		(SELECT visibility FROM feedback_comments WHERE id=$1),
		(SELECT state FROM community_driver_photos WHERE id=$2),
		(SELECT string_agg(kind,',' ORDER BY kind) FROM job_queue),
		(SELECT count(DISTINCT actor_id) FROM moderation_actions WHERE actor_id=$3),
		(SELECT count(*) FROM admin_audit_events WHERE action='admin.moderation.decide'),
		(SELECT to_state FROM community_observation_decisions WHERE observation_id=$4 ORDER BY sequence DESC LIMIT 1))`,
		target(4), target(10), "member:"+who.id, target(0))
	if state != "hidden retired community-consensus 1 5 REJECTED" {
		t.Fatalf("effects %q", state)
	}
	body := map[string]any{"action": "DISMISS", "reason": "segunda decisão"}
	p.refused(who, "POST", "/v1/admin/moderation/cases/"+caseID(4)+"/decide", body, 409, "moderation.closed")
	body["action"] = "INVALIDATE"
	p.refused(who, "POST", "/v1/admin/moderation/cases/"+caseID(5)+"/decide", body, 409, "moderation.action-refused")
	// A photo that its owner already replaced refuses, and nothing is recorded.
	p.exec(`INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,detail,opened_at,policy_version)
		VALUES ($1,'DRIVER_PHOTO',$2,'OPEN','P2','SPAM','',now(),'moderation-v1')`, caseID(50), target(10))
	p.refused(who, "POST", "/v1/admin/moderation/cases/"+caseID(50)+"/decide", body, 409, "moderation.target-state")
	body["action"] = "BLOCK"
	p.refused(who, "POST", "/v1/admin/moderation/cases/"+caseID(2)+"/decide", body, 400, "admin.invalid")
	body["action"], body["reason"] = "DISMISS", "curto"
	p.refused(who, "POST", "/v1/admin/moderation/cases/"+caseID(2)+"/decide", body, 400, "admin.invalid")
	// The history shows the person and the refused attempts left nothing.
	got := p.call(who, "GET", "/v1/admin/moderation/cases/"+caseID(0), nil, 200)
	history := got["history"].([]any)
	if len(history) != 2 || history[1].(map[string]any)["actor"] != "Moderação" || len(got["allowed"].([]any)) != 0 {
		t.Fatalf("%v", got)
	}
}

// B-BR-EV-13: the panel shows the withheld note and the three decisions of the
// runbook change what the public gets.
func TestModeration_EV13_ChargingNoteDecisions(t *testing.T) {
	p := newPanel(t, nil)
	p.seed()
	path := "/v1/admin/moderation/cases/" + caseID(11)
	got := p.call(p.owner, "GET", path, nil, 200)
	content := got["content"].(map[string]any)
	facts := content["facts"].(map[string]any)
	if content["body"] != "ligue para mim" || facts["price_milli_brl"] != 1890.0 || facts["reports"] != 0.0 ||
		!slices.Equal(got["allowed"].([]any), []any{"REVIEW", "INVALIDATE", "RESOLVE", "DISMISS"}) {
		t.Fatalf("%v", got)
	}
	state := func() string {
		return p.scan(`SELECT concat_ws(' ',note_approved_revision IS NOT DISTINCT FROM revision,hidden_at IS NOT NULL) FROM charging_observations WHERE id=$1`, target(11))
	}
	for _, step := range []struct{ action, state, shown string }{{"DISMISS", "t f", "PUBLIC"}, {"RESOLVE", "f f", "PENDING"}, {"INVALIDATE", "f t", "HIDDEN"}} {
		p.exec(`DELETE FROM moderation_actions WHERE case_id=$1`, caseID(11))
		p.exec(`UPDATE moderation_cases SET status='OPEN' WHERE id=$1`, caseID(11))
		p.call(p.owner, "POST", path+"/decide", map[string]any{"action": step.action, "reason": "texto lido e decidido"}, 200)
		if got := state(); got != step.state {
			t.Errorf("%s: %q, want %q", step.action, got, step.state)
		}
		if shown := p.call(p.owner, "GET", path, nil, 200)["content"].(map[string]any)["state"]; shown != step.shown {
			t.Errorf("%s shows %v, want %s", step.action, shown, step.shown)
		}
	}
	// The account left with its rows: hiding refuses, closing works.
	p.exec(`DELETE FROM moderation_actions WHERE case_id=$1`, caseID(11))
	p.exec(`UPDATE moderation_cases SET status='OPEN' WHERE id=$1`, caseID(11))
	p.exec(`DELETE FROM charging_observations WHERE id=$1`, target(11))
	p.refused(p.owner, "POST", path+"/decide", map[string]any{"action": "INVALIDATE", "reason": "texto lido e decidido"}, 409, "moderation.target-state")
	p.call(p.owner, "POST", path+"/decide", map[string]any{"action": "RESOLVE", "reason": "conteúdo não existe mais"}, 200)
}

func TestModeration_BO22_DismissLiftsOnlyTheFlag(t *testing.T) {
	p := newPanel(t, nil)
	p.seed()
	dismiss := func() {
		p.call(p.owner, "POST", "/v1/admin/moderation/cases/"+caseID(4)+"/decide", map[string]any{"action": "DISMISS", "reason": "nada contra as regras"}, 200)
	}
	dismiss()
	if got := p.scan(`SELECT visibility FROM feedback_comments WHERE id=$1`, target(4)); got != "visible" {
		t.Fatalf("flag kept: %s", got)
	}
	p.exec(`UPDATE feedback_comments SET visibility='hidden' WHERE id=$1`, target(4))
	p.exec(`DELETE FROM moderation_actions WHERE case_id=$1`, caseID(4))
	p.exec(`UPDATE moderation_cases SET status='OPEN' WHERE id=$1`, caseID(4))
	dismiss()
	if got := p.scan(`SELECT visibility FROM feedback_comments WHERE id=$1`, target(4)); got != "hidden" {
		t.Fatalf("a refused report showed a hidden comment: %s", got)
	}
}

func TestModeration_BO04_BO21_EachPowerOpensOnlyItsPart(t *testing.T) {
	p := newPanel(t, nil)
	p.seed()
	reader := p.employee("Leitura", "", "moderation.read")
	blocker := p.employee("Bloqueio", "", "moderation.read", "moderation.block")
	stranger := p.employee("Uso", "", "usage.read")
	list, one := "/v1/admin/moderation/cases", "/v1/admin/moderation/cases/"+caseID(2)
	decision := map[string]any{"action": "RESOLVE", "reason": "motivo de teste"}
	p.refused(stranger, "GET", list, nil, 403, "admin.forbidden")
	p.refused(stranger, "GET", one, nil, 403, "admin.forbidden")
	p.refused(reader, "POST", one+"/decide", decision, 403, "admin.forbidden")
	p.refused(reader, "POST", one+"/block", map[string]any{"reason": "motivo de teste"}, 403, "admin.forbidden")
	p.refused(blocker, "POST", one+"/decide", decision, 403, "admin.forbidden")
	p.refused(person{}, "GET", list, nil, 401, "admin.denied")
	if got := p.call(reader, "GET", one, nil, 200); len(got["allowed"].([]any)) != 0 {
		t.Fatalf("reader sees actions: %v", got["allowed"])
	}
	if got := p.call(blocker, "GET", one, nil, 200); !slices.Equal(got["allowed"].([]any), []any{"BLOCK"}) {
		t.Fatalf("blocker sees %v", got["allowed"])
	}
	p.call(blocker, "POST", one+"/block", map[string]any{"reason": "abuso repetido"}, 200)
	if got := p.scan(`SELECT concat_ws(' ',(SELECT tier FROM trust_decisions WHERE contributor_ref='ref-synthetic'),(SELECT kind FROM job_queue))`); got != "BLOCKED trust-affected-recompute" {
		t.Fatalf("block effects %q", got)
	}
	// The start screen counts only what each person may handle.
	if got := p.call(stranger, "GET", "/v1/admin/overview", nil, 200); len(got["items"].([]any)) != 0 {
		t.Fatalf("stranger sees %v", got)
	}
	items := p.call(reader, "GET", "/v1/admin/overview", nil, 200)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["count"] != 11.0 {
		t.Fatalf("reader sees %v", items)
	}
}

func TestModeration_BO23_OneOfTwoDecisionsWins(t *testing.T) {
	p := newPanel(t, nil)
	p.seed()
	var wait sync.WaitGroup
	codes := make([]int, 6)
	for i := range codes {
		wait.Go(func() {
			action := []string{"INVALIDATE", "DISMISS"}[i%2]
			codes[i] = p.send(p.owner, "POST", "/v1/admin/moderation/cases/"+caseID(4)+"/decide", map[string]any{"action": action, "reason": "decisão concorrente"}).Code
		})
	}
	wait.Wait()
	slices.Sort(codes)
	if codes[0] != 200 || codes[1] != 409 || codes[5] != 409 {
		t.Fatalf("codes %v", codes)
	}
	if got := p.scan(`SELECT concat_ws(' ',(SELECT count(*) FROM moderation_actions),(SELECT count(*) FROM admin_audit_events WHERE action='admin.moderation.decide'))`); got != "1 1" {
		t.Fatalf("records %q", got)
	}
}
