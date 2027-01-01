//go:build integration

package adapters_test

import (
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
)

func TestDeletionPreviewOwnOrganizationsLastOwnerAndIsolation(t *testing.T) {
	fx := legalFixture(t)
	other := legalFixtureFor(t, fx.f, fx.onboarding, fx.actor, fx.flags)
	tfx := transferFixtureState{legalFixtureState: fx, actors: map[string]app.CompanyActor{}}
	stranger := transferPersonalActor(t, tfx)
	source := contextStore(fx)
	ids := map[string]bool{fx.scope.OrgID().String(): true, other.scope.OrgID().String(): true}
	cursor := ""
	for i := 0; i < 2; i++ {
		rows, after, e := source.PreviewExit(t.Context(), fx.actor.AccountID, 1, cursor)
		if e != nil || len(rows) != 1 || !ids[rows[0].ID] || rows[0].Name == "" || !rows[0].LastOwner || (i == 0 && after != rows[0].ID) || (i == 1 && after != "") {
			t.Fatal("wrong personal notice", i, e)
		}
		delete(ids, rows[0].ID)
		cursor = after
	}
	rows, cursor, e := source.PreviewExit(t.Context(), stranger.AccountID, 50, "")
	if e != nil || len(rows) != 0 || cursor != "" {
		t.Fatal("unrelated account received a membership", e)
	}
	if rows, _, e := source.PreviewExit(t.Context(), fx.actor.AccountID, 50, "invalid"); e == nil || len(rows) > 0 {
		t.Fatal("malformed cursor allowed")
	}
	if rows, _, e := source.PreviewExit(t.Context(), fx.actor.AccountID, 0, ""); e == nil || len(rows) > 0 {
		t.Fatal("invalid limit allowed")
	}
	if rows, _, e := source.PreviewExit(t.Context(), "invalid", 50, ""); e == nil || len(rows) > 0 {
		t.Fatal("invalid account id allowed")
	}
	// Adding a second active owner clears last_owner for that organization.
	coMember, coAccount := createTransferMember(t, tfx, false)
	if err := unitSchemaExec(t, fx, `INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES($1,$2,$3,'OWNER','ORG',$1,clock_timestamp()-interval '1 minute',$4,'synthetic co-owner')`, fx.scope.OrgID().String(), onboardingID(t), coMember, fx.member); err != nil {
		t.Fatal(err)
	}
	// A suspended membership (co-owner) is still surfaced so the person knows what is kept.
	if err := unitSchemaExec(t, fx, `UPDATE org_memberships SET state='SUSPENDED',suspension_origin='MANAGER',revision=revision+1 WHERE org_id=$1 AND id=$2`, fx.scope.OrgID().String(), coMember); err != nil {
		t.Fatal(err)
	}
	coRows, coCursor, e := source.PreviewExit(t.Context(), coAccount, 50, "")
	if e != nil || len(coRows) != 1 || coRows[0].ID != fx.scope.OrgID().String() || coCursor != "" {
		t.Fatal("suspended membership omitted from exit preview", len(coRows), e)
	}
	// Restore co-owner to ACTIVE so the original owner is no longer the last owner of fx.
	if err := unitSchemaExec(t, fx, `UPDATE org_memberships SET state='ACTIVE',suspension_origin='',revision=revision+1 WHERE org_id=$1 AND id=$2`, fx.scope.OrgID().String(), coMember); err != nil {
		t.Fatal(err)
	}
	rows, _, e = source.PreviewExit(t.Context(), fx.actor.AccountID, 50, "")
	if e != nil || len(rows) != 2 {
		t.Fatal("two-owner preview", len(rows), e)
	}
	seenCoOwned, seenStillLast := false, false
	for _, r := range rows {
		if r.ID == fx.scope.OrgID().String() && !r.LastOwner {
			seenCoOwned = true
		}
		if r.ID == other.scope.OrgID().String() && r.LastOwner {
			seenStillLast = true
		}
	}
	if !seenCoOwned || !seenStillLast {
		t.Fatal("two-owner / last-owner distinction broken", seenCoOwned, seenStillLast)
	}
	// Grant check: ensure org_closure_requests is readable by runtime role inside PreviewExit.
	var hasGrant bool
	if err := fx.f.Admin.QueryRow(t.Context(), `SELECT has_table_privilege($1, 'public.org_closure_requests', 'SELECT')`, fx.f.RuntimeRole).Scan(&hasGrant); err != nil || !hasGrant {
		t.Fatalf("runtime role missing SELECT on org_closure_requests: hasGrant=%v err=%v", hasGrant, err)
	}
	// Complete closure bypasses last-owner refusal in REDUCE (000288).
	opID := onboardingID(t)
	jobID := onboardingID(t)
	tx, err := fx.f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role='replica'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `UPDATE organizations SET state='CLOSED',revision=revision+1 WHERE org_id=$1`, other.scope.OrgID().String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO job_queue(id,kind,payload,status,not_before) VALUES($1,'org.closure.complete','{}'::jsonb,'done',clock_timestamp())`, jobID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO org_closure_requests(org_id,operation_id,job_id,archive_revision,requested_at,closes_at,state,resolved_at,hold_count)
		VALUES($1,$2,$3,2,clock_timestamp()-interval '200 hours',clock_timestamp()-interval '1 hour','COMPLETED',clock_timestamp(),0)`, other.scope.OrgID().String(), opID, jobID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, _, e = source.PreviewExit(t.Context(), fx.actor.AccountID, 50, "")
	if e != nil || len(rows) != 2 {
		t.Fatal("closed org preview", len(rows), e)
	}
	for _, r := range rows {
		if r.LastOwner {
			t.Fatal("unexpected last_owner flag after co-owner and closure", r.ID)
		}
	}
}
