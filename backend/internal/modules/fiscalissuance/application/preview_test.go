package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/review"
)

func previewFixture() (DPSPreviewInput, Provider, ServiceReview, time.Time) {
	bp := 607
	p := Provider{EntityID: "7b0e2a54-0000-4000-8000-000000002201", EstablishmentID: "7b0e2a54-0000-4000-8000-000000002202", CNPJ: "ZZTEST00000101", City: "5107925", EntityRevision: 1, EstablishmentRevision: 2}
	row := ServiceReview{DraftID: "7b0e2a54-0000-4000-8000-000000002203", SaleID: "7b0e2a54-0000-4000-8000-000000002204", Amount: 16500, Day: "2026-11-01", Issuance: "BLOCKED"}
	in := DPSPreviewInput{
		DraftReview: DraftReview{DraftID: row.DraftID, Facts: review.Facts{Competence: row.Day, Regime: "SIMPLES_ME_EPP", ProviderCity: p.City, ServiceCity: p.City, ServiceCode: "140101"}},
		SaleID:      row.SaleID, EntityID: p.EntityID, EstablishmentID: p.EstablishmentID, EntityRevision: p.EntityRevision, EstablishmentRevision: p.EstablishmentRevision,
		Profile: dps.DomesticB2BSimplified, IssueCity: p.City, IssuedAt: "2026-11-01T22:00:00-04:00", Series: 1, Number: 7, Description: "Fictício <X>", SimplesBasisPoints: &bp,
		BuyerCNPJ: "ZZBUYER0000140", BuyerName: "Empresa sintética", BuyerCity: p.City, BuyerPostalCode: "78000001", BuyerStreet: "Rua sintética", BuyerNumber: "S/N", BuyerDistrict: "Teste",
	}
	return in, p, row, time.Date(2026, 11, 2, 2, 0, 0, 0, time.UTC)
}

func TestPreviewBinding(t *testing.T) {
	in, p, row, at := previewFixture()
	s, err := in.Snapshot(p, row, at)
	if err != nil || !s.Valid() || s.GrossCentavos != 16500 || s.ProviderCNPJ != p.CNPJ || !s.IssuedAt.Equal(at) || s.RTC != nil {
		t.Fatal("binding")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*DPSPreviewInput)
		want   error
	}{
		{"foreign provider", func(i *DPSPreviewInput) { i.EntityID = i.SaleID }, ErrMissing},
		{"wrong place", func(i *DPSPreviewInput) { i.EstablishmentID = i.SaleID }, ErrMissing},
		{"wrong sale", func(i *DPSPreviewInput) { i.SaleID = i.DraftID }, ErrMissing},
		{"wrong draft", func(i *DPSPreviewInput) { i.DraftID = i.SaleID }, ErrMissing},
		{"entity conflict", func(i *DPSPreviewInput) { i.EntityRevision++ }, ErrConflict},
		{"place conflict", func(i *DPSPreviewInput) { i.EstablishmentRevision++ }, ErrConflict},
		{"missing revision", func(i *DPSPreviewInput) { i.EstablishmentRevision = 0 }, ErrInvalid},
		{"invalid id", func(i *DPSPreviewInput) { i.EntityID = "x" }, ErrInvalid},
		{"same-day future", func(i *DPSPreviewInput) { i.IssuedAt = "2026-11-01T22:00:01-04:00" }, ErrInvalid},
		{"wrong zone", func(i *DPSPreviewInput) { i.IssuedAt = "2026-11-01T21:00:00-03:00" }, ErrInvalid},
		{"subseconds", func(i *DPSPreviewInput) { i.IssuedAt = "2026-11-01T21:00:00.000-04:00" }, ErrInvalid},
		{"missing tax", func(i *DPSPreviewInput) { i.SimplesBasisPoints = nil }, ErrInvalid},
		{"partial rtc", func(i *DPSPreviewInput) { i.CST = "000" }, ErrInvalid},
		{"other regime", func(i *DPSPreviewInput) { i.Regime = "MEI" }, ErrInvalid},
		{"invalid place", func(i *DPSPreviewInput) { i.ProviderCity = "5103403" }, ErrInvalid},
		{"private control", func(i *DPSPreviewInput) { i.BuyerStreet = "x\nTest" }, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := in
			tc.mutate(&v)
			if bad, e := v.Snapshot(p, row, at); !errors.Is(e, tc.want) || bad.Valid() {
				t.Fatal("bad binding", e)
			}
		})
	}
	p.City = "5103403"
	if _, err := in.Snapshot(p, row, at); !errors.Is(err, ErrInvalid) {
		t.Fatal("foreign city")
	}
}

func TestPreviewTransition(t *testing.T) {
	in, p, row, at := previewFixture()
	at = at.AddDate(0, 5, 0)
	// B-BR-FIS-104. Pure Simples may omit the group until 2027-02-28.
	for _, day := range []string{"2027-01-01", "2027-02-28"} {
		in.Competence, row.Day, in.IssuedAt = day, day, day+"T22:00:00-04:00"
		if s, e := in.Snapshot(p, row, at); e != nil || s.RTC != nil {
			t.Fatal("optional RTC refused", day, e)
		}
	}
	in.Competence, row.Day, in.IssuedAt = "2027-03-01", "2027-03-01", "2027-03-01T22:00:00-04:00"
	if _, e := in.Snapshot(p, row, at); !errors.Is(e, ErrInvalid) {
		t.Fatal("missing RTC")
	}
	in.Operation, in.CST, in.Classification, in.NBS = "050101", "000", "000001", "120012000"
	bp := 0
	in.SimplesBasisPoints = &bp
	s, e := in.Snapshot(p, row, at)
	if e != nil || !s.Valid() || s.RTC == nil || s.RTC.Classification != "000001" || *s.SimplesBasisPoints != 0 {
		t.Fatal("complete RTC and explicit zero")
	}
}

// B-BR-FIS-104. Before the duty the group is all four codes or none, and the
// refusal names what is missing without a value.
func TestPreviewNamesTheMissingCodes(t *testing.T) {
	in, p, row, at := previewFixture()
	wide := in
	wide.Profile, wide.BuyerCNPJ = dps.DomesticSimplesV1, ""
	for name, tc := range map[string]struct {
		edit func(*DPSPreviewInput)
		want string
	}{
		"service code alone": {func(i *DPSPreviewInput) { i.NBS = "120012000" }, "operation cst classification"},
		"no service code":    {func(i *DPSPreviewInput) { i.Operation, i.CST, i.Classification = "050101", "000", "000001" }, "nbs"},
		"only the situation": {func(i *DPSPreviewInput) { i.CST = "000" }, "nbs operation classification"},
	} {
		ordinary, variant := in, wide
		tc.edit(&ordinary)
		tc.edit(&variant)
		_, first := ordinary.Snapshot(p, row, at)
		_, second := DPSPreviewRequest{DPSPreviewInput: variant, Variant: &DPSVariant{BuyerCPF: "52998224725"}}.Rehearse(p, row, at)
		for _, err := range []error{first, second} {
			var missing RTCMissing
			if !errors.Is(err, ErrInvalid) || !errors.As(err, &missing) || strings.Join(missing.Fields, " ") != tc.want || strings.Contains(err.Error(), "12001") {
				t.Error(name, err, missing.Fields)
			}
		}
	}
	// A stale record is still named first.
	in.NBS = "120012000"
	in.EntityRevision++
	if _, err := in.Snapshot(p, row, at); !errors.Is(err, ErrConflict) {
		t.Error("the revision was not checked first", err)
	}
}

func TestPreviewPrivateDiagnostics(t *testing.T) {
	in, p, _, _ := previewFixture()
	for _, v := range []any{p, &p, in, &in, DPSPreview{XML: "<private/>", SHA256: "private-digest"}} {
		if slog.AnyValue(v).Resolve().Kind() != slog.KindString {
			t.Fatal("missing diagnostic guard")
		}
		out := fmt.Sprintf("%v %+v %#v %d %s", v, v, v, v, slog.AnyValue(v).Resolve())
		if _, isResponse := v.(DPSPreview); !isResponse {
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal("unusable diagnostic")
			}
			out += string(raw)
		}
		for _, secret := range []string{"ZZ", in.EntityID, in.Description, in.BuyerStreet, "<private", "private-digest"} {
			if strings.Contains(out, secret) {
				t.Fatal("unredacted preview")
			}
		}
	}
}

// B-BR-FIS-264. A variant binds the same records as an ordinary preview and
// neither path accepts the profile of the other.
func TestVariantBinding(t *testing.T) {
	in, p, row, at := previewFixture()
	in.Profile, in.BuyerCNPJ, in.BuyerCity = dps.DomesticSimplesV1, "", "3550308"
	r := DPSPreviewRequest{DPSPreviewInput: in, Variant: &DPSVariant{BuyerCPF: "52998224725", DiscountCentavos: 500}}
	v, err := r.Rehearse(p, row, at)
	if err != nil || v.Service.GrossCentavos != 16500 || v.BaseCentavos() != 16000 || v.Service.ProviderCNPJ != p.CNPJ || !v.Service.IssuedAt.Equal(at) {
		t.Fatal("binding", err)
	}
	if _, err := r.Snapshot(p, row, at); !errors.Is(err, ErrInvalid) {
		t.Fatal("variant accepted as an ordinary preview")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*DPSPreviewRequest)
		want   error
	}{
		{"no variant", func(r *DPSPreviewRequest) { r.Variant = nil }, ErrInvalid},
		{"ordinary profile", func(r *DPSPreviewRequest) { r.Profile = dps.DomesticB2BSimplified }, ErrInvalid},
		{"foreign provider", func(r *DPSPreviewRequest) { r.EntityID = r.SaleID }, ErrMissing},
		{"wrong sale", func(r *DPSPreviewRequest) { r.SaleID = r.DraftID }, ErrMissing},
		{"stale place", func(r *DPSPreviewRequest) { r.EstablishmentRevision++ }, ErrConflict},
		{"discount above the ledger", func(r *DPSPreviewRequest) { r.Variant = &DPSVariant{BuyerCPF: "52998224725", DiscountCentavos: 16500} }, ErrInvalid},
		{"person withholds", func(r *DPSPreviewRequest) {
			r.Variant = &DPSVariant{BuyerCPF: "52998224725", WithheldBasisPoints: 201}
		}, ErrInvalid},
		{"future", func(r *DPSPreviewRequest) { r.IssuedAt = "2026-11-01T22:00:01-04:00" }, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := r
			tc.mutate(&bad)
			if v, err := bad.Rehearse(p, row, at); !errors.Is(err, tc.want) || v.Valid() {
				t.Fatal("bad binding", err)
			}
		})
	}
	raw, err := json.Marshal(r)
	if out := string(raw) + fmt.Sprintf("%v %+v %#v %+v", r, r, r, *r.Variant); err != nil || strings.Contains(out, "52998") || strings.Contains(out, "sint") {
		t.Fatal("unredacted variant")
	}
}
