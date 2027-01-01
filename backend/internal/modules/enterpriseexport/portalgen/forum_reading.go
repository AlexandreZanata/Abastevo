package portalgen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// forumSideCap is how many other posts sit beside the article; the rest of the
// recommendation follows it, so no internal link is dropped.
const forumSideCap = 4

// forumReading is one publication page in any language. Every label and link is
// resolved here, so the Portuguese and translated editions share one template.
type forumReading struct {
	Labels forumReadingLabels

	BackHref, ShareURL     string
	Category, CategoryHref string
	Title, Summary         string
	// Language marks content written in another language than the chrome.
	Language               string
	ShowOriginal           bool
	Author, AboutHref      string
	Team                   bool
	PublishedISO           string
	PublishedDay           string
	UpdatedISO, UpdatedDay string
	Cover                  *forumCoverView
	Blocks                 []forumBlock
	// Action is the most specific destination the post is about; Related holds
	// the others, so no link appears twice.
	Action     *moduleLink
	Related    []moduleLink
	Side, More []forumReadingItem
	Categories []moduleLink
	EndLinks   []moduleLink
	Source     string
	AppHref    string
}

type forumReadingItem struct{ Title, Category, Href, Language, Note string }

type forumReadingLabels struct {
	Back, Share, Copied, ShareFailed string
	By, Published, Updated, Original string
	Others, More, Related            string
	Categories, End, App             string
}

var portugueseReadingLabels = forumReadingLabels{
	Back: "Voltar ao fórum", Share: "Compartilhar", Copied: "Link copiado.",
	ShareFailed: "Não foi possível copiar. Copie o endereço na barra do navegador.",
	By:          "Por", Published: "Publicado em", Updated: "Atualizado em",
	Others: "Outras publicações", More: "Mais publicações", Related: "Dados e ferramentas relacionados",
	Categories: "Categorias do fórum", End: "Continue lendo",
	App: "Acompanhe o fórum e os preços no aplicativo abastevo",
}

var forumMonths = map[string][12]string{
	"pt-BR": {"jan.", "fev.", "mar.", "abr.", "mai.", "jun.", "jul.", "ago.", "set.", "out.", "nov.", "dez."},
	"en":    {"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
	"es":    {"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sept", "oct", "nov", "dic"},
}

// forumReadingDate is the short written date of the publication header, such as
// "29 nov. 2026"; the machine date stays in the time element.
func forumReadingDate(language string, date time.Time) string {
	months, ok := forumMonths[language]
	if !ok {
		language, months = defaultPortalLocale, forumMonths[defaultPortalLocale]
	}
	local := date.In(forumZone())
	month := months[local.Month()-1]
	if language == "en" {
		return fmt.Sprintf("%s %d, %d", month, local.Day(), local.Year())
	}
	return fmt.Sprintf("%d %s %d", local.Day(), month, local.Year())
}

// pickForumAction promotes the first preferred destination the post already
// links to, and leaves every other link as related.
func pickForumAction(links []moduleLink, preferred ...string) (*moduleLink, []moduleLink) {
	for _, href := range preferred {
		if href == "" {
			continue
		}
		if i := slices.IndexFunc(links, func(link moduleLink) bool { return link.Href == href }); i >= 0 {
			action := links[i]
			return &action, slices.Delete(slices.Clone(links), i, i+1)
		}
	}
	return nil, links
}

// forumToolActions name what a calculator does, as the call to action.
var forumToolActions = map[string]string{
	"/ferramentas/etanol-ou-gasolina/": "Comparar etanol e gasolina",
	"/ferramentas/custo-por-km/":       "Calcular custo por quilômetro",
	"/ferramentas/custo-de-viagem/":    "Calcular o custo da viagem",
	"/ferramentas/consumo-medio/":      "Calcular o consumo médio",
	"/ferramentas/encher-o-tanque/":    "Calcular quanto custa encher o tanque",
}

// forumAction picks the post's call to action: its tool or guide, else the
// prices of its city, else of its state.
func (g *generator) forumAction(post *forumPost, links []moduleLink) (*moduleLink, []moduleLink) {
	var landing, city, state string
	route := post.Row.LandingRoute
	if route != "" {
		landing = g.forumLandingHref(route)
	}
	found := g.cities[post.Row.RegionMunicipality]
	if found != nil {
		city = found.Route
	}
	if post.Row.RegionUF != "" {
		state = stateRoute(post.Row.RegionUF)
	}
	action, related := pickForumAction(links, landing, city, state)
	if action == nil {
		return nil, related
	}
	switch action.Href {
	case landing:
		if label, ok := forumToolActions[route]; ok {
			action.Label = label
		} else if rest, ok := strings.CutPrefix(action.Label, "Guia completo"); ok {
			action.Label = "Ler guia completo" + rest
		}
	case city:
		action.Label = "Consultar preços em " + placeLabel(found.Name, found.UF)
	case state:
		action.Label = "Consultar preços em " + ufName(post.Row.RegionUF)
	}
	return action, related
}

func splitForumSide(items []forumReadingItem) (side, more []forumReadingItem) {
	cut := min(forumSideCap, len(items))
	return items[:cut], items[cut:]
}

// forumPostsByRoute resolves the recommendation back to posts, so the side list
// shows each one's category on its own line.
func (g *generator) forumPostsByRoute(links []moduleLink) []*forumPost {
	routes := make(map[string]*forumPost, len(g.forum.Posts))
	for _, post := range g.forum.Posts {
		routes[post.Route] = post
	}
	posts := make([]*forumPost, 0, len(links))
	for _, link := range links {
		if post := routes[link.Href]; post != nil {
			posts = append(posts, post)
		}
	}
	return posts
}

func (g *generator) forumReading(post *forumPost, base pageBase) forumReading {
	view := forumReading{
		Labels: portugueseReadingLabels, BackHref: "/forum/", ShareURL: base.Canonical,
		Category: post.Category.Name, CategoryHref: post.Category.Route,
		Title: post.Row.Title, Summary: strings.TrimSpace(post.Row.Excerpt),
		Author: post.Author, Team: post.Author == forumEditorialLabel,
		PublishedISO: base.ArticlePublished, PublishedDay: forumReadingDate(defaultPortalLocale, post.Published),
		Cover: g.forumCover(post, defaultPortalLocale), Blocks: post.Blocks,
		Categories: g.forumCategoryLinks(nil),
		EndLinks: []moduleLink{
			{Label: "Todas as publicações do fórum", Href: "/forum/"},
			{Label: "Mais em " + post.Category.Name, Href: post.Category.Route},
			{Label: "Preços por região", Href: "/precos/"},
		},
		Source: "Fonte: " + post.Author + ", publicação editorial do fórum abastevo. " +
			"Texto datado; não é preço ao vivo nem estatística oficial da ANP.",
		AppHref: g.forumLandingHref("/#aplicativo"),
	}
	if view.Team {
		view.AboutHref = g.forumLandingHref("/sobre/")
	}
	if post.UpdatedDay != post.PublishedDay {
		view.UpdatedISO, view.UpdatedDay = base.ArticleModified, forumReadingDate(defaultPortalLocale, post.Updated)
	}
	view.Action, view.Related = g.forumAction(post, g.forumRelated(post))
	others := g.forumPostsByRoute(g.forumSiblings(post))
	items := make([]forumReadingItem, 0, len(others))
	for _, other := range others {
		items = append(items, forumReadingItem{Title: other.Row.Title, Category: other.Category.Name, Href: other.Route})
	}
	view.Side, view.More = splitForumSide(items)
	return view
}

// forumCoverView is a post's optional header photo.
type forumCoverView struct {
	Src, Srcset, Alt string
	Width, Height    string
}

// forumCover is nil for a post without artwork: the header then has no photo
// column, and nothing stands in for it.
func (g *generator) forumCover(post *forumPost, language string) *forumCoverView {
	return g.coverView(forumCovers[post.ID8], language)
}

func (g *generator) coverView(cover forumCoverArt, language string) *forumCoverView {
	if g.opts.LandingURL == "" || len(cover.Files) == 0 {
		return nil
	}
	set := make([]string, 0, len(cover.Files))
	for _, file := range cover.Files {
		set = append(set, g.landingPrefix+file.Path+" "+strconv.Itoa(file.Width)+"w")
	}
	alt := cover.Alt[language]
	if alt == "" {
		alt = cover.Alt[defaultPortalLocale]
	}
	return &forumCoverView{
		Src: g.landingPrefix + cover.Files[len(cover.Files)-1].Path, Srcset: strings.Join(set, ", "), Alt: alt,
		Width: strconv.Itoa(cover.Width), Height: strconv.Itoa(cover.Height),
	}
}
