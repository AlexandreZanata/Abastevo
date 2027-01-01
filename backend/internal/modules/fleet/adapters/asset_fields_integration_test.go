//go:build integration

package adapters_test

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// BR-FLEET-007: every stored field of an asset has a row, with its purpose, in
// the table of the fleet document. A new column fails here until it has one.
func TestAssetFieldsHaveAStatedPurpose(t *testing.T) {
	raw, err := os.ReadFile("../../../../../docs/enterprise/modules/fleet.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(raw), "What the asset record holds, and why (BR-PRIV-005):")
	if !found {
		t.Fatal("the document lost the table of the fields")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	purpose := map[string]string{}
	for line := range strings.Lines(section) {
		if cells := strings.Split(line, "|"); len(cells) == 4 {
			purpose[strings.TrimSpace(cells[1])] = strings.TrimSpace(cells[2])
		}
	}
	const (
		identity = "Display name, category, kind"
		tanks    = "Tanks, accepted products, capacity"
		expected = "Expected consumption (optional)"
		lifetime = "Acquisition and disposal date, disposal kind and reason (amounts optional, informational)"
		// The key, the owner, the order and the revision of a record say nothing
		// about the asset.
		record = ""
	)
	fields := map[string]string{
		"org_assets.org_id": record, "org_assets.id": record, "org_assets.state": record, "org_assets.revision": record,
		"org_assets.created_at": record, "org_assets.updated_at": record,
		"org_assets.kind": identity, "org_assets.category_id": identity, "org_assets.name": identity,
		"org_assets.fleet_number": "Fleet number", "org_assets.fleet_key": "Fleet number", "org_assets.plate": "Plate", "org_assets.plate_key": "Plate",
		"org_assets.serial_number": "Chassis or serial number (optional)", "org_assets.usage_basis": "Usage basis and meters", "org_assets.unit_id": "Unit and cost centre",
		"org_assets.acquired_at": lifetime, "org_assets.acquired_submicro": lifetime, "org_assets.disposal_kind": lifetime, "org_assets.disposed_at": lifetime,
		"org_assets.disposed_submicro": lifetime, "org_assets.disposal_reason": lifetime,
		"org_asset_tanks.org_id": record, "org_asset_tanks.asset_id": record, "org_asset_tanks.position": record,
		"org_asset_tanks.role": tanks, "org_asset_tanks.capacity": tanks, "org_asset_tanks.unit": tanks,
		"org_asset_tank_products.org_id": record, "org_asset_tank_products.asset_id": record, "org_asset_tank_products.tank_position": record,
		"org_asset_tank_products.product": tanks, "org_asset_tank_products.unit": tanks,
		"org_asset_expected.org_id": record, "org_asset_expected.asset_id": record, "org_asset_expected.position": record,
		"org_asset_expected.product": expected, "org_asset_expected.basis": expected, "org_asset_expected.value": expected, "org_asset_expected.unit": expected,
		"org_asset_expected.source": expected, "org_asset_expected.reference_date": expected,
	}
	f := orgtest.New(t)
	rows, err := f.Admin.Query(t.Context(), `SELECT table_name||'.'||column_name FROM information_schema.columns
		WHERE table_schema='public' AND table_name IN('org_assets','org_asset_tanks','org_asset_tank_products','org_asset_expected')`)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(stored) == 0 {
		t.Fatal("stored fields", err)
	}
	for _, field := range stored {
		row, known := fields[field]
		if !known {
			t.Errorf("%s is stored without a purpose in the document", field)
		} else if row != record && purpose[row] == "" {
			t.Errorf("%s: the document has no row %q with a purpose", field, row)
		}
	}
}
