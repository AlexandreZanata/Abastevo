package main

import (
	"encoding/json"
	"net/http"
	"os"
	urlpath "path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// splitReads is testdata/split_reads.json: which anonymous reads the edge may
// send to an API beside a standby. The test of the edge file reads it too.
type splitReads struct {
	Either  []splitPath `json:"either"`
	Primary []splitPath `json:"primary"`
}

type splitPath struct {
	Path     string   `json:"path"`
	Why      string   `json:"why"`
	Requests []string `json:"requests"`
}

func loadSplitReads(t *testing.T) splitReads {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "split_reads.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list splitReads
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Either) == 0 || len(list.Primary) == 0 {
		t.Fatal("empty list")
	}
	return list
}

// pathCovers reads a pattern as the edge does: a trailing * is a prefix, and
// one inside stands for one part of the path.
func pathCovers(pattern, path string) bool {
	if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
		return strings.HasPrefix(path, prefix)
	}
	matched, err := urlpath.Match(pattern, path)
	return err == nil && matched
}

func (l splitReads) splits(path string) bool {
	covered := func(paths []splitPath) bool {
		for _, p := range paths {
			if pathCovers(p.Path, path) {
				return true
			}
		}
		return false
	}
	return covered(l.Either) && !covered(l.Primary)
}

func TestSplitListAgreesWithItsOwnExamples(t *testing.T) {
	list := loadSplitReads(t)
	for either, paths := range map[bool][]splitPath{true: list.Either, false: list.Primary} {
		for _, p := range paths {
			if len(p.Requests) == 0 || (p.Why == "") != either {
				t.Errorf("%s: %d examples, reason %q", p.Path, len(p.Requests), p.Why)
			}
			for _, request := range p.Requests {
				path, _, _ := strings.Cut(request, "?")
				if !pathCovers(p.Path, path) || list.splits(path) != either {
					t.Errorf("%s is under %s but splits=%t", request, p.Path, list.splits(path))
				}
			}
		}
	}
}

// A new read under a split path must be asked of a standby before the edge
// sends it there: it fails here until it has an example, or stays out.
func TestEverySplitReadHasAnExample(t *testing.T) {
	list := loadSplitReads(t)
	parameter := regexp.MustCompile(`\\\{[^}]+\\\}`)
	split := 0
	for _, route := range productionRoutes(t) {
		method, pattern := route[0], route[1]
		sample := regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(pattern, "x")
		if method != http.MethodGet && method != http.MethodHead || !list.splits(sample) {
			continue
		}
		split++
		shape := regexp.MustCompile("^" + parameter.ReplaceAllString(regexp.QuoteMeta(pattern), "[^/]+") + "$")
		found := false
		for _, p := range list.Either {
			for _, request := range p.Requests {
				path, _, _ := strings.Cut(request, "?")
				// nearby also has the shape of a station identifier.
				if shape.MatchString(path) && !(strings.HasSuffix(pattern, "/{station_id}") && strings.HasSuffix(path, "/nearby")) {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("%s %s goes to either server and testdata/split_reads.json has no example of it", method, pattern)
		}
	}
	if split < 30 {
		t.Fatalf("only %d split routes found", split)
	}
}

// A standby can be some minutes old and shares no memory with the primary. So
// everything of Abastevo Coins and its community reads stays on the primary:
// the wallet right after an exchange (B-BR-COIN-16), a guardian title that was
// just turned off (B-BR-COIN-24), and the goal, missions, ranking and standing
// that a driver reads right after a visit (B-BR-COIN-21, -22, -23, -25).
func TestCoinRoutesStayOnThePrimary(t *testing.T) {
	list := loadSplitReads(t)
	own := regexp.MustCompile(`^/v1/coins/|^/v1/community/(goal|missions|drivers/monthly|drivers/standing)$|/guardian$`)
	found := 0
	for _, route := range productionRoutes(t) {
		path := regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(route[1], "x")
		if !own.MatchString(path) {
			continue
		}
		found++
		if list.splits(path) {
			t.Errorf("%s %s could be answered by a standby", route[0], route[1])
		}
	}
	if found != 11 {
		t.Errorf("%d routes checked, want the 11 of docs/product/community/coins.md", found)
	}
	// Without an administrator key the reviews of the team are not composed here.
	if list.splits("/v1/admin/coins/reviews") {
		t.Error("the reviews of the team could be answered by a standby")
	}
}
