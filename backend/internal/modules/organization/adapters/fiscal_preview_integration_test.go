//go:build integration

package adapters_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	orgpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

const (
	fiscalPreview   = "/fiscal/drafts/preview"
	previewProvider = "ZZTEST00000101"
	previewBranch   = "ZZTEST00000292"
	previewBuyer    = "ZZBUYER0000140"
)

func previewAuthority(x splitFixture) (orgpg.FiscalAuthority, fiscal.Principal) {
	store := x.legalFixtureState.store
	g := orgpg.FiscalAuthority{Memberships: store.Memberships, Roles: store.Roles, Capabilities: store.Capabilities}
	p := fiscal.Principal{Scope: x.scope, Member: x.owner.member, Actor: org.CompanyActor{AccountID: x.owner.account, SessionID: x.owner.session}}
	return g, p
}

func previewCompany(t *testing.T, x splitFixture) (string, string) {
	t.Helper()
	result := x.call(t, x.owner, "/legal-entities/create", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "kind": "COMPANY", "legal_name": "Synthetic preview company",
		"identifier": previewProvider, "establishment": map[string]any{"declared_role": "HEAD_OFFICE", "municipality_code": "5107925"},
	}, 201, "", "")
	return result["legal_entity_id"].(string), result["establishment_id"].(string)
}

func previewInput(t *testing.T, x splitFixture) map[string]any {
	t.Helper()
	entity, establishment := previewCompany(t, x)
	return previewInputAt(t, x, entity, establishment)
}

func previewInputAt(t *testing.T, x splitFixture, entity, establishment string) map[string]any {
	t.Helper()
	sale, draft := onboardingID(t), onboardingID(t)
	x.call(t, x.owner, fiscalPost, map[string]any{"schema_version": 1, "operation_id": sale, "kind": "SERVICE", "amount_centavos": 12345,
		"establishment_id": establishment}, 200, "", "")
	x.call(t, x.owner, "/fiscal/drafts/create", map[string]any{"schema_version": 1, "operation_id": draft, "sale_id": sale, "model": "NFSE"}, 200, "", "")
	return map[string]any{
		"draft_id": draft, "sale_id": sale, "legal_entity_id": entity, "establishment_id": establishment,
		"entity_revision": 1, "establishment_revision": 1, "competence": "2026-11-01", "regime": "SIMPLES_ME_EPP",
		"provider_city": "5107925", "service_city": "5107925", "service_code": "010101", "issue_city": "5107925", "buyer_city": "5107925",
		"profile": "DOMESTIC_B2B_SIMPLIFIED", "issued_at": "2026-11-01T10:00:00-04:00", "series": 12, "number": 51,
		"provider_im": "", "municipal_code": "", "description": "Synthetic <service> & test", "simples_basis_points": 0,
		"buyer_cnpj": previewBuyer, "buyer_name": "Synthetic buyer", "buyer_postal_code": "78890000",
		"buyer_street": "Synthetic street", "buyer_number": "1", "buyer_district": "Synthetic district",
		"nbs": "", "operation": "", "cst": "", "classification": "",
	}
}

func checkPreview(t *testing.T, x splitFixture, in map[string]any, cnpj string) {
	t.Helper()
	answer := x.call(t, x.owner, fiscalPreview, in, 200, "", "")
	schema := x.document.Components.Schemas["EnterpriseFiscalPreview"]
	if schema == nil || schema.Value == nil || schema.Value.VisitJSON(answer) != nil || len(answer) != 15 {
		t.Fatal("unexpected private preview response shape")
	}
	for _, field := range []string{"draft_id", "sale_id", "legal_entity_id", "establishment_id"} {
		if answer[field] != in[field] {
			t.Fatal("wrong source", field)
		}
	}
	if answer["amount_centavos"] != float64(12345) || answer["entity_revision"] != float64(in["entity_revision"].(int)) ||
		answer["establishment_revision"] != float64(in["establishment_revision"].(int)) ||
		answer["issuance"] != "BLOCKED" || answer["reserved"] != false || answer["signed"] != false ||
		answer["environment"] != float64(2) || answer["layout"] != "1.02" {
		t.Fatal("preview changed value, revision or authority")
	}
	raw, _ := answer["xml"].(string)
	if answer["sha256"] != fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) || strings.Contains(raw, "Signature") || strings.Contains(raw, "Synthetic preview company") {
		t.Fatal("unexpected signed, overexposed or corrupted DPS")
	}
	for _, v := range []string{`<infDPS Id="DPS51079252` + cnpj + `00012000000000000051">`, "<tpAmb>2</tpAmb>",
		"<prest><CNPJ>" + cnpj + "</CNPJ>", "<toma><CNPJ>" + previewBuyer + "</CNPJ>", "<vServ>123.45</vServ>",
		"<xDescServ>Synthetic &lt;service&gt; &amp; test</xDescServ>", "<pTotTribSN>0.00</pTotTribSN>"} {
		if strings.Count(raw, v) != 1 {
			t.Fatal("unsigned DPS did not bind to the reviewed service")
		}
	}
}

func TestFiscalPreviewPrivate(t *testing.T) {
	x := expenseSplitFixture(t)
	in := previewInput(t, x)
	x.call(t, x.finance, fiscalCashRecord, map[string]any{"operation_id": onboardingID(t), "schema_version": 1, "revision": 1, "kind": "SETTLE",
		"entry_id": in["sale_id"], "amount_centavos": 2345, "method": "PIX", "reference": "SYNTHETIC-4201"}, 200, "", "")
	before := matrixPrivateState(t, x.deviceFixtureState)
	checkPreview(t, x, in, previewProvider)
	checkPreview(t, x, in, previewProvider)
	if matrixPrivateState(t, x.deviceFixtureState) != before {
		t.Fatal("preview changed private business state")
	}
	view := x.call(t, x.owner, "/fiscal/overview/read", map[string]any{}, 200, "", "")
	if len(view["entries"].([]any)) != 1 || len(view["drafts"].([]any)) != 1 {
		t.Fatal("preview mutated the journal")
	}
	// Count leading and trailing whitespace, including chunked requests.
	for _, tc := range []struct {
		size, status int
		code         string
	}{{8192, 200, ""}, {8193, 400, "MALFORMED"}} {
		matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+fiscalPreview, in, tc.status, tc.code, "", func(r *http.Request) {
			b, err := io.ReadAll(r.Body)
			if err != nil || len(b) >= tc.size {
				t.Fatal("invalid synthetic request length")
			}
			r.Body = io.NopCloser(strings.NewReader(" " + string(b) + strings.Repeat(" ", tc.size-len(b)-1)))
			r.ContentLength = -1
		})
	}
	for _, header := range []string{"Origin", "X-CSRF", "Cookie"} {
		matrixCall(t, x.deviceFixtureState, x.router, x.owner, x.base+fiscalPreview, in, 401, "UNAUTHENTICATED", "", func(r *http.Request) { r.Header.Del(header) })
	}
	x.call(t, x.finance, fiscalPreview, in, 403, "FORBIDDEN", "org.legal_entity.manage")
	x.call(t, x.as(t, "DRIVER", "ORG"), fiscalPreview, in, 403, "FORBIDDEN", "fiscal.ledger.manage")
	change := func(field string, value any) map[string]any { bad := maps.Clone(in); bad[field] = value; return bad }
	for _, field := range []string{"sale_id", "draft_id", "legal_entity_id", "establishment_id"} {
		x.call(t, x.owner, fiscalPreview, change(field, onboardingID(t)), 404, "NOT_FOUND", "")
	}
	person := x.call(t, x.owner, "/legal-entities/create", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "kind": "NATURAL_PERSON", "legal_name": "Synthetic private party",
		"identifier": syntheticLegalCPF(24), "purpose": "VERIFICATION_AND_AGREEMENTS",
	}, 201, "", "")
	x.call(t, x.owner, fiscalPreview, change("legal_entity_id", person["legal_entity_id"]), 404, "NOT_FOUND", "")
	for _, field := range []string{"entity_revision", "establishment_revision"} {
		x.call(t, x.owner, fiscalPreview, change(field, 2), 409, "CONFLICT", "")
	}
	for field, value := range map[string]any{"provider_cnpj": previewProvider, "amount_centavos": 1, "xml": "<DPS/>", "buyer_name": nil} {
		x.call(t, x.owner, fiscalPreview, change(field, value), 400, "MALFORMED", "")
	}
	for field, value := range map[string]any{"buyer_cnpj": previewProvider, "service_code": "990001", "issue_city": "5103403", "issued_at": "2099-12-31T12:00:00-04:00"} {
		x.call(t, x.owner, fiscalPreview, change(field, value), 422, "VALIDATION_FAILED", "")
	}
	// B-BR-FIS-104. The refusal names the code that is missing, also before the duty.
	partialCodes := change("nbs", "120012000")
	partialCodes["operation"], partialCodes["cst"] = "050101", "000"
	x.call(t, x.owner, fiscalPreview, partialCodes, 422, "VALIDATION_FAILED", "classification:REQUIRED")
	// The same IDs cannot be used under another company's authenticated session.
	other := x.deviceFixtureState
	other.legalFixtureState = legalFixtureFor(t, x.f, x.onboarding, x.actor, x.flags)
	if _, _, err := other.onboarding.Repository.ActivateOrganization(t.Context(), other.scope, other.actor, other.member, onboardingID(t), 1); err != nil {
		t.Fatal("activate second company")
	}
	owner := matrixNewPerson(t, other, x.router)
	matrixAssign(t, other, owner, "OWNER", "ORG", "ACTIVE")
	base := "/v1/orgs/" + other.scope.OrgID().String()
	foreign := matrixCall(t, other, x.router, owner, base+"/legal-entities/create", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "kind": "COMPANY", "legal_name": "Synthetic other",
		"identifier": "ZZOTHER0000104", "establishment": map[string]any{"municipality_code": "5107925"},
	}, 201, "", "", nil)
	swapped := maps.Clone(in)
	swapped["legal_entity_id"], swapped["establishment_id"] = foreign["legal_entity_id"], foreign["establishment_id"]
	x.call(t, x.owner, fiscalPreview, swapped, 404, "NOT_FOUND", "")
	matrixCall(t, other, x.router, owner, base+fiscalPreview, swapped, 404, "NOT_FOUND", "", nil)
	matrixAssign(t, x.deviceFixtureState, x.owner, "FINANCE", "ORG", "ACTIVE")
	x.call(t, x.owner, fiscalPreview, in, 403, "FORBIDDEN", "org.legal_entity.manage")
}

// B-BR-FIS-264 to 268. A variant reads the same records under the same guards
// and leaves no trace of the buyer.
func TestFiscalPreviewVariant(t *testing.T) {
	x := expenseSplitFixture(t)
	in := previewInput(t, x)
	person := syntheticLegalCPF(31)
	wide := func(cnpj, city, cpf string, rate int, discount int64) map[string]any {
		v := maps.Clone(in)
		v["profile"], v["buyer_cnpj"], v["buyer_city"] = "DOMESTIC_SIMPLES_SERVICE_V1", cnpj, city
		v["variant"] = map[string]any{"buyer_cpf": cpf, "iss_withheld_basis_points": rate, "unconditional_discount_centavos": discount}
		return v
	}
	before := matrixPrivateState(t, x.deviceFixtureState)
	schema := x.document.Components.Schemas["EnterpriseFiscalPreview"].Value
	for name, tc := range map[string]struct {
		body map[string]any
		want []string
	}{
		"person":     {wide("", "5107925", person, 0, 0), []string{"<toma><CPF>" + person + "</CPF>", "<tpRetISSQN>1</tpRetISSQN></tribMun>"}},
		"other city": {wide(previewBuyer, "3550308", "", 0, 0), []string{"<toma><CNPJ>" + previewBuyer + "</CNPJ>", "<cMun>3550308</cMun>", "<cLocPrestacao>5107925</cLocPrestacao>"}},
		"withheld":   {wide(previewBuyer, "5107925", "", 201, 0), []string{"<tpRetISSQN>2</tpRetISSQN><pAliq>2.01</pAliq>"}},
		"discount":   {wide(previewBuyer, "5107925", "", 0, 345), []string{"<vDescCondIncond><vDescIncond>3.45</vDescIncond></vDescCondIncond>"}},
	} {
		answer := x.call(t, x.owner, fiscalPreview, tc.body, 200, "", "")
		raw, _ := answer["xml"].(string)
		if schema.VisitJSON(answer) != nil || len(answer) != 15 || answer["amount_centavos"] != float64(12345) || answer["signed"] != false ||
			answer["sha256"] != fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) || !strings.Contains(raw, "<vServ>123.45</vServ>") {
			t.Fatal("variant changed the ledger amount or the response shape: ", name)
		}
		for _, v := range tc.want {
			if strings.Count(raw, v) != 1 {
				t.Fatal("missing variant field: ", name)
			}
		}
		x.call(t, x.finance, fiscalPreview, tc.body, 403, "FORBIDDEN", "org.legal_entity.manage")
		foreign := maps.Clone(tc.body)
		foreign["legal_entity_id"] = onboardingID(t)
		x.call(t, x.owner, fiscalPreview, foreign, 404, "NOT_FOUND", "")
	}
	if matrixPrivateState(t, x.deviceFixtureState) != before {
		t.Fatal("variant changed private business state")
	}
	ordinary := wide(previewBuyer, "5107925", "", 201, 0)
	ordinary["profile"] = "DOMESTIC_B2B_SIMPLIFIED"
	missing := wide(previewBuyer, "3550308", "", 0, 0)
	delete(missing, "variant")
	for name, body := range map[string]map[string]any{
		"changes nothing": wide(previewBuyer, "5107925", "", 0, 0), "ordinary profile": ordinary, "no object": missing,
		"unknown city": wide(previewBuyer, "3550309", "", 0, 0), "person withholds": wide("", "5107925", person, 201, 0),
		"withheld away": wide(previewBuyer, "3550308", "", 201, 0), "whole amount": wide(previewBuyer, "5107925", "", 0, 12345),
		"provider buys": wide(previewProvider, "5107925", "", 0, 1), "two buyers": wide(previewBuyer, "5107925", person, 0, 0),
	} {
		if answer := x.call(t, x.owner, fiscalPreview, body, 422, "VALIDATION_FAILED", ""); strings.Contains(fmt.Sprint(answer), person) {
			t.Fatal("refusal repeats the buyer: ", name)
		}
	}
	null := wide("", "5107925", person, 0, 0)
	null["variant"] = nil
	x.call(t, x.owner, fiscalPreview, null, 400, "MALFORMED", "")
}

func TestFiscalPreviewCurrentSource(t *testing.T) {
	x := expenseSplitFixture(t)
	entity, home := previewCompany(t, x)
	parent := "/legal-entities/" + entity
	branch := x.call(t, x.owner, parent+"/establishments/create", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "revision": 1,
		"cnpj": previewBranch, "declared_role": "BRANCH", "municipality_code": "5107925"}, 201, "", "")
	x.call(t, x.owner, "/fiscal/establishments/default", map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "establishment_id": home}, 200, "", "")
	in := previewInputAt(t, x, entity, branch["establishment_id"].(string))
	checkPreview(t, x, in, previewBranch)
	// B-BR-FIS-209. The other establishment did not make this sale, and a
	// variant (B-BR-FIS-264) follows the same rule.
	wide := maps.Clone(in)
	wide["profile"] = "DOMESTIC_SIMPLES_SERVICE_V1"
	wide["variant"] = map[string]any{"buyer_cpf": "", "iss_withheld_basis_points": 0, "unconditional_discount_centavos": 345}
	x.call(t, x.owner, fiscalPreview, wide, 200, "", "")
	for _, body := range []map[string]any{in, wide} {
		elsewhere := maps.Clone(body)
		elsewhere["establishment_id"] = home
		x.call(t, x.owner, fiscalPreview, elsewhere, 404, "NOT_FOUND", "")
	}
	edit := func(rev int, city string) {
		x.call(t, x.owner, parent+"/establishments/"+in["establishment_id"].(string)+"/change", map[string]any{"schema_version": 1, "operation_id": onboardingID(t),
			"revision": rev, "declared_role": "BRANCH", "municipality_code": city}, 200, "", "")
	}
	edit(1, "5103403")
	in["establishment_revision"] = 2
	x.call(t, x.owner, fiscalPreview, in, 422, "VALIDATION_FAILED", "")
	edit(2, "5107925")
	x.call(t, x.owner, fiscalPreview, in, 409, "CONFLICT", "")
	in["establishment_revision"] = 3
	checkPreview(t, x, in, previewBranch)
	x.call(t, x.finance, fiscalPost, map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "RETURN", "original_id": in["sale_id"]}, 200, "", "")
	x.call(t, x.owner, fiscalPreview, in, 404, "NOT_FOUND", "")
}

func TestFiscalPreviewPilotDatabaseFlag(t *testing.T) {
	x := expenseSplitFixture(t)
	in := previewInput(t, x)
	checkPreview(t, x, in, previewProvider)
	merchandise := goodsAt(t, x, "55", in["legal_entity_id"].(string), in["establishment_id"].(string))
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	verifyGoodsResponse(t, x, merchandise, x.call(t, x.owner, goodsPath, merchandise, 200, "", ""))
	// Only the disposable fixture owner supplies pilot consent.
	ctx := t.Context()
	tx, err := x.f.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role='replica'"); err != nil {
		t.Fatal(err)
	}
	tag, err := tx.Exec(ctx, "UPDATE org_onboarding_commands SET terms_kind='PILOT',terms_version=$1,terms_digest=$2 WHERE kind='CREATED' AND org_id=$3", d.PilotTermsVersion, d.PilotTermsDigest, x.scope.OrgID().String())
	if err != nil || tag.RowsAffected() != 1 || tx.Commit(ctx) != nil {
		t.Fatal("pilot fixture")
	}
	x.call(t, x.owner, fiscalPreview, in, 403, "FORBIDDEN", "org.legal_entity.manage")
	x.call(t, x.owner, goodsPath, merchandise, 403, "FORBIDDEN", "org.legal_entity.manage")
	// Even if the caller lacks the gateway's pilot marker, check the
	// organization's declaration inside the provider transaction.
	g, p := previewAuthority(x)
	err = database.WithOrgTx(ctx, x.f.Runtime, x.scope, func(tx pgx.Tx) error {
		got, err := g.FiscalProviderTx(ctx, tx, p, in["establishment_id"].(string))
		if got != (fiscal.Provider{}) {
			return errors.New("pilot provider exposed")
		}
		return err
	})
	if !errors.Is(err, fiscal.ErrLegalDenied) {
		t.Fatal("pilot was not denied by the locked root")
	}
}

// B-BR-FIS-027. A legal edit must wait until the preview transaction ends.
func TestFiscalPreviewProviderLock(t *testing.T) {
	x := expenseSplitFixture(t)
	in := previewInput(t, x)
	entity, establishment := in["legal_entity_id"].(string), in["establishment_id"].(string)
	ctx := t.Context()
	g, p := previewAuthority(x)
	pool := x.f.RuntimePool(t, 2)
	writeLock := func() error {
		return database.WithOrgTx(ctx, pool, x.scope, func(tx pgx.Tx) error {
			var id string
			return tx.QueryRow(ctx, "SELECT org_id::text FROM organizations WHERE org_id=$1 FOR UPDATE NOWAIT", x.scope.OrgID().String()).Scan(&id)
		})
	}
	err := database.WithOrgTx(ctx, pool, x.scope, func(tx pgx.Tx) error {
		got, err := g.FiscalProviderTx(ctx, tx, p, establishment)
		if err != nil {
			return err
		}
		if got.EntityID != entity || got.EstablishmentID != establishment || got.CNPJ != previewProvider || got.City != "5107925" || got.EntityRevision != 1 || got.EstablishmentRevision != 1 {
			return errors.New("wrong provider snapshot")
		}
		if linkSQLState(writeLock()) != "55P03" {
			return errors.New("organization lock not retained")
		}
		return nil
	})
	if err != nil || writeLock() != nil {
		t.Fatal("provider read did not serialize with legal changes")
	}
	p.Scope = x.f.Organizations[1].Scope(t)
	if err := database.WithOrgTx(ctx, pool, x.scope, func(tx pgx.Tx) error {
		_, err := g.FiscalProviderTx(ctx, tx, p, establishment)
		return err
	}); err == nil {
		t.Fatal("caller changed the transaction scope")
	}
	// A real deferred reference keeps the establishment after withdrawal.
	// The new state must conceal the provider before comparing revisions.
	if _, err := x.f.Admin.Exec(ctx, `CREATE TABLE synthetic_preview_refs (
		org_id uuid NOT NULL, establishment_id uuid NOT NULL,
		FOREIGN KEY(org_id,establishment_id) REFERENCES org_establishments(org_id,id)
		DEFERRABLE INITIALLY DEFERRED)`); err != nil {
		t.Fatal("reference fixture")
	}
	if _, err := x.f.Admin.Exec(ctx, `INSERT INTO synthetic_preview_refs(org_id,establishment_id) VALUES($1,$2)`, x.scope.OrgID().String(), establishment); err != nil {
		t.Fatal("establishment reference")
	}
	withdrawn := x.call(t, x.owner, "/legal-entities/"+entity+"/withdraw", map[string]any{
		"schema_version": 1, "operation_id": onboardingID(t), "revision": 1,
	}, 200, "", "")
	if withdrawn["state"] != "REVOKED" {
		t.Fatal("fixture must retain revoked declaration")
	}
	x.call(t, x.owner, fiscalPreview, in, 404, "NOT_FOUND", "")
}
