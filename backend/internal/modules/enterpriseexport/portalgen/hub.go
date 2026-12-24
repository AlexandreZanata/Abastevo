package portalgen

import (
	"fmt"
	"time"
)

// The six portal sections share one layout; pageBase.Hub names which one a
// page is, so their styles never reach the detail pages.
var hubRoutes = map[string]string{
	"/consultar/": "consultar", "/precos/": "precos", "/fiscalizacao/": "fiscalizacao",
	"/curiosidades/": "curiosidades", "/forum/": "forum", "/metodologia/": "metodologia",
}

func hubFor(route string, family pageFamily) string {
	if family == familyFiscalPage {
		return "fiscalizacao"
	}
	return hubRoutes[route]
}

var monthsShort = [...]string{"jan.", "fev.", "mar.", "abr.", "mai.", "jun.", "jul.", "ago.", "set.", "out.", "nov.", "dez."}

// compactDay writes a date the way the section pages show it: "14 dez. 2026".
func compactDay(day time.Time) string {
	return fmt.Sprintf("%d %s %d", day.Day(), monthsShort[day.Month()-1], day.Year())
}

// compactPeriod is the survey week in the same style: "13 a 19 dez. 2026",
// naming the month and year of the start only when they differ.
func compactPeriod(start, end string) string {
	from, errFrom := time.Parse("2006-01-02", start)
	to, errTo := time.Parse("2006-01-02", end)
	if errFrom != nil || errTo != nil {
		return periodLabel(start, end)
	}
	switch {
	case from.Year() != to.Year():
		return compactDay(from) + " a " + compactDay(to)
	case from.Month() != to.Month():
		return fmt.Sprintf("%d %s a %s", from.Day(), monthsShort[from.Month()-1], compactDay(to))
	default:
		return fmt.Sprintf("%d a %s", from.Day(), compactDay(to))
	}
}

// docIndex is the "on this page" list of the methodology page.
type docIndex struct {
	Title string
	Links []moduleLink
}

type metodologiaPage struct {
	pageBase
	// Fiscal is the published enforcement edition, nil when there is none.
	Fiscal *officialPin
	Index  docIndex
	// History is true when the build shows the price history series.
	History bool
}

func methodologyIndex(title string, labels [6]string) docIndex {
	anchors := [6]string{"fontes", "datas", "amostra", "media-da-amostra", "fiscalizacao", "correcoes"}
	index := docIndex{Title: title}
	for i, anchor := range anchors {
		index.Links = append(index.Links, moduleLink{Label: labels[i], Href: "#" + anchor})
	}
	return index
}

// The forum photo is the landing's own artwork. Categories about vehicles,
// rules or charging get the drawn fallback instead of an unrelated picture.
const (
	forumPhotoSmall = "/assets/art/guide-pumps-480w.bdc1b4e4.webp"
	forumPhotoLarge = "/assets/art/guide-pumps-789w.4fb88e58.webp"
)

var forumPhotoCategories = map[string]bool{"FUELS": true, "DRIVER_ECONOMY": true, "ABASTEVO_DATA": true}

type forumImage struct{ Src, Srcset string }

func (g *generator) forumImage(category string) *forumImage {
	if g.opts.LandingURL == "" || !forumPhotoCategories[category] {
		return nil
	}
	small, large := g.landingPrefix+forumPhotoSmall, g.landingPrefix+forumPhotoLarge
	return &forumImage{Src: large, Srcset: small + " 480w, " + large + " 789w"}
}
