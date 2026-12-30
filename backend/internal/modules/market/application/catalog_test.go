package application

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

const metadata = `{"version":1,"month":"2026-01","reviewed":"2026-02-12","areas":1,"total":0,"sources":[{"id":"test"}]}`
const emptyRanking = `{"top":[],"other":0,"unknown":0}`
const document = `{"id":"BR","month":"2026-01","total":0,"name":"Brasil","uf":"BR",
  "history":{"2025-12":null,"2026-01":0},"monthly":null,"annual":null,
  "types":[{"name":"Teste","count":0,"percent":null}],"modelTotal":0,
  "brands":` + emptyRanking + `,"models":` + emptyRanking + `,
  "source":"https://www.gov.br/transportes/test","modelSource":"https://dados.transportes.gov.br/dataset/test"}`

func testFiles(t *testing.T, manifest, area string) (fstest.MapFS, string) {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	fmt.Fprintf(w, `{"metadata":%s,"places":{"BR":%s}}`, metadata, area)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
	key := "data/" + sum + ".json.gz"
	return fstest.MapFS{
		"data/manifest.json": {Data: []byte(strings.TrimSuffix(manifest, "}") + `,"sha256":"` + sum + `"}`)},
		key:                  {Data: buf.Bytes()},
	}, key
}

func TestEditionIntegrity(t *testing.T) {
	lookup, err := Open(fstest.MapFS{})
	if err != nil || lookup("BR") != nil {
		t.Fatal("missing edition", err)
	}
	files, key := testFiles(t, metadata, document)
	if _, err := Open(fstest.MapFS{"data/manifest.json": files["data/manifest.json"]}); err == nil {
		t.Fatal("accepted missing file")
	}
	lookup, err = Open(files)
	if err != nil || string(lookup("BR")) != document || lookup("XX") != nil {
		t.Fatal(err)
	}
	files[key].Data = files[key].Data[:50]
	if _, err := Open(files); err == nil {
		t.Fatal("accepted corrupt content")
	}
}

func TestParallelValidationRejectsAnyBadArea(t *testing.T) {
	manifest := edition{Version: 1, Month: "2026-01", Total: 0}
	places := map[string]json.RawMessage{}
	for _, uf := range []string{"BR", "AM", "AC", "MT", "PA", "BA", "SP", "RJ", "ES"} {
		places[uf] = json.RawMessage(strings.ReplaceAll(document, `"BR"`, `"`+uf+`"`))
	}
	if !validatePlaces(places, manifest) {
		t.Fatal("rejected a balanced edition")
	}
	for key, valid := range places {
		places[key] = json.RawMessage(strings.Replace(string(valid), `"count":0`, `"count":1`, 1))
		if validatePlaces(places, manifest) {
			t.Fatalf("accepted a broken distribution in %s", key)
		}
		places[key] = valid
	}
}

func TestInvalidGzipSizeWithMatchingDigest(t *testing.T) {
	files, key := testFiles(t, metadata, document)
	archive := files[key]
	archive.Data[len(archive.Data)-4] ^= 1
	sum := fmt.Sprintf("%x", sha256.Sum256(archive.Data))
	files["data/"+sum+".json.gz"] = archive
	files["data/manifest.json"].Data = []byte(strings.TrimSuffix(metadata, "}") + `,"sha256":"` + sum + `"}`)
	if _, err := Open(files); err == nil {
		t.Fatal("accepted incorrect gzip size")
	}
}

func TestReviewCannotCarryOverToDifferentBytes(t *testing.T) {
	valid, key := testFiles(t, metadata, document)
	pin := fmt.Sprintf("%x", sha256.Sum256(valid["data/manifest.json"].Data))
	other, _ := testFiles(t, metadata, strings.Replace(document, `"count":0`, `"count":1`, 1))
	if _, err := readEdition(other, pin); err == nil {
		t.Fatal("another edition reused a prior review")
	}
	valid[key].Data[0] ^= 1
	if _, err := readEdition(valid, pin); err == nil || err.Error() != "fleet digest mismatch" {
		t.Fatal("corrupt archive passed the reviewed manifest check", err)
	}
}

func TestRejectMismatchedProvenanceOrIncompleteResponse(t *testing.T) {
	for _, changed := range []string{
		strings.Replace(metadata, "2026-02-12", "2026-02-13", 1),
		strings.Replace(metadata, "test", "another source", 1),
	} {
		files, _ := testFiles(t, changed, document)
		if _, err := Open(files); err == nil {
			t.Fatal("accepted mismatched provenance")
		}
	}
	for name, area := range map[string]string{
		"minimal":               `{"id":"BR","month":"2026-01","total":0}`,
		"absent change":         strings.Replace(document, `"monthly":null,`, "", 1),
		"incomplete change":     strings.Replace(document, `"monthly":null`, `"monthly":{"delta":1}`, 1),
		"unknown annual base":   strings.Replace(document, `"count":0`, `"count":0,"previous":0`, 1),
		"broken annual total":   strings.NewReplacer(`"count":0`, `"count":0,"previous":1`, `"2025-12":null`, `"2025-01":0`).Replace(document),
		"partial annual":        strings.NewReplacer(`"name":"Teste"`, `"name":"A","previous":0,"count":0,"percent":null},{"name":"Teste"`, `"2025-12":null`, `"2025-01":0`).Replace(document),
		"wrong history":         strings.Replace(document, `"2026-01":0`, `"2026-01":1`, 1),
		"missing count":         strings.Replace(document, `"count":0,`, "", 1),
		"incorrect model total": strings.Replace(document, `"modelTotal":0`, `"modelTotal":1`, 1),
		"missing ranking":       strings.Replace(document, emptyRanking, "null", 1),
		"missing top":           strings.Replace(document, `"top":[]`, `"top":null`, 1),
		"untrusted source":      strings.Replace(document, "www.gov.br/", "www.gov.br.invalid/", 1),
	} {
		files, _ := testFiles(t, metadata, area)
		if _, err := Open(files); err == nil {
			t.Error("accepted", name)
		}
	}
}
