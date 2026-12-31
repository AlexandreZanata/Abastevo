package portalgen

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// stableRows reads the stable summary as one map for each row.
func stableRows(t *testing.T, out string) []map[string]string {
	t.Helper()
	records, err := csv.NewReader(strings.NewReader(readPortal(t, out, stableSummaryPath))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	rows := []map[string]string{}
	for _, record := range records[1:] {
		row := map[string]string{}
		for i, name := range records[0] {
			row[name] = record[i]
		}
		rows = append(rows, row)
	}
	return rows
}

func manifestOf(t *testing.T, out string) Manifest {
	t.Helper()
	manifest, err := readPortalManifest(out)
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}

func readCatalog(t *testing.T, out string) dataCatalog {
	t.Helper()
	var catalog dataCatalog
	if err := json.Unmarshal([]byte(readPortal(t, out, stableCatalogPath)), &catalog); err != nil {
		t.Fatal(err)
	}
	return catalog
}

func catalogFiles(catalog dataCatalog) map[string]catalogFile {
	files := map[string]catalogFile{}
	for _, set := range catalog.Datasets {
		for _, file := range set.Files {
			files[strings.TrimPrefix(file.URL, seoSite+"/")] = file
		}
	}
	return files
}

func TestStableSummaryRepeatsThePages(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, nil)
	pages, manifest := portalPages(t, out), manifestOf(t, out)
	seen := map[string]bool{}
	for _, row := range stableRows(t, out) {
		if row["survey_start"] != "2026-10-11" || row["survey_end"] != "2026-10-17" || row["source_url"] == "" || row["source_checksum"] == "" {
			t.Errorf("row without its survey or source: %v", row)
		}
		body, ok := pages[strings.TrimPrefix(row["page_url"], seoSite+"/")+"index.html"]
		if !ok {
			t.Fatalf("page_url is not a page: %v", row)
		}
		small := row["station_count"] < "5" && len(row["station_count"]) == 1
		if (row["mean_brl"] == "") != small {
			t.Errorf("mean breaks the minimum sample: %v", row)
		}
		figures := []string{row["min_brl"], row["max_brl"]}
		if row["mean_brl"] != "" {
			figures = append(figures, row["mean_brl"])
		}
		for _, figure := range figures {
			if !strings.Contains(body, "R$ "+strings.Replace(figure, ".", ",", 1)) {
				t.Errorf("%s does not show %s of %v", row["page_url"], figure, row)
			}
		}
		seen[strings.Join([]string{row["geography_level"], row["uf"], row["ibge_code"], row["place_name"], row["fuel"], row["unit"], row["station_count"], row["min_brl"], row["max_brl"], row["mean_brl"], strings.TrimPrefix(row["page_url"], seoSite)}, "|")] = true
	}
	for _, want := range []string{
		"municipality|MT|" + ppCuiaba + "|Cuiabá|GASOLINE_REGULAR|L|6|6.000|6.500|6.250|/precos/gasolina-comum/mt/cuiaba/",
	} {
		if !seen[want] {
			t.Errorf("missing row %s in %v", want, seen)
		}
	}
	if !manifest.StableDownloads {
		t.Error("the manifest does not declare the stable files")
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
}

func TestStableAddressesSurviveANewRelease(t *testing.T) {
	t.Parallel()
	first, second := generatePricePortal(t, nil), filepath.Join(t.TempDir(), "portal")
	snapshot := writePricePagesSnapshot(t, nil)
	for _, name := range []string{"manifest.json", "analytics-v1.json"} {
		rewriteStable(t, snapshot, name, "sha256:price-pages-fixture", "sha256:price-pages-next")
	}
	if _, err := Generate(Options{SnapshotDir: snapshot, OutputDir: second, Indexable: true, SiteURL: seoSite, LandingURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	one, two := readCatalog(t, first), readCatalog(t, second)
	if one.Release == two.Release {
		t.Fatal("the two builds have the same release")
	}
	for name, out := range map[string]string{"first": first, "second": second} {
		catalog, files := readCatalog(t, out), manifestOf(t, out).Files
		listed := catalogFiles(catalog)
		if stable, ok := listed[stableSummaryPath]; !ok || !stable.Stable || stable.SHA256 != "" {
			t.Errorf("%s: stable file %+v", name, stable)
		}
		if catalog.Rights != dataLicenseNote || catalog.UpdatedOn != "2026-10-18" || catalog.Survey == nil || catalog.Survey.End != "2026-10-17" ||
			catalog.Citation != "Fonte: ANP, Levantamento de Preços de Combustíveis, pesquisa de 11/10/2026 a 17/10/2026. Média calculada pelo Abastevo. Disponível em: [endereço da página]. Acesso em: [data]." {
			t.Errorf("%s: catalog %+v", name, catalog)
		}
		hashed := 0
		for _, digest := range files {
			if !strings.HasSuffix(digest.Path, ".csv") || digest.Path == stableSummaryPath {
				continue
			}
			hashed++
			if file := listed[digest.Path]; file.SHA256 != digest.SHA256 || file.Bytes != digest.Bytes || !strings.Contains(digest.Path, catalog.Release) {
				t.Errorf("%s: %s is %+v in the catalog", name, digest.Path, file)
			}
		}
		if hashed < 3 || len(listed) != hashed+1 {
			t.Errorf("%s: %d files in the catalog, %d in the release", name, len(listed), hashed)
		}
		for _, set := range catalog.Datasets {
			if set.Source.Name == "" || !strings.HasPrefix(set.Source.URL, "https://") || set.Rights == "" || set.Title == "" || set.Description == "" {
				t.Errorf("%s: incomplete entry %+v", name, set)
			}
			for _, column := range set.Columns {
				if column.Type == "" || column.Description == "" {
					t.Errorf("%s: column %s of %s has no meaning", name, column.Name, set.ID)
				}
			}
			if set.ID == "pedagios" && (len(set.Files) != 0 || set.Page != seoSite+"/pedagios/" || !strings.Contains(set.Rights, "ODbL")) {
				t.Errorf("%s: toll entry %+v", name, set)
			}
		}
		raw := readPortal(t, out, stableCatalogPath)
		for _, path := range []string{"dados/index.html", "en/data/index.html", "es/datos/index.html"} {
			body := readPortal(t, out, path)
			node := pageGraph(t, path, body)["Dataset"]
			if node["identifier"] != seoSite+"/"+stableCatalogPath || node["dateModified"] != "2026-10-18" || node["variableMeasured"] == nil {
				t.Errorf("%s: Dataset %v", path, node)
			}
			for _, address := range []string{stableSummaryPath, stableCatalogPath} {
				if strings.Count(body, `href="/`+address+`"`) != 1 {
					t.Errorf("%s does not link %s once", path, address)
				}
			}
		}
		if strings.Contains(raw, "/v1/") || strings.Contains(raw, "manifest.json") {
			t.Errorf("%s: the catalog names a file outside it", name)
		}
	}
}

// A program reads a column by its type, so the type must be true of every value
// of every file, and a price written for people must say so.
func TestCatalogTypesMatchTheFiles(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, nil)
	shapes := map[string]*regexp.Regexp{
		"decimal": decimalAmount, "integer": regexp.MustCompile(`^\d+$`), "date": regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`),
		"url": regexp.MustCompile(`^https://`), "text": regexp.MustCompile(``),
	}
	catalog, money := readCatalog(t, out), 0
	for _, set := range catalog.Datasets {
		for _, file := range set.Files {
			records, err := csv.NewReader(strings.NewReader(readPortal(t, out, strings.TrimPrefix(file.URL, seoSite+"/")))).ReadAll()
			if err != nil || len(records[0]) != len(set.Columns) {
				t.Fatalf("%s: %d columns described, header %v, %v", file.URL, len(set.Columns), records[0], err)
			}
			for i, column := range set.Columns {
				shape := shapes[column.Type]
				if shape == nil || records[0][i] != column.Name {
					t.Fatalf("%s: column %d is %+v", file.URL, i, column)
				}
				for _, record := range records[1:] {
					value := record[i]
					if value != "" && !shape.MatchString(value) {
						t.Errorf("%s: %s is not a %s: %q", file.URL, column.Name, column.Type, value)
					}
					if !strings.HasPrefix(value, "R$") {
						continue
					}
					money++
					for _, want := range []string{"“R$”", "vírgula decimal", "amount_milli_brl"} {
						if !strings.Contains(column.Description, want) {
							t.Fatalf("%s has %q and its description does not say %s: %s", column.Name, value, want, column.Description)
						}
					}
				}
			}
		}
	}
	if money == 0 {
		t.Error("no file has a price written for people")
	}
	if !strings.Contains(catalog.Notice, "Nas colunas do tipo decimal, o separador é o ponto.") || strings.Contains(catalog.Notice, "os decimais têm ponto") {
		t.Errorf("notice: %s", catalog.Notice)
	}
}

func TestOwnPathNeedsThisSite(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		address, site, path string
		ok                  bool
	}{
		{seoSite + "/precos/", seoSite, "precos/", true}, {"/precos/", seoSite, "precos/", true}, {seoSite + "/precos/", "", "precos/", true},
		{"https://other.example/precos/", seoSite, "", false}, {seoSite + ".other/precos/", seoSite, "", false}, {"precos/", seoSite, "", false},
	} {
		if path, ok := ownPath(test.address, test.site); ok != test.ok || (ok && path != test.path) {
			t.Errorf("ownPath(%q, %q) = %q, %v", test.address, test.site, path, ok)
		}
	}
}

func TestStableFilesWithoutASurvey(t *testing.T) {
	t.Parallel()
	if got := (&generator{}).dataCatalog("r", nil); got.Survey != nil || got.UpdatedOn != "" ||
		got.Citation != "Fonte: ANP, Levantamento de Preços de Combustíveis. Média calculada pelo Abastevo. Disponível em: [endereço da página]. Acesso em: [data]." {
		t.Errorf("catalog without a survey: %+v", got)
	}
}

func rewriteStable(t *testing.T, out, path, old, replacement string) {
	t.Helper()
	body := readPortal(t, out, path)
	if !strings.Contains(body, old) {
		t.Fatalf("%s lacks %q", path, old)
	}
	if err := os.WriteFile(filepath.Join(out, path), []byte(strings.Replace(body, old, replacement, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func declareStable(t *testing.T, out string, declared bool) {
	t.Helper()
	manifest := manifestOf(t, out)
	manifest.StableDownloads = declared
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "portal-manifest.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyRefusesWrongStableFiles(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(t *testing.T, out string)
		want   string
	}{
		"missing catalog": {func(t *testing.T, out string) {
			for _, path := range []string{"dados/index.html", "en/data/index.html", "es/datos/index.html"} {
				rewriteStable(t, out, path, `href="/`+stableCatalogPath+`"`, `href="/dados/"`)
			}
			if err := os.Remove(filepath.Join(out, stableCatalogPath)); err != nil {
				t.Fatal(err)
			}
		}, "do not match the manifest"},
		"files that the manifest does not declare": {func(t *testing.T, out string) { declareStable(t, out, false) }, "do not match the manifest"},
		"other header": {func(t *testing.T, out string) { rewriteStable(t, out, stableSummaryPath, "mean_brl", "media") }, "header differs"},
		"page that is not published": {func(t *testing.T, out string) {
			rewriteStable(t, out, stableSummaryPath, "/precos/gasolina-comum/mt/cuiaba/", "/precos/gasolina-comum/mt/cuiaba-2/")
		}, "a page that is not published"},
		"page of another site": {func(t *testing.T, out string) {
			rewriteStable(t, out, stableSummaryPath, seoSite+"/precos/gasolina-comum/mt/cuiaba/", "https://other.example/precos/")
		}, "a page that is not published"},
		"no mean in a sufficient sample": {func(t *testing.T, out string) {
			rewriteStable(t, out, stableSummaryPath, "6.000,6.500,6.250", "6.000,6.500,")
		}, "minimum sample"},
		"decimal comma": {func(t *testing.T, out string) {
			rewriteStable(t, out, stableSummaryPath, "6.000,6.500,6.250", `6.000,6.500,"6,250"`)
		}, "invalid mean_brl"},
		"missing row": {func(t *testing.T, out string) {
			body := readPortal(t, out, stableSummaryPath)
			last := strings.LastIndex(strings.TrimSuffix(body, "\n"), "\n")
			if err := os.WriteFile(filepath.Join(out, stableSummaryPath), []byte(body[:last+1]), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "another number of rows"},
		"wrong hash in the catalog": {func(t *testing.T, out string) {
			rewriteStable(t, out, stableCatalogPath, `"sha256": "sha256:`, `"sha256": "sha256:0`)
		}, "digest mismatch"},
		"hash of a stable file": {func(t *testing.T, out string) {
			rewriteStable(t, out, stableCatalogPath, `"stable": true`, `"stable": true, "sha256": "sha256:00"`)
		}, "pins a stable file"},
		"private key in the catalog": {func(t *testing.T, out string) {
			rewriteStable(t, out, stableCatalogPath, `"notice":`, `"latitude": 1, "notice":`)
		}, "private JSON key"},
		"other rights": {func(t *testing.T, out string) {
			rewriteStable(t, out, stableCatalogPath, dataLicenseNote, "Uso livre.")
		}, "describes another release"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out := generatePricePortal(t, nil)
			test.change(t, out)
			refreshPortalManifest(t, out)
			if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("Verify = %v, want %q", err, test.want)
			}
		})
	}
	// A byte changed after the build is refused by the hash of the manifest.
	out := generatePricePortal(t, nil)
	rewriteStable(t, out, stableSummaryPath, "6.250", "6.251")
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err == nil {
		t.Error("a changed summary passed")
	}
}

// A release built before the stable files must stay a valid rollback target.
func TestRollbackToAReleaseWithoutStableFiles(t *testing.T) {
	t.Parallel()
	older, newer := generatePricePortal(t, nil), generatePricePortal(t, nil)
	for _, path := range []string{"dados/index.html", "en/data/index.html", "es/datos/index.html"} {
		rewriteStable(t, older, path, `href="/`+stableCatalogPath+`"`, `href="/dados/"`)
		rewriteStable(t, older, path, `href="/`+stableSummaryPath+`"`, `href="/dados/"`)
	}
	for _, path := range []string{stableCatalogPath, stableSummaryPath} {
		if err := os.Remove(filepath.Join(older, path)); err != nil {
			t.Fatal(err)
		}
	}
	declareStable(t, older, false)
	refreshPortalManifest(t, older)
	if raw := readPortal(t, older, "portal-manifest.json"); strings.Contains(raw, "stable_downloads") {
		t.Fatal("an earlier manifest does not have this field")
	}
	root := releaseRoot(t)
	first, err := Promote(PromoteOptions{ArtifactDir: older, RootDir: root, SiteURL: seoSite})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Promote(PromoteOptions{ArtifactDir: newer, RootDir: root, SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	if state, err := Rollback(RollbackOptions{RootDir: root, Target: first.Current, SiteURL: seoSite}); err != nil || state.Current != first.Current {
		t.Fatalf("Rollback = %+v, %v", state, err)
	}
}
