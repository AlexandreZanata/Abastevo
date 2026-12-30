package apicontract

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/archive"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/getkin/kin-openapi/openapi3"
)

// B-BR-FIS-251 and 253. The stored documents have closed shapes, and what the
// server writes is what the contract publishes.
func TestFiscalArchiveContract(t *testing.T) {
	type obj = map[string]any
	doc := loadSpec(t)
	check := func(name string, valid bool, body obj) {
		t.Helper()
		schema := doc.Components.Schemas["EnterpriseFiscalArchive"+name]
		if schema == nil || schema.Value == nil {
			t.Fatal("missing archive schema", name)
		}
		if (schema.Value.VisitJSON(body) == nil) != valid {
			t.Fatalf("%s expected valid=%v for %.200v", name, valid, body)
		}
	}
	strict := func(name string, valid obj, rejected map[string][]any) {
		t.Helper()
		check(name, true, valid)
		for key := range valid {
			missing := maps.Clone(valid)
			delete(missing, key)
			check(name, false, missing)
		}
		for key, values := range rejected {
			for _, v := range values {
				bad := maps.Clone(valid)
				bad[key] = v
				check(name, false, bad)
			}
		}
	}
	const id = "7b0e2a54-0000-4000-8000-000000002401"
	const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	other := []any{"someone"}
	strict("ListRequest", obj{"month": "2026-12"}, map[string][]any{"month": {"", "2026-13", "2026-12-01", nil}, "cursor": {"", strings.Repeat("x", 2049)}, "org_id": other})
	strict("OpenRequest", obj{"document_id": id}, map[string][]any{"document_id": {"", "7", nil}, "path": other})
	strict("Hold", obj{"schema_version": 1.0, "operation_id": id, "document_id": id, "action": "PLACE", "reason": "TAX_AUDIT", "expected_hold_revision": 0.0},
		map[string][]any{"schema_version": {2.0}, "action": {"DELETE", ""}, "reason": {"Case 123 of a person", ""}, "expected_hold_revision": {-1.0, 0.5}, "note": other})
	strict("Document", obj{"document_id": id, "model": "NFSE", "series": 1.0, "number": 7.0, "starts_on": "2026-12-22", "sha256": digest, "bytes": 1.0, "hold_revision": 0.0, "retention_state": "NO_TERM"},
		map[string][]any{"model": {"57"}, "retention_state": {"DELETED"}, "sha256": {strings.ToUpper(digest)}, "bytes": {0.0, 1048577.0}, "customer": other})
	for state, valid := range map[archive.State]bool{archive.Held: true, archive.NoTerm: true, archive.Kept: true, archive.TermEnded: true, "EXPIRED": false} {
		check("Document", valid, obj{"document_id": id, "model": "55", "series": 1.0, "number": 7.0, "starts_on": "2026-12-22", "sha256": digest, "bytes": 1.0, "hold_revision": 0.0, "retention_state": string(state), "retention_until": "2032-01-22"})
	}

	operation := func(action string) *openapi3.Operation {
		return doc.Paths.Value("/v1/orgs/{org_id}/fiscal/archive/" + action).Post
	}
	decode := func(media *openapi3.MediaType, dst any) {
		t.Helper()
		raw, err := json.Marshal(media.Example)
		if err != nil || httpapi.DecodeJSON(raw, dst) != nil {
			t.Fatal("archive example incompatible with the server")
		}
		rendered, err := json.Marshal(dst)
		var body obj
		if err != nil || json.Unmarshal(rendered, &body) != nil || media.Schema.Value.VisitJSON(body) != nil {
			t.Fatal("archive answer drift")
		}
	}
	var page fiscal.ArchivePage
	decode(operation("list").Responses.Value("200").Value.Content.Get("application/json"), &page)
	var file fiscal.ArchivedFile
	decode(operation("open").Responses.Value("200").Value.Content.Get("application/json"), &file)
	object, err := fiscal.ArchiveObjectFor(file.ID, []byte(file.XML))
	if err != nil || object.SHA256 != file.SHA256 {
		t.Fatal("the example digest is not of the example content", err)
	}
	for _, model := range []string{"55", "65", "NFSE"} {
		file.Name = fiscal.ArchivedDocument{ID: file.ID, Model: model, Series: 99999, Number: 999999999999999}.FileName()
		raw, err := json.Marshal(file)
		var body obj
		if err != nil || json.Unmarshal(raw, &body) != nil {
			t.Fatal(err)
		}
		check("File", true, body)
	}
	if text := file.String() + file.GoString(); strings.Contains(text, file.XML) {
		t.Fatal("content of a document can reach a log")
	}
}
