package domain

import (
	"strings"
	"testing"
	"time"
)

func TestTenureNamesACounterpartExactlyWhenHeldFromOthers(t *testing.T) {
	if v, err := NewTenure(Tenure{Kind: TenureOwned}); err != nil || v.Kind != TenureOwned {
		t.Fatal("owned", err)
	}
	for _, kind := range []TenureKind{TenureLeased, TenureRented, TenureThirdParty, TenureLoaned} {
		v, err := NewTenure(Tenure{Kind: kind, SupplierID: "s", ContractReference: " 12/2026 ", ExpectedEnd: "2028-02-29"})
		if err != nil || v.ContractReference != "12/2026" {
			t.Fatal(kind, v, err)
		}
		if _, err := NewTenure(Tenure{Kind: kind}); err != ErrInvalid {
			t.Fatal("held from nobody", kind, err)
		}
	}
	for name, v := range map[string]Tenure{
		"unknown kind":        {Kind: "STOLEN", SupplierID: "s"},
		"owned by a supplier": {Kind: TenureOwned, SupplierID: "s"},
		"owned with contract": {Kind: TenureOwned, ContractReference: "1"},
		"owned until a day":   {Kind: TenureOwned, ExpectedEnd: "2028-01-01"},
		"long contract":       {Kind: TenureRented, SupplierID: "s", ContractReference: strings.Repeat("a", 81)},
		"line in contract":    {Kind: TenureRented, SupplierID: "s", ContractReference: "a\nb"},
		"unreal day":          {Kind: TenureRented, SupplierID: "s", ExpectedEnd: "2027-02-29"},
		"instant as day":      {Kind: TenureRented, SupplierID: "s", ExpectedEnd: "2027-02-01T00:00:00Z"},
	} {
		if _, err := NewTenure(v); err != ErrInvalid {
			t.Fatal(name, err)
		}
	}
}

func TestTenureExpectedEndIsNotBeforeItsStart(t *testing.T) {
	start := time.Date(2026, 12, 22, 23, 0, 0, 0, time.UTC)
	for day, want := range map[string]bool{"": true, "2026-12-21": false, "2026-12-22": true, "2027-01-01": true} {
		if got := (Tenure{ExpectedEnd: day}).EndsAfter(start); got != want {
			t.Fatal(day, got)
		}
	}
}
