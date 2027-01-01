package portalgen

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

func generateForumPortal(t *testing.T, landing string, posts []enterpriseexport.ForumPost) string {
	t.Helper()
	snapshot := writeSEOFixtureWithoutForum(t)
	writeForumSection(t, snapshot, posts)
	out := filepath.Join(t.TempDir(), "portal")
	if _, err := Generate(Options{SnapshotDir: snapshot, OutputDir: out, Indexable: true, SiteURL: seoSite, LandingURL: landing}); err != nil {
		t.Fatal(err)
	}
	return out
}

// htmlSection is the markup from the first open marker to the next closing one.
func htmlSection(page, open, closing string) string {
	_, rest, found := strings.Cut(page, open)
	if !found {
		return ""
	}
	section, _, _ := strings.Cut(rest, closing)
	return section
}

var hrefValue = regexp.MustCompile(`href="([^"]+)"`)

func TestForumReadingKeepsEveryRecommendationOnce(t *testing.T) {
	t.Parallel()
	posts := seoForumFixture()
	for n := 5; n <= 12; n++ {
		posts = append(posts, enterpriseexport.ForumPost{
			PostID: seoForumPostID(n), Category: "FUELS", CategoryName: "Combustíveis",
			Title: fmt.Sprintf("Publicação de combustíveis %d", n), Body: fmt.Sprintf("Texto da publicação %d.", n),
			PublishedAt: "2026-10-09T12:00:00Z", UpdatedAt: "2026-10-09T12:00:00Z",
			RegionUF: "MT", SourceName: "Equipe Abastevo",
		})
	}
	page := readPortal(t, generateForumPortal(t, seoSite, posts), forumPost1)
	side := htmlSection(page, `<aside class="post-side"`, `</aside>`)
	more := htmlSection(page, `<section class="post-more"`, `</section>`)
	if got := strings.Count(side, "<li>"); got != forumSideCap {
		t.Fatalf("side list has %d posts, want %d", got, forumSideCap)
	}
	if more == "" {
		t.Fatal("the rest of the recommendation was dropped")
	}
	seen := map[string]bool{"/" + strings.TrimSuffix(forumPost1, "index.html"): true}
	for _, match := range hrefValue.FindAllStringSubmatch(side+more, -1) {
		if seen[match[1]] {
			t.Errorf("%s is recommended twice or is the post itself", match[1])
		}
		seen[match[1]] = true
	}
}

func TestForumReadingLeavesOutWhatAPostDoesNotHave(t *testing.T) {
	t.Parallel()
	only := forumRow("aaaaaaaa-0000-4000-8000-000000000001", "FUELS", "Combustíveis", "Uma publicação sozinha")
	only.SourceName = "Portal Exemplo"
	page := readPortal(t, generateForumPortal(t, seoSite, []enterpriseexport.ForumPost{only}),
		"forum/combustiveis/uma-publicacao-sozinha-aaaaaaaa/index.html")
	for _, unwanted := range []string{
		`class="post-side"`, "has-side", `class="post-more"`, `class="post-summary"`, `class="post-action"`,
		`class="post-related"`, `class="post-cover"`, "has-cover", `class="post-avatar"`, `class="post-updated"`,
		`href="/sobre/">Equipe abastevo`,
	} {
		if strings.Contains(page, unwanted) {
			t.Errorf("page carries %s", unwanted)
		}
	}
	if !strings.Contains(page, `<span class="post-author">Portal Exemplo</span>`) ||
		!strings.Contains(page, "Fonte: Portal Exemplo,") {
		t.Error("an external source must be named as the author and source")
	}

	posts := seoForumFixture()
	with := readPortal(t, generateForumPortal(t, seoSite, posts), forumPost1)
	if !strings.Contains(with, `<p class="post-summary">`+posts[0].Excerpt+`</p>`) ||
		!strings.Contains(with, `<span class="post-avatar" aria-hidden="true"><span class="brand-logo"></span></span>`) {
		t.Error("an editorial post shows its excerpt and the official mark")
	}
}

func TestForumCoverIsOptionalAndServedByTheLanding(t *testing.T) {
	// This fixture temporarily mutates the package cover registry. Other
	// generators must never observe its assignment or cleanup.
	forumCovers["f0000001"] = forumCovers["c4623570"]
	t.Cleanup(func() { delete(forumCovers, "f0000001") })
	out := generateForumPortal(t, seoSite, seoForumFixture())
	page := readPortal(t, out, forumPost1)
	for _, want := range []string{
		`<header class="post-head has-cover">`, `<figure class="post-cover"><img src="` + forumPhotoLarge + `"`,
		`srcset="` + forumPhotoSmall + ` 480w, ` + forumPhotoLarge + ` 789w"`,
		`alt="Dois bicos de abastecimento em uma bomba de posto" width="789" height="426"`,
	} {
		if !strings.Contains(page, want) {
			t.Error("cover page lacks " + want)
		}
	}
	english := readPortal(t, out, "en/"+forumPost1)
	if !strings.Contains(english, `<a href="/en/forum/" aria-current="page">`) {
		t.Error("the translated publication does not mark the forum section")
	}
	if !strings.Contains(english, `alt="Two fuel nozzles on a pump at a filling station"`) {
		t.Error("the translated page describes the cover in its own language")
	}
	if strings.Contains(readPortal(t, out, forumPost2), "post-cover") {
		t.Error("a post without artwork shows a photo")
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	standalone := readPortal(t, generateForumPortal(t, "", seoForumFixture()), forumPost1)
	if strings.Contains(standalone, "post-cover") {
		t.Error("without the landing there is no artwork to show")
	}
}

func webpSize(t *testing.T, data []byte) (int, int) {
	t.Helper()
	if len(data) < 30 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		t.Fatal("not a WebP file")
	}
	switch string(data[12:16]) {
	case "VP8 ":
		return int(binary.LittleEndian.Uint16(data[26:]) & 0x3fff), int(binary.LittleEndian.Uint16(data[28:]) & 0x3fff)
	case "VP8X":
		return 1 + int(data[24]) + int(data[25])<<8 + int(data[26])<<16, 1 + int(data[27]) + int(data[28])<<8 + int(data[29])<<16
	}
	t.Fatalf("unsupported WebP chunk %q", data[12:16])
	return 0, 0
}

// Every registered cover must be a real landing file with the declared size,
// named by its content, and described in each portal language.
func TestForumCoversPointAtRealArtwork(t *testing.T) {
	t.Parallel()
	for id, cover := range forumCovers {
		if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(id) {
			t.Errorf("%s is not a post short id", id)
		}
		for _, language := range []string{"pt-BR", "en", "es"} {
			if cover.Alt[language] == "" {
				t.Errorf("%s lacks alt text in %s", id, language)
			}
		}
		previous := 0
		for i, file := range cover.Files {
			data, err := os.ReadFile(filepath.Join("../../../../../landing/static", filepath.FromSlash(file.Path)))
			if err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256(data)
			if !strings.Contains(file.Path, "."+hex.EncodeToString(digest[:4])+".webp") {
				t.Errorf("%s is not named by its content hash", file.Path)
			}
			width, height := webpSize(t, data)
			if width != file.Width || width <= previous || (i == len(cover.Files)-1 && (width != cover.Width || height != cover.Height)) {
				t.Errorf("%s is %dx%d, which does not match its entry", file.Path, width, height)
			}
			previous = width
		}
	}
}

func TestForumReadingDateFollowsTheLanguage(t *testing.T) {
	t.Parallel()
	date := time.Date(2026, time.November, 29, 21, 54, 0, 0, time.UTC)
	for language, want := range map[string]string{"pt-BR": "29 nov. 2026", "en": "Nov 29, 2026", "es": "29 nov 2026"} {
		if got := forumReadingDate(language, date); got != want {
			t.Errorf("%s date = %q, want %q", language, got, want)
		}
	}
}
