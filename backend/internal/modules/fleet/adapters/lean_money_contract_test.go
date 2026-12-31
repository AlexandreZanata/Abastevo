package adapters

import (
	"context"
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/jackc/pgx/v5"
)

// leanOwner answers for one owner of work; nil is an owner that cannot answer.
type leanOwner struct{ kinds *[]app.OpenWorkKind }

func (o leanOwner) OpenAssetWorkTx(context.Context, pgx.Tx, kernel.OrgScope, string) ([]app.OpenWorkKind, error) {
	if o.kinds == nil {
		return nil, errors.New("no answer")
	}
	return *o.kinds, nil
}

// The model is in contracts/lean/Abastevo/Rules/MoneyFleetLife.lean: a command
// that removes an asset from service asks every owner of work (BR-FLEET-010).
func TestLeanContractOpenWork(t *testing.T) {
	leancontract.Replay(t, "money/open-work", func(c struct{ Sources []*[]app.OpenWorkKind }) []app.OpenWorkKind {
		sources := app.OpenWorkSources{}
		for _, kinds := range c.Sources {
			sources = append(sources, leanOwner{kinds})
		}
		err := (&AssetStore{OpenWork: sources}).openWork(t.Context(), nil, kernel.OrgScope{}, "asset")
		var open *app.OpenOperationsError
		switch {
		case err == nil:
			return []app.OpenWorkKind{"FREE"}
		case errors.As(err, &open) && errors.Is(err, app.ErrOpenOperations):
			return open.Kinds()
		case errors.Is(err, app.ErrUnavailable):
			return []app.OpenWorkKind{"UNAVAILABLE"}
		}
		t.Fatalf("%+v: %v", c, err)
		return nil
	})
	for name, port := range map[string]app.AssetOpenWork{"no port": nil, "no owner": app.OpenWorkSources{nil}} {
		if err := (&AssetStore{OpenWork: port}).openWork(t.Context(), nil, kernel.OrgScope{}, "asset"); !errors.Is(err, app.ErrUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
