//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// BUC-DRIVER-PHOTO-REPORT, operator half, on the login the staging runbook
// uses: find the case and where the photo is shown, remove it once, and find
// the queue without it.
func TestDriverPhotoReviewOnTheRuntimeScriptRole(t *testing.T) {
	f := orgtest.New(t)
	ctx := t.Context()
	const photo = "bbbbbbbb-0000-4000-8000-000000000001"
	const photoCase = "cccccccc-0000-4000-8000-000000000001"
	const otherCase = "cccccccc-0000-4000-8000-000000000002"
	if _, err := f.Admin.Exec(ctx, `
INSERT INTO accounts(id,alias,status) VALUES ('aaaaaaaa-0000-4000-8000-0000000000e1','photoreview','active');
INSERT INTO community_driver_aliases(alias,account_id) VALUES ('rrrr-2222-rrrr','aaaaaaaa-0000-4000-8000-0000000000e1');
INSERT INTO community_driver_photos(id,account_id,state,digest)
 VALUES ('`+photo+`','aaaaaaaa-0000-4000-8000-0000000000e1','active',decode(repeat('ab',32),'hex'));
INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,detail,opened_at,policy_version) VALUES
 ('`+photoCase+`','DRIVER_PHOTO','`+photo+`','OPEN','P2','SEXUAL','public driver photo report',now()-interval '2 hours','moderation-v1'),
 ('`+otherCase+`','COMMUNITY_ACCOUNT','aaaaaaaa-0000-4000-8000-0000000000e1','OPEN','P2','SPAM','',now()-interval '1 hour','moderation-v1')`); err != nil {
		t.Fatal(err)
	}
	role, secret := f.ProvisionScriptRole(t)
	dsn, err := url.Parse(f.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	dsn.User = url.UserPassword(role, secret)
	t.Setenv("ANPFUEL_ENV", "development")
	t.Setenv("ANPFUEL_DATABASE_URL", dsn.String())
	env := func(string) string { return "" }

	type page struct {
		Items []queuedCase `json:"items"`
		Next  string       `json:"next_after"`
	}
	read := func(args ...string) (p page) {
		t.Helper()
		q, err := parseQueueArgs(append([]string{"--operator", "op-test"}, args...))
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := moderationQueue(q, env, &out); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(out.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := read("--limit", "1")
	if len(first.Items) != 1 || first.Items[0].ID != photoCase || first.Items[0].PublicAlias != "rrrr-2222-rrrr" || first.Next != photoCase {
		t.Fatalf("first page %+v", first)
	}
	second := read("--after", first.Next)
	if len(second.Items) != 1 || second.Items[0].ID != otherCase || second.Items[0].PublicAlias != "" || second.Next != "" {
		t.Fatalf("second page %+v", second)
	}
	if err := runModeration([]string{"queue"}, env); err == nil {
		t.Error("anonymous operator read the queue")
	}

	act := []string{"act", "--operator", "op-test", "--case", photoCase, "--action", "INVALIDATE", "--reason", "sexual content"}
	if err := runModeration(act, env); err != nil {
		t.Fatal(err)
	}
	if err := runModeration(act, env); err == nil {
		t.Error("closed case accepted a second removal")
	}
	var state string
	if err := f.Admin.QueryRow(ctx, `SELECT concat_ws(' ',
 (SELECT state FROM community_driver_photos WHERE id='`+photo+`'),
 (SELECT status FROM accounts WHERE alias='photoreview'),
 (SELECT count(*) FROM community_driver_photo_removals),
 (SELECT string_agg(action||' '||actor_id,',') FROM moderation_actions),
 (SELECT count(*) FROM job_queue))`).Scan(&state); err != nil || state != "retired active 1 INVALIDATE op-test 0" {
		t.Fatalf("after removal %q: %v", state, err)
	}
	if left := read(); len(left.Items) != 1 || left.Items[0].ID != otherCase {
		t.Fatalf("queue after removal %+v", left)
	}
}

func TestModerationQueueArguments(t *testing.T) {
	for _, limit := range []string{"0", "101", "x"} {
		if _, err := parseQueueArgs([]string{"--limit", limit}); err == nil {
			t.Errorf("limit %s accepted", limit)
		}
	}
	if !strings.Contains(usage, "moderation queue") {
		t.Error("usage omits the queue")
	}
}
