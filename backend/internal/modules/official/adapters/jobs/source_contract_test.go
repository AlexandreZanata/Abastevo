package jobs

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
)

// anpSourceContract is the shared ANP source contract also read by the
// Android data tests and scripts/anp-source-canary.py.
const anpSourceContractPath = "../../../../../../contracts/testdata/anp-source/source-v1.json"

type anpSourceContract struct {
	FormatVersion int    `json:"format_version"`
	Host          string `json:"host"`
	PriceRoot     string `json:"price_root"`
	ListingURL    string `json:"listing_url"`
	FilesBase     string `json:"files_base"`
	RetiredRoots  []struct {
		Root string `json:"root"`
	} `json:"retired_roots"`
	SecondRoot           string `json:"second_root"`
	MaxLatestWeekAgeDays int    `json:"max_latest_week_age_days"`
	FileNames            []struct {
		ID              string `json:"id"`
		Year            string `json:"year"`
		File            string `json:"file"`
		Kind            string `json:"kind"`
		Start           string `json:"start"`
		End             string `json:"end"`
		BackendPredicts bool   `json:"backend_predicts"`
	} `json:"file_names"`
}

func loadANPSourceContract(t *testing.T) anpSourceContract {
	t.Helper()
	raw, err := os.ReadFile(anpSourceContractPath)
	if err != nil {
		t.Fatal(err)
	}
	var c anpSourceContract
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if c.FormatVersion != 1 {
		t.Fatalf("format_version = %d, want 1", c.FormatVersion)
	}
	return c
}

func TestANPSourceConstantsFollowContract(t *testing.T) {
	c := loadANPSourceContract(t)
	if source.ANPHost != c.Host || source.ANPPriceRoot != c.PriceRoot ||
		source.ANPListingURL != c.ListingURL || source.ANPFilesBase != c.FilesBase {
		t.Fatalf("source constants %q %q %q %q drifted from contract %q %q %q %q",
			source.ANPHost, source.ANPPriceRoot, source.ANPListingURL, source.ANPFilesBase,
			c.Host, c.PriceRoot, c.ListingURL, c.FilesBase)
	}
	allow := source.DefaultAllowlist()
	if e, err := source.Match(allow, c.ListingURL); err != nil || e.Kind != source.KindListing {
		t.Errorf("listing %q = %+v, %v; want listing entry", c.ListingURL, e, err)
	}
	for _, retired := range c.RetiredRoots {
		raw := "https://" + c.Host + retired.Root + "arquivos-lpc/2026/revendas_lpc_2026-10-04_2026-10-10.xlsx"
		if _, err := source.Match(allow, raw); err == nil {
			t.Errorf("retired root still allowlisted: %s", retired.Root)
		}
	}
}

// The second root is retired for everybody else: the ordinary list refuses it, and
// only discovery opens it.
func TestTheSecondRootFollowsTheContract(t *testing.T) {
	c := loadANPSourceContract(t)
	second := source.SecondRoot()
	moved := func(address string) string { return strings.Replace(address, c.PriceRoot, c.SecondRoot, 1) }
	if c.SecondRoot == "" || second.ListingURL != moved(c.ListingURL) || second.FilesBase != moved(c.FilesBase) {
		t.Fatalf("second root = %q %q, contract %q", second.ListingURL, second.FilesBase, c.SecondRoot)
	}
	for address, kind := range map[string]string{
		second.ListingURL: source.KindListing,
		second.FilesBase + "2026/revendas_lpc_2026_11_29-2026_12_05.xlsx": source.KindStationDetail,
		second.FilesBase + "2026/precos_postos.xlsx":                      source.KindListedWorkbook,
	} {
		if e, err := source.Match(second.Allow, address); err != nil || e.Kind != kind {
			t.Errorf("%s = %+v, %v; want %s", address, e, err, kind)
		}
		if _, err := source.Match(source.DefaultAllowlist(), address); err == nil {
			t.Errorf("the ordinary list opens %s", address)
		}
		for _, either := range []string{address, strings.Replace(address, c.SecondRoot, c.PriceRoot, 1)} {
			if e, err := source.Match(source.SurveyAllowlist(), either); err != nil || e.Kind != kind {
				t.Errorf("the import cannot open %s: %v", either, err)
			}
		}
	}
	for _, address := range []string{
		c.ListingURL, "https://" + c.Host + "/anp/pt-br/centrais-de-conteudo/dados-abertos/", "https://dados.example" + c.SecondRoot,
	} {
		if _, err := source.Match(second.Allow, address); err == nil {
			t.Errorf("the second root opens %s", address)
		}
	}
}

// Every station file name the worker is expected to find must be allowlisted
// as station detail and be one of the names discovery actually probes for its
// week; otherwise the week is silently missed. Discovery never probes the
// weekly summary (the import job reads station rows only), so no summary
// vector may claim the worker finds it.
func TestDiscoveryPredictsContractFileNames(t *testing.T) {
	c := loadANPSourceContract(t)
	predicted := 0
	for _, v := range c.FileNames {
		if !v.BackendPredicts {
			continue
		}
		if v.Kind != "station_detail" {
			t.Errorf("%s: backend_predicts is true for a %s file; discovery probes station workbooks only", v.ID, v.Kind)
			continue
		}
		predicted++
		raw := c.FilesBase + v.Year + "/" + v.File
		if e, err := source.Match(source.DefaultAllowlist(), raw); err != nil || e.Kind != source.KindStationDetail {
			t.Errorf("%s: %q = %+v, %v; want %s entry", v.ID, raw, e, err, source.KindStationDetail)
		}
		if names := weekFileNames(detailPattern, v.Start, v.End); !slices.Contains(names, v.File) {
			t.Errorf("%s: discovery probes %v, never %q", v.ID, names, v.File)
		}
	}
	if predicted == 0 {
		t.Fatal("contract lists no backend-predicted file names")
	}
}
