//go:build integration

package adapters

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/domain"
)

// A signed cloud write locks the account and then the binding. Binding and
// unbinding take the same order (B-BR-A04), or the two deadlock.
func TestBindAndUnbindRaceSignedCloudWrites(t *testing.T) {
	pool := freshDB(t)
	p := seedOwner(t, pool)
	store := NewStore(pool)
	bindings := account.NewPGStore(pool)
	ctx := context.Background()
	bind := func() error {
		_, err := bindings.BindContributor(ctx, accountdomain.ContributorBinding{
			AccountID: p.AccountID, ContributorID: p.ContributorID, KeyFingerprint: "synthetic", BoundAt: time.Now().Unix(),
		}, newid(t))
		return err
	}
	for name, change := range map[string]func() error{
		"bind": bind,
		"unbind": func() error {
			return bindings.UnbindContributor(ctx, p.AccountID, p.ContributorID, newid(t), time.Now().Unix())
		},
	} {
		for round := range 40 {
			start := make(chan struct{})
			var wg sync.WaitGroup
			var changed, erased error
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				changed = change()
			}()
			go func() {
				defer wg.Done()
				<-start
				_, erased = store.Erase(ctx, p, "all", "")
			}()
			close(start)
			wg.Wait()
			if changed != nil {
				t.Fatalf("%s round %d: %v", name, round, changed)
			}
			// An erasure that comes after the unbind has no identity to sign with.
			if erased != nil && !(name == "unbind" && errors.Is(erased, domain.ErrUnauthorized)) {
				t.Fatalf("%s round %d: erasure: %v", name, round, erased)
			}
			if name == "unbind" {
				if err := bind(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
