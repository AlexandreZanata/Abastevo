package application

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/party"
)

const (
	partyID = "7b0e2a54-0000-4000-8000-000000000230"
	nonceID = "7b0e2a54-0000-4000-8000-000000000231"
)

func frozen(edit func(*party.Party)) DraftParty {
	p := party.Party{Role: party.Customer, Name: "Compradora Teste", Document: "ZZBUYER0000140", Indicator: party.NotContributor, Street: "Rua B",
		StreetNumber: "2", District: "Centro", PostalCode: "78890000", City: "5107925"}
	if edit != nil {
		edit(&p)
	}
	return DraftParty{Choice: 1, Frozen: &PartyView{ID: partyID, Revision: 1, State: PartyActive, Party: &p}}
}

// B-BR-FIS-234. The rehearsal writes the frozen buyer or nothing.
func TestPreviewAgreesWithFrozenParty(t *testing.T) {
	goods := GoodsPreviewRequest{GoodsPreviewInput: GoodsPreviewInput{Model: "55", BuyerCNPJ: "ZZBUYER0000140", BuyerPostalCode: "78890000",
		BuyerStreet: "Rua B", BuyerNumber: "2", BuyerDistrict: "Centro"}}
	service := DPSPreviewRequest{DPSPreviewInput: DPSPreviewInput{BuyerCNPJ: "ZZBUYER0000140", BuyerName: "Compradora Teste", BuyerCity: "5107925", BuyerPostalCode: "78890000",
		BuyerStreet: "Rua B", BuyerNumber: "2", BuyerDistrict: "Centro"}}
	if err := errors.Join((DraftParty{}).AgreesGoods(goods), (DraftParty{}).AgreesService(service), frozen(nil).AgreesGoods(goods), frozen(nil).AgreesService(service)); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*party.Party){
		"document": func(p *party.Party) { p.Document = "" }, "street": func(p *party.Party) { p.Street = "Rua C" },
		"number": func(p *party.Party) { p.StreetNumber = "3" }, "district": func(p *party.Party) { p.District = "Outro" },
		"postal code": func(p *party.Party) { p.PostalCode = "78890001" }, "city": func(p *party.Party) { p.City = "5103403" },
		"complement": func(p *party.Party) { p.Complement = "Sala 1" },
	} {
		if d := frozen(edit); !errors.Is(d.AgreesGoods(goods), ErrPartyDiffers) || !errors.Is(d.AgreesService(service), ErrPartyDiffers) {
			t.Error("accepted another", name)
		}
	}
	if !errors.Is(frozen(func(p *party.Party) { p.Indicator = party.Exempt }).AgreesGoods(goods), ErrPartyDiffers) ||
		!errors.Is(frozen(func(p *party.Party) { p.Name = "Outra" }).AgreesService(service), ErrPartyDiffers) {
		t.Error("accepted another registration or name")
	}
	retail := GoodsPreviewRequest{GoodsPreviewInput: GoodsPreviewInput{Model: "65"}}
	person := frozen(func(p *party.Party) { p.Document = "52998224725" })
	if !errors.Is(person.AgreesGoods(retail), ErrPartyDiffers) {
		t.Error("an identified party became anonymous")
	}
	if retail.ConsumerDocument = "52998224725"; person.AgreesGoods(retail) != nil || !errors.Is(frozen(nil).AgreesGoods(retail), ErrPartyDiffers) {
		t.Error("consumer comparison")
	}
	erased := DraftParty{Choice: 1, Frozen: &PartyView{ID: partyID, Revision: 1, State: PartyErased}}
	if !errors.Is(erased.AgreesGoods(goods), ErrPartyErased) || !errors.Is(erased.AgreesService(service), ErrPartyErased) {
		t.Error("an erased party passed")
	}
}

// B-BR-FIS-234 and 264. A variant can write a CPF in place of a CNPJ.
func TestPreviewAgreesWithFrozenPerson(t *testing.T) {
	const cpf = "52998224725"
	person := frozen(func(p *party.Party) { p.Document = cpf })
	missing := frozen(func(p *party.Party) { p.Document = "" })
	service := DPSPreviewRequest{DPSPreviewInput: DPSPreviewInput{BuyerName: "Compradora Teste", BuyerCity: "5107925",
		BuyerPostalCode: "78890000", BuyerStreet: "Rua B", BuyerNumber: "2", BuyerDistrict: "Centro"}, Variant: &DPSVariant{BuyerCPF: cpf}}
	if err := person.AgreesService(service); err != nil {
		t.Error("refused the frozen CPF")
	}
	if !errors.Is(missing.AgreesService(service), ErrPartyDiffers) {
		t.Error("accepted a CPF for a buyer with no document")
	}
	service.BuyerCNPJ = "ZZBUYER0000140"
	if !errors.Is(person.AgreesService(service), ErrPartyDiffers) || !errors.Is(frozen(nil).AgreesService(service), ErrPartyDiffers) {
		t.Error("accepted both a CNPJ and a CPF")
	}
	service.Variant.BuyerCPF = ""
	if err := frozen(nil).AgreesService(service); err != nil {
		t.Error("refused the frozen CNPJ in a variant")
	}
}

func TestPartyCommands(t *testing.T) {
	valid := PartyInput{ID: partyID, Nonce: nonceID, Party: *frozen(nil).Frozen.Party}
	if !valid.Valid() || !(PartyErasure{partyID, 1}).Valid() || !(PartyChoice{DraftID: partyID}).Valid() ||
		!(PartyChoice{DraftID: partyID, Expected: 1, PartyID: nonceID, Revision: 2}).Valid() || !(PartyQuery{Role: party.Supplier, Search: "An"}).Valid() {
		t.Fatal("valid command refused")
	}
	linked := valid
	linked.Party.Role, linked.Party.SupplierID = party.Both, "not-an-id"
	for i, ok := range []bool{
		PartyInput{ID: partyID, Nonce: partyID, Party: valid.Party}.Valid(), PartyInput{ID: partyID, Party: valid.Party}.Valid(),
		PartyInput{ID: partyID, Nonce: nonceID, Expected: -1, Party: valid.Party}.Valid(), PartyInput{ID: partyID, Nonce: nonceID, Expected: party.MaxRevision, Party: valid.Party}.Valid(),
		linked.Valid(), PartyErasure{partyID, 0}.Valid(), PartyChoice{DraftID: partyID, PartyID: nonceID}.Valid(), PartyChoice{DraftID: partyID, Revision: 1}.Valid(),
		PartyQuery{Role: party.Both}.Valid(), PartyQuery{Search: "A"}.Valid(), PartyQuery{Search: " An"}.Valid(), PartyQuery{After: PartyPosition{PartyID: partyID}}.Valid(),
	} {
		if ok {
			t.Error("accepted invalid command", i)
		}
	}
	for _, v := range []any{valid, &valid, frozen(nil), *frozen(nil).Frozen, PartyRow{Name: "Compradora"}, PartyQuery{Search: "Compradora"}, PartyList{Items: []PartyRow{{Name: "Compradora"}}}} {
		if strings.Contains(fmt.Sprintf("%v %+v %#v", v, v, v), "Compradora") {
			t.Fatalf("printed a person from %T", v)
		}
	}
}
