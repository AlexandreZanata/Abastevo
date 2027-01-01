//go:build integration

package adapters_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// exported runs one export and answers its job and its file.
func (x payableState) exported(t *testing.T, kind string, parameters map[string]any) (map[string]any, []byte) {
	t.Helper()
	request := x.ask(t, x.owner, "/reports/exports/request", advanceCommand(t, 0, map[string]any{"kind": kind, "parameters": parameters}), 202, "")["export"].(map[string]any)
	if request["manifest"] != nil {
		t.Fatal("a queued export states a basis", request)
	}
	if found, err := x.amends.dispatcher.RunOnce(t.Context()); err != nil || !found {
		t.Fatal("export worker", found, err)
	}
	path := "/reports/exports/" + request["export_id"].(string)
	job := x.ask(t, x.owner, path+"/read", map[string]any{}, 200, "")
	if err := x.schemas["EnterpriseExportView"].Value.VisitJSON(job); err != nil {
		t.Fatal(path, "violates its contract", err, job)
	}
	grant := x.ask(t, x.owner, path+"/access", map[string]any{}, 200, "")
	content := x.ask(t, x.owner, path+"/content", map[string]any{"capability": grant["capability"]}, 200, "")
	raw, err := base64.StdEncoding.DecodeString(content["content_base64"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return job, raw
}

// BR-RPT-007: the accounting file is one bare table, so its manifest comes
// with the job and states who asked, when, for which period and on what basis.
func TestAccountingFileComesWithItsManifest(t *testing.T) {
	x := payableHTTP(t)
	fueling, _ := x.fuel(t, "40000", "184200000", "PIX")
	day := x.value(t, `SELECT reporting_day::text FROM org_expenses WHERE org_id=$1 AND fueling_id=$2`, fueling)
	parameters := map[string]any{"period_start": day, "period_end": day, "basis": "COMPETENCE", "layout_version": 1}
	job, file := x.exported(t, "fin.accounting_competence.csv", parameters)
	manifest, ok := job["manifest"].(map[string]any)
	if !ok {
		t.Fatal("the accounting file has no manifest", job)
	}
	sum := sha256.Sum256(file)
	table := manifest["files"].([]any)[0].(map[string]any)
	if table["name"] != "accounting_competence.csv" || table["sha256"] != hex.EncodeToString(sum[:]) || table["bytes"] != float64(len(file)) || table["rows"] != float64(1) {
		t.Fatal("the manifest does not describe this file", table)
	}
	filters, _ := json.Marshal(manifest["filters"])
	wanted, _ := json.Marshal(parameters)
	name, zone := x.value(t, `SELECT display_name FROM organizations WHERE org_id=$1`), x.value(t, `SELECT time_zone FROM organizations WHERE org_id=$1`)
	generated, err := time.Parse(time.RFC3339Nano, manifest["generated_at"].(string))
	if err != nil || generated.Before(x.opensAt(t, job["as_of"])) || string(filters) != string(wanted) {
		t.Fatal("when it was made and what was asked", manifest)
	}
	for field, want := range map[string]any{"schema": "orgexport.accounting.v1", "kind": "fin.accounting_competence.csv", "export_id": job["export_id"], "organization_id": x.org, "organization_name": name,
		"organization_time_zone": zone, "requester_membership_id": x.owner.member, "as_of": job["as_of"], "review_basis": "APPROVED_ONLY", "review_basis_label": "somente aprovados", "row_count": float64(1)} {
		if manifest[field] != want {
			t.Errorf("%s: %v, want %v", field, manifest[field], want)
		}
	}
	method := manifest["indicator_methods"].([]any)[0].(map[string]any)
	if method["indicator"] != "IND-008" || method["method_version"] != x.amends.kpis(t, map[string]any{"dimension": "ORG"})["IND-008"]["method_version"] {
		t.Fatal("the version of the indicator that adds these rows", method)
	}
	columns := []string{}
	for _, raw := range manifest["columns"].([]any) {
		columns = append(columns, raw.(map[string]any)["name"].(string))
	}
	header, _, _ := strings.Cut(strings.TrimPrefix(string(file), "\ufeff"), "\n")
	if strings.Join(columns, ",") != header {
		t.Fatal("the columns of the manifest and of the file", columns, header)
	}

	// The cash file has settled statements, which no indicator adds up.
	job, _ = x.exported(t, "fin.accounting_cash.csv", map[string]any{})
	cash := job["manifest"].(map[string]any)
	if cash["kind"] != "fin.accounting_cash.csv" || cash["review_basis_label"] != "somente faturas liquidadas" || cash["indicator_methods"] != nil || cash["row_count"] != float64(0) {
		t.Fatal("the cash file", cash)
	}
	for _, raw := range x.ask(t, x.owner, "/reports/exports/list", map[string]any{}, 200, "")["items"].([]any) {
		if item := raw.(map[string]any); item["manifest"] == nil {
			t.Fatal("the list of exports lost the manifest", item)
		}
	}

	// A file that states its basis inside has no second manifest.
	job, file = x.exported(t, "org.full_export.zip", map[string]any{})
	if job["manifest"] != nil {
		t.Fatal("a package has its manifest inside", job["manifest"])
	}
	zr, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	entry, err := zr.Open("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	inside := map[string]any{}
	if err := json.NewDecoder(entry).Decode(&inside); err != nil {
		t.Fatal(err)
	}
	if inside["organization_time_zone"] != zone || inside["review_basis_label"] != "inclui pendentes" || inside["filters"] == nil {
		t.Fatal("the basis of the package", inside)
	}
	// BR-RPT-012: until the package is complete, it says what it does not hold.
	missing, _ := inside["missing_categories"].([]any)
	for _, category := range []string{"employees", "assets", "trips", "fuelings", "documents", "expenses"} {
		if !slices.Contains(missing, any(category)) {
			t.Fatal("the package does not declare the missing category", category, missing)
		}
	}
}

func (x payableState) opensAt(t *testing.T, raw any) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339Nano, raw.(string))
	if err != nil {
		t.Fatal(err)
	}
	return at
}
