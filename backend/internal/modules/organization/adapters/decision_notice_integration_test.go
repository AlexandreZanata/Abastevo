//go:build integration

package adapters_test

import "testing"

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
