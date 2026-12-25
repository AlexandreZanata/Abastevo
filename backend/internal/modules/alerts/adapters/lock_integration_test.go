//go:build integration

package adapters

import (
	"context"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
)

// B-BR-PR33: a deletion takes the account before the rule too. The holder is
// dispatch, which locks the account and then the rule.
func TestRuleDeletionKeepsTheLockOrder(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rule := saveRule(t, store, owner, 0, []string{newStation(t, pool)}, threshold("community", "STANDARD", 6200))
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(holder)
	if _, err = holder.Exec(ctx, "SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE", owner); err != nil {
		t.Fatal(err)
	}
	command := application.Command{OperationID: newid(t), RuleID: rule, Delete: true}
	deleted := make(chan error, 1)
	go func() {
		_, err := store.Apply(ctx, owner, application.Batch{Commands: []application.Command{command}})
		deleted <- err
	}()
	for waiting := 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
		if err = pool.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = holder.Exec(ctx, "SELECT 1 FROM alert_rules WHERE rule_id=$1 FOR UPDATE", rule); err != nil {
		t.Fatalf("the holder of the account cannot take the rule: %v", err)
	}
	if err = holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-deleted; err != nil {
		t.Fatalf("delete: %v", err)
	}
}
