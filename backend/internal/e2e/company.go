package e2e

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"time"

	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
)

// Company is a person signed in to the Empresas panel in a browser.
type Company struct {
	*Client
	Account *Account
	org     string
}

// NewCompany exchanges the account session for the cookie of the panel.
func NewCompany(t T, target *Target) *Company {
	t.Helper()
	account := NewAccount(t, target, "")
	c := &Company{Client: NewClient(t, target), Account: account}
	c.Header.Set("Origin", "https://"+target.Stack.Host)
	answer := c.Post("/v1/org-access/session/login", account.Session()).Want(http.StatusOK)
	c.Header.Set("X-CSRF", answer.Text("csrf_token"))
	cookies := (&http.Response{Header: answer.Header}).Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-empresas-session" || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatalf("sign-in set the cookies %v", answer.Header.Values("Set-Cookie"))
	}
	c.Header.Set("Cookie", cookies[0].Name+"="+cookies[0].Value)
	return c
}

// write sends one command under its own operation id.
func (c *Company) write(path string, body Body) Answer {
	c.t.Helper()
	return c.Post(path, Body{"schema_version": 1, "operation_id": NewID(c.t)}.With(body))
}

// open registers a pilot company, which the owner of Abastevo approves.
func (c *Company) open(owner *Admin, name string) (unit string) {
	c.t.Helper()
	created := c.write("/v1/org-access/organizations/create", Body{"name": name, "time_zone": "America/Cuiaba", "kinds": []string{"OTHER"}, "unit_name": "Matriz",
		"terms": Body{"version": organization.PilotTermsVersion, "digest": organization.PilotTermsDigest, "accepted": true}}).Want(http.StatusCreated)
	c.org = "/v1/orgs/" + created.Text("organization_id")
	c.write(c.org+"/units/create", Body{"name": "Filial", "code": "FILIAL"}).Want(http.StatusForbidden).Is("error.code", "ENTITLEMENT_REQUIRED")
	owner.change("/v1/admin/organizations/"+created.Text("organization_id")+"/approve", Body{"schema_version": 1, "revision": 1}).Want(http.StatusOK)
	c.write(c.org+"/organization/activate", Body{"revision": 1}).Want(http.StatusOK)
	return created.Text("unit_id")
}

// companyExport is a fleet manager who opens a company, registers a vehicle
// and downloads the register, which nobody else can reach.
func companyExport(t T, target *Target) {
	owner := NewAdmin(t, target)
	fleet, rival := NewCompany(t, target), NewCompany(t, target)
	unit := fleet.open(owner, "Frota Ensaio")
	rival.open(owner, "Frota Vizinha")

	vehicle := Body{"kind": "VEHICLE", "name": "Caminhão Ensaio", "fleet_number": "E2E-01", "plate": "", "serial_number": "",
		"usage_basis": "DISTANCE", "unit_id": unit, "category": Body{"new_label": "Caminhões"},
		"tanks": []any{Body{"role": "MAIN", "capacity_milli": "275000", "products": []string{"DIESEL_S10"}}}}
	// The declaration of a pilot keeps plates out of the system.
	fleet.write(fleet.org+"/fleet/assets/create", vehicle.With(Body{"plate": "ENS1A23"})).Want(http.StatusBadRequest).Is("error.code", "MALFORMED")
	asset := fleet.write(fleet.org+"/fleet/assets/create", vehicle).Want(http.StatusCreated).Text("asset_id")
	fleet.write(fleet.org+"/fleet/assets/"+asset+"/meters/install", Body{"revision": 1, "opening_reading_id": NewID(t), "kind": "ODOMETER", "label": "Hodômetro", "opening_value": "123456",
		"method": "TYPED", "occurred_at": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), "entry_zone": "America/Cuiaba", "device_offset_seconds": -14400}).Want(http.StatusCreated)
	fleet.write(fleet.org+"/fleet/assets/"+asset+"/activate", Body{"revision": 2}).Want(http.StatusOK)

	ask := Body{"schema_version": 1, "operation_id": NewID(t), "kind": "fleet.asset_list.csv", "parameters": Body{}}
	exports := fleet.org + "/reports/exports/"
	stolen := fleet.Request(http.MethodPost, exports+"request", ask)
	stolen.Header.Del("X-CSRF")
	if answer := fleet.Send(stolen); answer.Status != http.StatusForbidden && answer.Status != http.StatusUnauthorized {
		t.Errorf("an export without the page's token: %d %s", answer.Status, answer.Raw)
	}
	export := fleet.Post(exports+"request", ask).Want(http.StatusAccepted).Is("replayed", false).Text("export.export_id")
	fleet.Post(exports+"request", ask).Want(http.StatusAccepted).Is("replayed", true, "export.export_id", export)

	var ready Answer
	Eventually(t, 45*time.Second, "the worker did not produce the export", func() bool {
		ready = fleet.Post(exports+export+"/read", Body{}).Want(http.StatusOK)
		return ready.Text("state") == "READY"
	})
	ready.Is("row_count", 1, "failure_code", nil)
	capability := fleet.Post(exports+export+"/access", Body{}).Want(http.StatusOK).Text("capability")
	file := fleet.Post(exports+export+"/content", Body{"capability": capability}).Want(http.StatusOK).Is("sha256", ready.Text("sha256"), "byte_count", ready.Number("byte_count"))
	raw, err := base64.StdEncoding.DecodeString(file.Text("content_base64"))
	if err != nil || digest(raw) != ready.Text("sha256") {
		t.Fatalf("the file does not match its digest: %v", err)
	}
	row := assetRow(t, raw)
	for column, want := range map[string]string{"asset_id": asset, "plate": "", "fleet_number": "E2E-01", "category_label": "Caminhões", "state": "ACTIVE", "unit_id": unit} {
		if row[column] != want {
			t.Errorf("assets.csv: %s is %q, want %q", column, row[column], want)
		}
	}

	// Another company sees neither the export nor the vehicle, even with the
	// capability in its hands.
	for path, body := range map[string]Body{exports + export + "/read": {}, exports + export + "/content": {"capability": capability}, fleet.org + "/fleet/assets/" + asset + "/read": {}} {
		rival.Post(path, body).Want(http.StatusNotFound).Is("error.code", "NOT_FOUND")
	}
	rival.Post(rival.org+"/reports/exports/"+export+"/content", Body{"capability": capability}).Want(http.StatusNotFound)
}

func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// assetRow reads the only vehicle of an export, by column name.
func assetRow(t T, raw []byte) map[string]string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("export file: %v", err)
	}
	table, err := archive.Open("assets.csv")
	if err != nil {
		t.Fatalf("export file: %v", err)
	}
	defer table.Close()
	text, err := io.ReadAll(table)
	if err != nil {
		t.Fatalf("export file: %v", err)
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(text), "\ufeff")))
	if head, _, _ := strings.Cut(string(text), "\n"); strings.Count(head, ";") > strings.Count(head, ",") {
		reader.Comma = ';'
	}
	rows, err := reader.ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("assets.csv: %v, %d lines: %.400s", err, len(rows), text)
	}
	row := map[string]string{}
	for i, column := range rows[0] {
		row[column] = rows[1][i]
	}
	return row
}
