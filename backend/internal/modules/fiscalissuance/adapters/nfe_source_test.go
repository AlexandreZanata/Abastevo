package adapters

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
)

func TestNFePrivateSource(t *testing.T) {
	s := nfeSource{CNPJ: "private issuer", Name: "private company", XML: []byte("private xml")}
	s.Approval = NFeApproval{OperationID: "private approval", ReviewerID: "private reviewer", Lot: 40}
	s.Product = app.Product{SKU: "private sku", Profile: &product.Profile{Description: "private item", NCM: "94033000"}, NCMReference: &product.NCMReference{Edition: "private edition", Listed: true}, Draft: &app.GoodsDraft{SaleID: "private sale", Amount: 5678}}
	// Refuse a private codec that silently loses any new preview field.
	val := reflect.ValueOf(&s.Input).Elem()
	for i := 0; i < val.NumField(); i++ {
		field := val.Field(i)
		if !field.CanSet() {
			continue
		}
		switch field.Kind() {
		case reflect.String:
			field.SetString(fmt.Sprintf("private field %d", i))
		case reflect.Int, reflect.Int64:
			field.SetInt(int64(i + 1))
		default:
			t.Fatal("new input type needs review")
		}
	}
	raw, err := s.privateBytes()
	var recovered nfeSource
	if err != nil || json.Unmarshal(raw, &recovered) != nil || !reflect.DeepEqual(s, recovered) {
		t.Fatal("lost frozen fields")
	}
	initial := s.binding("org", "member", "actor")
	if initial == s.binding("other", "member", "actor") || initial == s.binding("org", "other", "actor") || initial == s.binding("org", "member", "other") {
		t.Fatal("incomplete binding")
	}
	recovered.Product.NCMReference.Edition += "changed"
	if initial == recovered.binding("org", "member", "actor") {
		t.Fatal("omitted NCM revision")
	}
	for _, data := range []any{s, s.Approval, s.Input, nfeJob{source: s, signed: []byte("private proof")}, NFeWorker{LeafDER: []byte("private leaf")}} {
		out, e := json.Marshal(data)
		redacted := fmt.Sprintf("%#v", data)
		if e != nil || !strings.HasPrefix(redacted, "[private ") || !strings.HasSuffix(redacted, "]") ||
			fmt.Sprintf("%+v", data) != redacted || string(out) != strconv.Quote(redacted) {
			t.Fatal("sensitive diagnostics")
		}
	}
}

func TestNFeApprovalGuard(t *testing.T) {
	const actor = "a0000000-0000-4000-8000-000000000001"
	at := time.Unix(1800000000, 0)
	a := NFeApproval{OperationID: actor, ReviewerID: "a0000000-0000-4000-8000-000000000002", FirstNumber: 7, FirstLot: 41, Lot: 42, Expires: at.Unix() + 1, PreviewHash: nfeHash([]byte("preview")), LeafHash: nfeHash([]byte("leaf"))}
	if !a.valid(actor, 8, at) {
		t.Fatal("approved range")
	}
	for _, edit := range []func(*NFeApproval){
		func(a *NFeApproval) { a.OperationID = "" },
		func(a *NFeApproval) { a.ReviewerID = actor },
		func(a *NFeApproval) { a.FirstNumber = 9 },
		func(a *NFeApproval) { a.FirstLot = 43 },
		func(a *NFeApproval) { a.Lot = 0 },
		func(a *NFeApproval) { a.PreviewHash = "bad" },
		func(a *NFeApproval) { a.LeafHash = "" },
		func(a *NFeApproval) { a.Expires = at.Unix() },
	} {
		bad := a
		edit(&bad)
		if bad.valid(actor, 8, at) {
			t.Fatal("bad approval")
		}
	}
}
