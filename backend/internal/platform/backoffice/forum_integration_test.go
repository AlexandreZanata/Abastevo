//go:build integration

package backoffice

import (
	"testing"

	"github.com/go-chi/chi/v5"

	forumpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters"
	forumhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters/http"
	forumapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
	forumdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// mountForum serves the editorial routes as the API composes them.
func (p *panel) mountForum() {
	p.t.Helper()
	config := forumdomain.DefaultConfig()
	config.AdminEnabled = true
	store := forumpg.NewStore(p.suite.Pool)
	handler := forumhttp.NewAdminHandler(&forumapp.AdminService{
		Store: store, Comments: store, Runner: p.suite.Admin.Service.Store, Config: config, NewID: jobs.NewUUIDv4,
	}, p.suite.Admin)
	p.router.Group(func(r chi.Router) {
		r.Use(p.suite.Admin.AdminMiddleware()...)
		handler.RegisterRoutes(r)
	})
}

// B-BR-FOR-13: the text that a person wrote stays only in its own row, where a
// removal or an erasure clears it.
func TestForumCommands_FOR13_KeepNoCommentOrTopicText(t *testing.T) {
	p := newPanel(t, nil)
	p.mountForum()
	p.exec(`INSERT INTO accounts(id,alias,status) VALUES ($1,'reported','active')`, author)
	topic, waiting, comment := target(60), target(61), target(62)
	p.seedForum(topic, target(63), "TOPIC", "PUBLISHED", "VISIBLE")
	p.seedForum(waiting, comment, "TOPIC", "PENDING_REVIEW", "VISIBLE")
	p.exec(`UPDATE forum_posts SET title='assunto-pessoal',body_text='frase-do-topico' WHERE id=$1`, topic)
	p.exec(`UPDATE forum_comments SET body_text='frase-do-comentario' WHERE id=$1`, comment)
	const reason = "revisado pela equipe"
	steps := []struct {
		key, path string
		body      map[string]any
		text      string
	}{
		{"77777777-0000-4777-8777-000000000001", "/v1/admin/forum/posts/" + topic + "/hide", map[string]any{"reason": reason}, "frase-do-topico"},
		{"77777777-0000-4777-8777-000000000002", "/v1/admin/forum/comments/" + comment + "/publish", map[string]any{"expected_revision": 1, "reason": reason}, "frase-do-comentario"},
	}
	decided := func(got map[string]any) [3]any {
		if got["ID"] != nil {
			return [3]any{got["Revision"], got["PublicationState"], got["Visibility"]}
		}
		return [3]any{got["revision"], got["publication_state"], got["visibility"]}
	}
	text := func(got map[string]any) any {
		if got["ID"] != nil {
			return got["BodyText"]
		}
		return got["body_text"]
	}
	want := [][3]any{{2.0, "PUBLISHED", "HIDDEN"}, {2.0, "PUBLISHED", "VISIBLE"}}
	for i, step := range steps {
		p.key = step.key
		first := p.call(p.owner, "POST", step.path, step.body, 200)
		if text(first) != step.text || decided(first) != want[i] {
			t.Errorf("%s answers %v", step.path, first)
		}
	}
	p.key = ""
	if got := p.scan(`SELECT concat_ws(' ',
		(SELECT count(*) FROM admin_idempotency WHERE convert_from(response_body,'UTF8') ~ ('frase-do-|assunto-pessoal|Motorista|' || $1)),
		(SELECT count(*) FROM admin_idempotency WHERE action LIKE 'admin.forum.%' AND response_body IS NOT NULL),
		(SELECT count(*) FROM admin_audit_events WHERE target_type LIKE 'forum%' AND concat(before,after) ~ ('frase-do-|assunto-pessoal|Motorista|' || $1)),
		(SELECT count(*) FROM admin_audit_events WHERE target_type LIKE 'forum%'))`, author); got != "0 2 0 2" {
		t.Errorf("kept texts, results, audited texts, audit rows: %s, want 0 2 0 2", got)
	}

	// The author leaves before the repeated commands: same decision, no text.
	p.exec(`UPDATE forum_posts SET title='x',body_text='',publication_state='REMOVED',visibility='HIDDEN',revision=7,author_account_id=NULL,public_alias=NULL WHERE id=$1`, topic)
	p.exec(`UPDATE forum_comments SET body_text='',publication_state='REMOVED',visibility='HIDDEN',revision=7,author_account_id=NULL,public_alias='' WHERE id=$1`, comment)
	for i, step := range steps {
		p.key = step.key
		again := p.call(p.owner, "POST", step.path, step.body, 200)
		if text(again) != "" || decided(again) != want[i] {
			t.Errorf("repeated %s answers %v", step.path, again)
		}
	}
	// The key still belongs to that command only.
	p.refused(p.owner, "POST", steps[0].path, map[string]any{"reason": "outro motivo qualquer"}, 409, "admin.conflict")
}
