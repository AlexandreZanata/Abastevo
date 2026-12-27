//go:build integration

package adapters_test

import (
	"testing"
	"time"
)

// decisionNotices reads what the decisions about one record told, as
// "record outcome recipients delivered mine", in the order of the decisions.
// It also proves that no reason, amount or other value left the record.
func decisionNotices(t *testing.T, fx deviceFixtureState, record, author string) string {
	t.Helper()
	var told, leaks string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT
	 COALESCE((SELECT string_agg(concat_ws(' ',r.params->>'record',r.params->>'outcome',r.recipient_count,
	   (SELECT count(*) FROM org_notification_notices n WHERE n.org_id=r.org_id AND n.request_id=r.id),
	   (SELECT count(*) FROM org_notification_recipients p WHERE p.org_id=r.org_id AND p.request_id=r.id AND p.membership_id=$3)),', ' ORDER BY r.created_at)
	  FROM org_notification_requests r WHERE r.org_id=$1 AND r.source_target_id=$2 AND r.kind='appr.record.decided'),''),
	 (SELECT count(*)::text FROM org_notification_requests r WHERE r.org_id=$1 AND r.kind='appr.record.decided'
	   AND (r.params-'record'-'outcome'<>'{}'::jsonb OR r.link_path IS NOT NULL))`,
		fx.scope.OrgID().String(), record, author).Scan(&told, &leaks); err != nil {
		t.Fatal(err)
	}
	if leaks != "0" {
		t.Fatal("a decision notice carries more than its two codes", leaks)
	}
	return told
}

// Assert the same private projection through the list and the specific notice.
func checkMyReturn(t *testing.T, fx deviceFixtureState, call func(matrixPerson, string, any, int, string, string) map[string]any,
	author, other matrixPerson, path, record, reason string) string {
	t.Helper()
	var id string
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT n.id::text FROM org_notification_notices n
    JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id)
    WHERE n.org_id=$1 AND n.membership_id=$2 AND r.kind='appr.record.decided'
    AND r.params->>'outcome'='RETURNED' AND r.source_target_id=$3`, fx.scope.OrgID().String(), author.member, record).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, filter := range []map[string]any{{"limit": 20}, {"notice_id": id}} {
		page := call(author, path, filter, 200, "", "")
		items := page["items"].([]any)
		if len(page) != 3 || len(items) != 1 || page["data_mode"] != "SYNTHETIC" || page["next_cursor"] != "" {
			t.Fatal("unexpected private return page")
		}
		item := items[0].(map[string]any)
		if len(item) != 3 || item["record_id"] != record || item["reason"] != reason {
			t.Fatal("wrong return projection")
		}
		if _, err := time.Parse(time.RFC3339, item["returned_at"].(string)); err != nil {
			t.Fatal(err)
		}
		if len(call(other, path, filter, 200, "", "")["items"].([]any)) != 0 {
			t.Fatal("another member read a return")
		}
	}
	if len(call(author, path, map[string]any{"notice_id": onboardingID(t)}, 200, "", "")["items"].([]any)) != 0 {
		t.Fatal("unknown notice opened a return")
	}
	for _, bad := range []map[string]any{{"membership_id": other.member}, {"notice_id": "bad"}, {"notice_id": nil}, {"notice_id": id, "cursor": "bad"}, {"limit": 101}, {"limit": 0}} {
		call(author, path, bad, 400, "MALFORMED", "")
	}
	return id
}
