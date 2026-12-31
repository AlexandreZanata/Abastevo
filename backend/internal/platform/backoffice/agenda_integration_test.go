//go:build integration

package backoffice

import (
	"testing"
)

// The start screen counts the scheduled posts that need a person (B-BR-FOR-20)
// and shows the count only to who can open the agenda.
func TestOverviewCountsTheAgendaThatNeedsAPerson(t *testing.T) {
	p := newPanel(t, nil)
	reader := p.employee("Leitura", "", "forum.read")
	stranger := p.employee("Uso", "", "usage.read")
	count := func(who person) any {
		for _, item := range p.call(who, "GET", "/v1/admin/overview", nil, 200)["items"].([]any) {
			if item := item.(map[string]any); item["area"] == "forum-agenda" {
				return item["count"]
			}
		}
		return nil
	}
	if got := count(reader); got != nil && got != 0.0 {
		t.Fatalf("an empty agenda counts %v", got)
	}
	p.exec(`INSERT INTO forum_posts(id,kind,category,title,source_id,revision)
		SELECT ('00000000-0000-4000-8000-00000000010'||n)::uuid,'EDITORIAL','FUELS','Post '||n,'00000000-0000-0000-0000-000000000001',2 FROM generate_series(1,5) n`)
	p.exec(`INSERT INTO forum_post_schedules(post_id,publish_at,approved_revision,format,state,failure_code,admin_audit_ref,created_at,updated_at)
		SELECT ('00000000-0000-4000-8000-00000000010'||n)::uuid, now()+delay::interval, approved, 'NEWS', state, code, 'audit', now(), now()
		FROM (VALUES (1,'1 day',2,'SCHEDULED',NULL),        -- waits as approved
		             (2,'-1 minute',2,'SCHEDULED',NULL),    -- the worker is about to take it
		             (3,'-10 minutes',2,'SCHEDULED',NULL),  -- late
		             (4,'1 day',1,'SCHEDULED',NULL),        -- edited after the approval
		             (5,'-1 day',2,'FAILED','missing-rights')) v(n,delay,approved,state,code)`)
	if got := count(reader); got != 3.0 {
		t.Fatalf("the reader of the agenda sees %v, want 3", got)
	}
	if got := count(stranger); got != nil {
		t.Fatalf("a person without the agenda sees %v", got)
	}
}

// B-BR-BO-100: a topic that a person sent waits for whoever may publish or
// reject it, and only while a reader could still see it.
func TestOverviewCountsTheTopicsThatWaitForReview(t *testing.T) {
	p := newPanel(t, nil)
	publisher := p.employee("Publicação", "", "forum.publish")
	reader := p.employee("Leitura", "", "forum.read", "forum.comments")
	count := func(who person) any {
		for _, item := range p.call(who, "GET", "/v1/admin/overview", nil, 200)["items"].([]any) {
			if item := item.(map[string]any); item["area"] == "forum-topics" {
				return item["count"]
			}
		}
		return nil
	}
	if got := count(publisher); got != 0.0 {
		t.Fatalf("an empty queue counts %v", got)
	}
	p.exec(`INSERT INTO accounts(id,alias,status) VALUES ('00000000-0000-4000-8000-000000000201','synthetic-author','active')`)
	p.exec(`INSERT INTO forum_posts(id,kind,category,title,author_account_id,publication_state,visibility,first_published_at,first_publication_seq)
		SELECT ('00000000-0000-4000-8000-00000000020'||n)::uuid,'TOPIC','FUELS','Topic '||n,'00000000-0000-4000-8000-000000000201',
			state, seen, CASE state WHEN 'PUBLISHED' THEN now() END, CASE state WHEN 'PUBLISHED' THEN 900000+n ELSE 0 END
		FROM (VALUES (1,'PENDING_REVIEW','VISIBLE'), (2,'PENDING_REVIEW','VISIBLE'), (3,'PENDING_REVIEW','HIDDEN'),
		             (4,'PUBLISHED','VISIBLE'), (5,'REJECTED','VISIBLE')) v(n,state,seen)`)
	p.exec(`INSERT INTO forum_posts(id,kind,category,title,source_id,publication_state)
		VALUES ('00000000-0000-4000-8000-000000000209','EDITORIAL','FUELS','Of the team','00000000-0000-0000-0000-000000000001','PENDING_REVIEW')`)
	if got := count(publisher); got != 2.0 {
		t.Fatalf("who may publish sees %v, want 2", got)
	}
	if got := count(p.owner); got != 2.0 {
		t.Fatalf("the owner sees %v, want 2", got)
	}
	if got := count(reader); got != nil {
		t.Fatalf("a person who cannot decide sees %v", got)
	}
}
