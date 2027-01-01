//go:build integration

package read

import (
	"context"
	"testing"

	parent "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
)

func TestExportPageStatusIdentityAndCoordinates(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	repo := parent.NewRepository(pool)
	a, err := repo.ResolveCNPJ(ctx, "04218406000104", "Posto A", map[string]string{
		"street": "Rua A", "number": "100", "raw": "drop this free text",
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := repo.ResolveCNPJ(ctx, "11222333000181", "Posto B", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `WITH revision AS (
			INSERT INTO directory_location_revisions(id,station_id,point,quality,provider,source_reference)
			VALUES($2,$1,ST_GeogFromText('POINT(-47.9 -15.8)'),'reviewed','synthetic','test') RETURNING *)
		UPDATE directory_stations s SET current_point=r.point, current_quality=r.quality, current_revision_id=r.id FROM revision r WHERE s.id=r.station_id`,
		a.ID, "00000000-0000-4000-8000-0000000000a1"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE directory_stations SET status='suspended' WHERE id=$1", b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE directory_identifiers SET valid_to=now() WHERE station_id=$1", b.ID); err != nil {
		t.Fatal(err)
	}

	reader := NewExportReader(pool)
	first, next, err := reader.ExportPage(ctx, "", 1)
	if err != nil || len(first) != 1 || next == "" {
		t.Fatalf("first page = %+v, next=%q, err=%v", first, next, err)
	}
	second, next2, err := reader.ExportPage(ctx, next, 1)
	if err != nil || len(second) != 1 || next2 != "" {
		t.Fatalf("second page = %+v, next=%q, err=%v", second, next2, err)
	}
	all := append(first, second...)
	byID := map[string]int{}
	for i, station := range all {
		byID[station.ID] = i
	}
	active := all[byID[a.ID]]
	if active.CNPJ != "04218406000104" || active.Status != "active" ||
		active.Coordinates == nil || active.Coordinates.Lat != -15.8 ||
		active.Address["street"] != "Rua A" || active.Address["raw"] != "" {
		t.Errorf("active station = %+v", active)
	}
	suspended := all[byID[b.ID]]
	if suspended.CNPJ != "" || suspended.Status != "suspended" ||
		suspended.Coordinates != nil || suspended.LocationQuality != "unknown" {
		t.Errorf("suspended station = %+v", suspended)
	}
}

func TestExportLegalNameOnlyChangeInvalidatesStaticPublication(t *testing.T) {
	pool := freshPool(t)
	ctx := context.Background()
	station, err := parent.NewRepository(pool).ResolveCNPJ(ctx, "04218406000104", "[P25-TEST] Trade", nil)
	if err != nil {
		t.Fatal(err)
	}
	reader := NewExportReader(pool)
	before, err := reader.Fingerprint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE directory_stations SET legal_name='[P25-TEST] Legal LTDA' WHERE id=$1", station.ID); err != nil {
		t.Fatal(err)
	}
	after, err := reader.Fingerprint(ctx)
	if err != nil || before.Hash == after.Hash || before.Stations != after.Stations {
		t.Fatal("name-only change was invisible", err)
	}
	rows, _, err := reader.ExportPage(ctx, "", 10)
	if err != nil || len(rows) != 1 || rows[0].DisplayName != "[P25-TEST] Trade" || rows[0].LegalName != "[P25-TEST] Legal LTDA" {
		t.Fatal(rows, err)
	}
}
