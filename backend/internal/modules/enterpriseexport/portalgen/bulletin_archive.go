package portalgen

import (
	"bytes"
	"fmt"
	"regexp"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
)

// The dated bulletin archive (B-BR-SEO-69): the gasoline bulletin of each
// survey week of the export window. Data only, never indexed.

// archivedBulletin is the bulletin of one survey week.
type archivedBulletin struct {
	date, period string
	lastMod      string
	survey       surveyFacts
	plan         *bulletinPlan
}

func archiveRoute(date string) string { return bulletinRoute + date + "/" }

// planBulletinArchive lists the qualifying weeks, newest first. It exists only
// beside the current bulletin, which links it.
func (g *generator) planBulletinArchive() {
	g.bulletinArchive = nil
	if g.bulletin == nil {
		return
	}
	seen := map[string]bool{}
	for _, week := range g.weeks {
		date := week.revision.SurveyEnd
		if _, err := parseDay(date); err != nil || seen[date] {
			continue
		}
		summaries := make([]analytics.Summary, 0, len(week.summaries))
		for _, summary := range week.summaries {
			summaries = append(summaries, summary)
		}
		plan := g.bulletinOf(summaries, false)
		if plan == nil {
			continue
		}
		seen[date] = true
		g.bulletinArchive = append(g.bulletinArchive, archivedBulletin{
			date: date, period: periodLabel(week.revision.SurveyStart, date),
			lastMod: revisionDataDate(week.revision, g.buildDate), survey: revisionSurvey(week.revision, true), plan: plan,
		})
	}
}

// archiveModule links the dated bulletins other than self.
func (g *generator) archiveModule(self string) linkModule {
	links := []moduleLink{}
	if self != "" {
		links = append(links, moduleLink{Label: bulletinLabel + ": pesquisa mais recente", Href: bulletinRoute})
	}
	for _, edition := range g.bulletinArchive {
		if edition.date != self {
			links = append(links, moduleLink{Label: "Boletim da gasolina de " + dateBR(edition.date), Href: archiveRoute(edition.date)})
		}
	}
	return linkModule{Title: "Boletins por data da pesquisa", Links: links}
}

func (g *generator) generateBulletinArchive() error {
	for _, edition := range g.bulletinArchive {
		route := archiveRoute(edition.date)
		day := dateBR(edition.date)
		title := "Boletim da gasolina de " + day
		base := g.newBase(pageSpec{
			Route: route, Facts: indexFacts{Family: familyBulletinArchive},
			Title: title, HeadTitle: "Boletim da gasolina – ANP " + day,
			Description: composeDescription("Menor e maior média da gasolina comum por estado na pesquisa da ANP de "+edition.period+".",
				"Brasil: "+brl(edition.plan.nationalMean)+" por litro."),
			Active: "precos", LastMod: edition.lastMod, Survey: edition.survey,
			Crumbs: []crumb{{Label: "Preços", Href: "/precos/"}, {Label: "Boletim da gasolina", Href: bulletinRoute}, {Label: day, Current: true}},
		})
		base.Period = edition.period
		base.Modules = []linkModule{g.archiveModule(edition.date), g.hubModule(route)}
		data := g.bulletinContent(edition.plan, base, edition.period)
		data.Heading, data.Dated = title, true
		if err := g.writeRoute("bulletin", data); err != nil {
			return fmt.Errorf("portalgen: dated bulletin %s: %w", edition.date, err)
		}
	}
	return nil
}

// bulletinModules are the modules of the current bulletin.
func (g *generator) bulletinModules() []linkModule {
	return []linkModule{g.archiveModule(""), g.hubModule(bulletinRoute)}
}

var datedBulletinPath = regexp.MustCompile(`^precos/boletim-gasolina/[^/]+/index\.html$`)

// checkBulletinArchive keeps every dated bulletin out of the index.
func checkBulletinArchive(path string, body []byte) error {
	if !datedBulletinPath.MatchString(path) {
		return nil
	}
	robots := metaRobots.FindSubmatch(body)
	if len(robots) != 2 || !bytes.HasPrefix(robots[1], []byte("noindex,")) {
		return fmt.Errorf("portalcheck: indexable dated bulletin %s", path)
	}
	return nil
}
