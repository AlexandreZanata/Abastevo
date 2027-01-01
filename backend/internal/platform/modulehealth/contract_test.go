package modulehealth

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func good() Contract {
	return Contract{Module: "forum", Label: "Fórum", Paths: []string{"/v1/forum"}, Jobs: []string{"forum-bulletin"},
		Checks: []Check{{Name: "agenda-late", Rule: "B-BR-FOR-20", Says: "Um post atrasou.", Level: Broken, Every: 5 * time.Minute, Count: "SELECT count(*) FROM forum_posts"}},
		Probes: []Probe{{Path: "/v1/forum/posts"}}}
}

// B-BR-MODULE-01, B-BR-MODULE-05: a set of contracts that would count one thing
// twice, write or ask too often does not start.
func TestValidateRefuses(t *testing.T) {
	if err := Validate([]Contract{good()}); err != nil {
		t.Fatal(err)
	}
	check := func(change func(*Check)) func(*Contract) {
		return func(c *Contract) { change(&c.Checks[0]) }
	}
	for name, change := range map[string]func(*Contract){
		"no label":             func(c *Contract) { c.Label = "" },
		"bad name":             func(c *Contract) { c.Module = "Fórum" },
		"open path":            func(c *Contract) { c.Paths = []string{"/v1/forum/"} },
		"path twice":           func(c *Contract) { c.Paths = append(c.Paths, "/v1/forum") },
		"job twice":            func(c *Contract) { c.Jobs = append(c.Jobs, "forum-bulletin") },
		"check twice":          func(c *Contract) { c.Checks = append(c.Checks, c.Checks[0]) },
		"probe with a value":   func(c *Contract) { c.Probes = []Probe{{Path: "/v1/forum/{id}"}} },
		"name of a signal":     check(func(c *Check) { c.Name = "http" }),
		"no rule":              check(func(c *Check) { c.Rule = "" }),
		"no sentence":          check(func(c *Check) { c.Says = "" }),
		"healthy level":        check(func(c *Check) { c.Level = Healthy }),
		"too often":            check(func(c *Check) { c.Every = time.Minute }),
		"too rare":             check(func(c *Check) { c.Every = 48 * time.Hour }),
		"no question":          check(func(c *Check) { c.Count = "" }),
		"both questions":       check(func(c *Check) { c.Last = "SELECT now()" }),
		"last without a limit": check(func(c *Check) { c.Count, c.Last = "", "SELECT now()" }),
		"two statements":       check(func(c *Check) { c.Count += "; SELECT 1" }),
		"a write":              check(func(c *Check) { c.Count = "WITH x AS (DELETE FROM forum_posts RETURNING 1) SELECT count(*) FROM x" }),
		"a lock":               check(func(c *Check) { c.Count += " FOR UPDATE" }),
		"not a select":         check(func(c *Check) { c.Count = "VACUUM forum_posts" }),
	} {
		t.Run(name, func(t *testing.T) {
			c := good()
			change(&c)
			if Validate([]Contract{c}) == nil {
				t.Fatal("accepted")
			}
		})
	}
	other := good()
	other.Module = "other"
	if err := Validate([]Contract{good(), other}); err == nil || !strings.Contains(err.Error(), "belongs to forum") {
		t.Fatalf("one path of two modules: %v", err)
	}
}

// B-BR-MODULE-01, B-BR-MODULE-02.
func TestOwner(t *testing.T) {
	contracts := []Contract{
		{Module: "stations", Paths: []string{"/v1/stations"}, Jobs: []string{"registry-sync"}},
		{Module: "quality", Paths: []string{"/v1/stations/{id}/quality"}},
	}
	for route, want := range map[string]string{
		"/v1/stations":                    "stations",
		"/v1/stations/{id}/prices":        "stations",
		"/v1/stations/{id}/quality":       "quality",
		"/v1/stations/{id}/quality/fines": "quality",
		"/v1/stations-new/{id}":           "stations-new",
		"/v1/rentals/{id}":                "rentals",
		"/v1/admin/rentals":               "rentals",
		"/v1/{id}":                        Unassigned,
		"/":                               Unassigned,
	} {
		if got := Owner(contracts, route); got != want {
			t.Errorf("%s belongs to %s, want %s", route, got, want)
		}
	}
	for kind, want := range map[string]string{"registry-sync": "stations", "rental-bill": "rental-bill", "Bad Kind": Unassigned} {
		if got := OwnerOfJob(contracts, kind); got != want {
			t.Errorf("job %s belongs to %s, want %s", kind, got, want)
		}
	}
}

var openAPIPath = regexp.MustCompile(`(?m)^  (/v1/[^\s:]+):`)

// Every public route has a contract that a person wrote, so that its module has
// a name in the backoffice. A route that is missing here is still watched.
func TestTheContractsCoverTheProduct(t *testing.T) {
	contracts := Contracts()
	if err := Validate(contracts); err != nil {
		t.Fatal(err)
	}
	declared := map[string]bool{}
	for _, c := range contracts {
		declared[c.Module] = true
	}
	document, err := os.ReadFile("../../../../contracts/openapi/v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	routes := openAPIPath.FindAllStringSubmatch(string(document), -1)
	if len(routes) < 300 {
		t.Fatalf("only %d routes read", len(routes))
	}
	for _, route := range routes {
		if owner := Owner(contracts, route[1]); !declared[owner] {
			t.Errorf("%s has no contract (it would be counted as %q)", route[1], owner)
		}
	}
}

// B-BR-MODULE-05: the rule of a check is written somewhere, so that who reads the
// notice can learn what was promised. The companies name their rules in full.
func TestTheCompanyChecksNameARuleThatExists(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	var text strings.Builder
	for _, folder := range []string{"docs", filepath.Join("contracts", "rules")} {
		if err := filepath.WalkDir(filepath.Join(root, folder), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".md") && !strings.HasSuffix(path, ".json") {
				return err
			}
			raw, err := os.ReadFile(path)
			text.Write(raw)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	written := map[string]bool{}
	for _, id := range regexp.MustCompile(`\b(?:B-)?BR-[A-Z]+-\d+\b`).FindAllString(text.String(), -1) {
		written[id] = true
	}
	for _, contract := range companies() {
		for _, check := range contract.Checks {
			if !strings.HasPrefix(contract.Module, "company-") {
				continue
			}
			if _, err := os.Stat(filepath.Join(root, check.Rule)); err != nil && !written[check.Rule] {
				t.Errorf("%s/%s: nobody wrote the rule %s", contract.Module, check.Name, check.Rule)
			}
		}
	}
}
