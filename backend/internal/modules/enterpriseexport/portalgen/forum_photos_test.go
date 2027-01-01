package portalgen

import (
	"strings"
	"testing"

	forumdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
)

func TestForumPublishedRowsHaveLocalPhotosAfterManualOrScheduledRelease(t *testing.T) {
	rows := seoForumFixture()
	// The static renderer gets only the public projection. A new ID with no
	// mapping must work equally well as a featured or older story.
	for i := 0; i < 3; i++ {
		row := rows[1]
		row.PostID = seoForumPostID(8 + i)
		row.Title += " mais " + row.PostID[:8]
		rows = append(rows, row)
	}
	out := generateForumPortal(t, seoSite, rows)
	for _, route := range []string{"forum/index.html", "en/forum/index.html", "forum/combustiveis/index.html"} {
		page := readPortal(t, out, route)
		if got, want := strings.Count(page, `<img class="forum-thumb"`)+strings.Count(page, `<img class="story-thumb"`), strings.Count(page, "data-forum-item"); want < 1 || got != want {
			t.Errorf("%s: missing responsive photos for %d public posts", route, want)
		}
		if !strings.Contains(page, "320w, ") || !strings.Contains(page, "640w, ") || !strings.Contains(page, "1280w") || !strings.Contains(page, `loading="lazy"`) {
			t.Errorf("%s: expected lightweight thumbnail sources", route)
		}
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	standalone := generateForumPortal(t, "", rows)
	if strings.Contains(readPortal(t, standalone, "forum/index.html"), "/assets/art/forum-") {
		t.Fatal("standalone page linked to a missing landing asset")
	}
}

func TestForumListImageUsesRegisteredArtworkBeforeTopicDefaults(t *testing.T) {
	g := &generator{opts: Options{LandingURL: seoSite}}
	for _, category := range forumdomain.DefaultCategories() {
		post := &forumPost{ID8: "fffffffe", Category: &forumCategory{Code: string(category.Code)}}
		for _, language := range []string{"pt-BR", "en", "es"} {
			photo := g.forumListImage(post, language)
			if photo == nil || !strings.HasPrefix(photo.Src, "/assets/art/forum-") || photo.Alt == "" || !LandingRoutes[photo.Src] {
				t.Fatalf("missing approved %s artwork for %s", language, category.Code)
			}
		}
	}
	post := &forumPost{ID8: "94f1c3d0", Category: &forumCategory{Code: "FUELS"}}
	assigned := g.forumListImage(post, "es")
	if assigned == nil || !strings.Contains(assigned.Src, "forum-imposto-") || assigned.Alt != forumCovers[post.ID8].Alt["es"] {
		t.Fatal("assignment or language lost")
	}
	post.ID8 = "fffffffe"
	post.Category.Code = "UNSUPPORTED"
	if g.forumListImage(post, "en") != nil {
		t.Fatal("unrecognized category yielded unrelated art")
	}
}
