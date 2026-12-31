package domain_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/ReportsStation.lean.

// leanAnnouncedAt is a moment of the model; one that was not given is zero.
func leanAnnouncedAt(second *int64) time.Time {
	if second == nil {
		return time.Time{}
	}
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(*second) * time.Second)
}

func leanAnnouncedProblem(t *testing.T, err error) string {
	t.Helper()
	code := domain.CommerceErrorCode(err)
	if (err == nil) != (code == "") {
		t.Errorf("a refusal without a code: %v", err)
	}
	return code
}

func TestLeanReportsAnnouncedPrice(t *testing.T) {
	type in struct {
		Product, Unit string
		Price         int64
		Conditions    int
		From, Until   *int64
	}
	leancontract.Replay(t, "reports/announced-price", func(c in) string {
		return leanAnnouncedProblem(t, domain.AnnouncedPrice{Product: c.Product, Unit: c.Unit, PriceMilliBRL: c.Price,
			Conditions: strings.Repeat("é", c.Conditions), ValidFrom: leanAnnouncedAt(c.From), ValidUntil: leanAnnouncedAt(c.Until)}.Validate())
	})
}

func TestLeanReportsPromotion(t *testing.T) {
	type in struct {
		Label, Description int
		Product            string
		From, Until        *int64
	}
	leancontract.Replay(t, "reports/promotion", func(c in) string {
		return leanAnnouncedProblem(t, domain.Promotion{Label: strings.Repeat("é", c.Label), Description: strings.Repeat("é", c.Description),
			Product: c.Product, ValidFrom: leanAnnouncedAt(c.From), ValidUntil: leanAnnouncedAt(c.Until)}.Validate())
	})
}

// A price and a promotion follow the same calendar under their own names.
func TestLeanReportsAnnouncedNow(t *testing.T) {
	type in struct {
		State            string
		Now, From, Until int64
	}
	prices := map[domain.AnnouncedPriceState]string{domain.AnnouncedPending: "WAITING", domain.AnnouncedActive: "CURRENT",
		domain.AnnouncedExpired: "OVER", domain.AnnouncedWithdrawn: "WITHDRAWN", domain.AnnouncedSuperseded: "SUPERSEDED"}
	promotions := map[domain.PromotionState]string{domain.PromotionScheduled: "WAITING", domain.PromotionActive: "CURRENT",
		domain.PromotionEnded: "OVER", domain.PromotionWithdrawn: "WITHDRAWN"}
	leancontract.Replay(t, "reports/announced-now", func(c in) string {
		now, from, until := leanAnnouncedAt(&c.Now), leanAnnouncedAt(&c.From), leanAnnouncedAt(&c.Until)
		price, promotion := domain.AnnouncedPriceState(c.State), domain.PromotionState(c.State)
		if c.State == "STANDING" {
			price, promotion = domain.AnnouncedActive, domain.PromotionPublished
		}
		got := prices[domain.AnnouncedDisplayState(price, now, from, until)]
		if c.State != "SUPERSEDED" {
			if other := promotions[domain.PromotionDisplayState(promotion, now, from, until)]; other != got {
				t.Errorf("%+v: a promotion is %q and a price is %q", c, other, got)
			}
		}
		return got
	})
}

// The modules that decide what the public sees: the community prices and their confidence, the trust in a person, the
// moderation, the ratings, the ANP prices and the catalog of stations.
var publicModules = []string{"community", "trust", "moderation", "feedback", "official", "directory"}

func publicTable(name string) bool {
	return slices.ContainsFunc(publicModules, func(module string) bool { return strings.HasPrefix(name, module+"_") })
}

// BR-SRC-002, BR-SRC-003 and BR-STN-002. Neutrality is a boundary, not a decision, so there is no model: the code and
// the SQL of these modules know no table and no module of payments, plans, announced prices, promotions or companies,
// and no other module writes into their tables or calls the community.
func TestReportsPublicPricesKnowNoPaymentPromotionOrCompany(t *testing.T) {
	const backend = "../../../.."
	table := regexp.MustCompile(`^\s*CREATE (?:OR REPLACE )?(?:TABLE|(?:MATERIALIZED )?VIEW) ` +
		`(?:IF NOT EXISTS )?(?:public\.)?(\w+)`)
	written := regexp.MustCompile(`(?i)(?:INSERT\s+INTO|UPDATE|DELETE\s+FROM|MERGE\s+INTO)\s+(?:public\.)?(\w+)`)
	imported := regexp.MustCompile(`backend/internal/modules/(\w+)[/"]`)
	// The account of the author, the reviews of a source and the corrections of the catalog.
	known := []string{"accounts", "admin_audit_events", "anp_week_notices", "source_acceptances", "registry_assertions",
		"registry_run_assertions", "registry_source_runs", "station_corrections", "station_correction_decisions",
		"station_suggestions", "suggestion_decisions"}
	// The photo of a profile, the blocks and reports between people and the charging points belong to other modules.
	elsewhere := regexp.MustCompile(`^(community_(driver_photo|user_block|user_report)|directory_access_point)`)

	visit := func(root string, each func(module, path, text string)) {
		t.Helper()
		err := filepath.WalkDir(filepath.Join(backend, root), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || strings.HasSuffix(path, "_test.go") {
				return err
			}
			if kind := filepath.Ext(path); kind != ".go" && kind != ".sql" {
				return nil
			}
			raw, err := os.ReadFile(path)
			inside, _ := filepath.Rel(filepath.Join(backend, root), path)
			each(strings.Split(filepath.ToSlash(inside), "/")[0], path, string(raw))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	tables := map[string]bool{}
	visit("db/migrations", func(_, _, text string) {
		for line := range strings.Lines(text) {
			if found := table.FindStringSubmatch(line); found != nil {
				tables[found[1]] = true
			}
		}
	})
	between := func(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }
	read := map[string]int{}
	check := func(module, path, text string) {
		public := slices.Contains(publicModules, module)
		for _, found := range imported.FindAllStringSubmatch(text, -1) {
			if public && found[1] != "kernel" && !slices.Contains(publicModules, found[1]) {
				t.Errorf("%s: a public module uses %s", path, found[1])
			}
			if !public && slices.Contains([]string{"community", "trust", "moderation"}, found[1]) {
				t.Errorf("%s: another module uses %s", path, found[1])
			}
		}
		if !public {
			if !slices.ContainsFunc(publicModules, func(owner string) bool { return strings.Contains(text, owner+"_") }) {
				return
			}
			for _, found := range written.FindAllStringSubmatch(text, -1) {
				if name := strings.ToLower(found[1]); tables[name] && publicTable(name) && !elsewhere.MatchString(name) {
					t.Errorf("%s: another module writes %s", path, name)
				}
			}
			return
		}
		for _, name := range strings.FieldsFunc(text, between) {
			if tables[name] {
				read[module]++
				if !publicTable(name) && !slices.Contains(known, name) {
					t.Errorf("%s: a public module reads %s", path, name)
				}
			}
		}
	}
	visit("internal/modules", check)
	visit("db/queries", check)
	for _, module := range publicModules {
		if read[module] == 0 {
			t.Errorf("no table of %s was found: the test looks in the wrong place", module)
		}
	}
	for _, private := range []string{"station_announced_prices", "station_promotions", "payment_orders", "org_fuelings"} {
		if !tables[private] {
			t.Errorf("%s was not found in the migrations", private)
		}
	}
}
