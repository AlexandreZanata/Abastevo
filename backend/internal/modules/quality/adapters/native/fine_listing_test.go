package native

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters/prepared"
)

func TestFineListingActualHrefsAndVerifiedCoverage(t *testing.T) {
	body := []byte(`<a href="` + fineResource + `">2019</a>
<a href='` + FineResourcePrefix + `multas-aplicadas-2024.csv'>2021</a>
<a HREF="` + fineResource + `">duplicate</a>
<a href="` + FineResourcePrefix + `multas-aplicadas-2016a2019.csv">grouped</a>
<a href="` + FineResourcePrefix + `multas-2021-junho22.xlsx">spreadsheet</a>
<a href="https://evil.example/multas-aplicadas-2023.csv">foreign</a>
<a href="` + fineResource + `?secret=x">query</a>`)
	listing, e := ParseFineListingPage(FineListingPage, body)
	refs := listing.Refs
	if e != nil || len(refs) != 4 || refs[0].Period != "2021" || refs[1].Period != "2016-2019" || refs[2].Period != "2024" || refs[3].Period != "2025" || refs[3].URL != fineResource {
		t.Fatal("listing invented coverage or trusted anchor labels", refs, e)
	}
	for _, page := range []string{FineListingPage + "?x", FineListingPage + "#x", strings.Replace(FineListingPage, "www.gov.br", "www.gov.br:443", 1), strings.Replace(FineListingPage, "https:", "http:", 1), FineListingPage + "/other"} {
		if _, e = ParseFineListingPage(page, body); e == nil {
			t.Fatal("foreign listing accepted")
		}
	}
	for _, raw := range [][]byte{nil, []byte(`<a href="multas-aplicadas-2017.csv">unverified</a>`), []byte(strings.Repeat("x", MaxListingBytes+1))} {
		if _, e = ParseFineListingPage(FineListingPage, raw); e == nil {
			t.Fatal("empty/unsupported/oversized listing accepted")
		}
	}
}

func TestFineListingReadsANewYearAndNamesUnknownFiles(t *testing.T) {
	link := func(href string) string { return `<a href="` + href + `">label</a>` }
	next := strings.Replace(fineResource, "2025.csv", "2026.csv", 1)
	listing, e := ParseFineListingPage(FineListingPage, []byte(link(fineResource)+link(next)))
	if e != nil || len(listing.Unknown) != 0 || len(listing.Refs) != 2 || listing.Refs[1] != (FineRef{URL: next, Period: "2026"}) {
		t.Fatal("new year not listed", listing, e)
	}

	listing, e = ParseFineListingPage(FineListingPage, []byte(link(fineResource)+
		// Files of data with another name, address or host.
		link(FineResourcePrefix+"multas-aplicadas-2026-final.csv?token=x")+
		link(FineResourcePrefix+"sicom-2026.xlsx")+
		link("multas-2026.ods")+
		link("https://dados.example/anp/multas-aplicadas-2026.csv")+
		link(strings.Replace(FineResourcePrefix, "mav", "sfi", 1)+"multas-aplicadas-2026.csv")+
		// A year of a grouped file is not a file of its own.
		link(FineResourcePrefix+"multas-aplicadas-2017.csv")+
		// Nothing to read: a document, a page, another data set, and a known
		// file that the page also links in another form.
		link(FineResourcePrefix+"metadados-multas-aplicadas-2016a2019.pdf")+
		link(FineListingPage)+
		link("/anp/pt-br/centrais-de-conteudo/dados-abertos/arquivos/pmqc/pmqc.zip")+
		link(strings.Replace(fineResource, "https:", "http:", 1))+
		link(fineResource+"?v=2")))
	if e != nil || len(listing.Refs) != 1 {
		t.Fatal("known file lost", listing, e)
	}
	if got, want := strings.Join(listing.Unknown, "\n"), strings.Join([]string{
		"https://dados.example/anp/multas-aplicadas-2026.csv",
		"https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/arquivos/mav/multas-aplicadas-2017.csv",
		"https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/arquivos/mav/multas-aplicadas-2026-final.csv",
		"https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/arquivos/mav/sicom-2026.xlsx",
		"https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/arquivos/sfi/multas-aplicadas-2026.csv",
		"https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/multas-2026.ods",
	}, "\n"); got != want {
		t.Fatalf("unknown files:\n%s\nwant:\n%s", got, want)
	}

	// The site also links a file through its page or its download address.
	listing, e = ParseFineListingPage(FineListingPage, []byte(link(fineResource)+link(fineResource+"/view")+
		link(next+"/view")+link(strings.Replace(next, "2026", "2027", 1)+"/@@download/file")+
		link(FineResourcePrefix+"metadados-multas.pdf/view")+link(FineListingPage+"/view")))
	if want := next + "/view\n" + strings.Replace(next, "2026", "2027", 1) + "/@@download/file"; e != nil || len(listing.Refs) != 1 || strings.Join(listing.Unknown, "\n") != want {
		t.Fatal("file behind another address not told", listing, e)
	}

	// Every file renamed: nothing to read, and still the names are told.
	listing, e = ParseFineListingPage(FineListingPage, []byte(link(FineResourcePrefix+"multas-sicom.csv")))
	if e == nil || len(listing.Refs) != 0 || len(listing.Unknown) != 1 {
		t.Fatal("renamed files not told", listing, e)
	}
}

func TestFineInspectionPinsPrivateContentAndCancellation(t *testing.T) {
	root := t.TempDir()
	filename := filepath.Join(root, "source.csv")
	content := []byte("synthetic private content")
	if e := os.WriteFile(filename, content, 0600); e != nil {
		t.Fatal(e)
	}
	hash := sha256.Sum256(content)
	id := prepared.InputIdentity{SHA256: hex.EncodeToString(hash[:]), Bytes: int64(len(content))}
	ref := FineRef{URL: fineResource, Period: "2025"}
	entry, e := InspectFineFile(context.Background(), filename, ref, id)
	if e != nil || entry.SHA256 != id.SHA256 || entry.Label != "2025" || entry.Bytes != uint64(id.Bytes) {
		t.Fatal("identity not preserved", entry, e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = InspectFineFile(ctx, filename, ref, id); e == nil {
		t.Fatal("cancelled inspection accepted")
	}
	if e = os.WriteFile(filename, []byte("altered private content"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = InspectFineFile(context.Background(), filename, ref, id); e == nil {
		t.Fatal("altered source accepted")
	}
	if e = os.WriteFile(filename, content, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Chmod(filename, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e = InspectFineFile(context.Background(), filename, ref, id); e == nil {
		t.Fatal("public source accepted")
	}
	if e = os.Chmod(filename, 0600); e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(root, "link.csv")
	if e = os.Symlink(filename, link); e != nil {
		t.Fatal(e)
	}
	if _, e = InspectFineFile(context.Background(), link, ref, id); e == nil {
		t.Fatal("symlink accepted")
	}
}
