package portalgen

import (
	"encoding/json"
	"fmt"
	"strings"
)

type journalTopic struct {
	Key, Label, Href string
	Count            int
}

type journalStory struct {
	Title, Excerpt, Language, Href, Topic, TopicLabel, Date string
	Image                                                   *forumCoverView
}

type journalView struct {
	Locale                                       portalLocale
	Route, AppHref, Screen, Play, Archive, Limit string
	Links                                        []moduleLink
	Topics                                       []journalTopic
	Stories                                      []journalStory
	Total                                        int
}

// The home, search and category exports use the same approved, published rows.
// The archive contains no author IDs, drafts, unlisted rows or original bodies.
func (p localizedPortal) journal(base pageBase, app string) (*journalView, error) {
	j := &journalView{Locale: p.portalLocale, Route: base.Route, AppHref: app, Total: len(p.forum.Posts)}
	if app != "" {
		j.Screen = p.landingPrefix + forumScreen
		if p.publicSite() && base.Indexable {
			j.Play = playURL("forum")
		}
	}
	for _, mod := range base.Modules {
		j.Links = append(j.Links, mod.Links...)
	}
	path := func(route string) string {
		if p.Code == defaultPortalLocale {
			return route
		}
		return p.routes[route]
	}
	j.Topics = append(j.Topics, journalTopic{"all", p.text("journal.all"), base.Route, j.Total})
	for _, c := range p.forum.Categories {
		name := c.Name
		if p.Code != defaultPortalLocale {
			name = p.forumCategory(c)
		}
		j.Topics = append(j.Topics, journalTopic{c.Code, name, path(c.Route), len(c.Posts)})
	}
	var chunks []string
	var buffer []journalStory
	for i, post := range p.forum.Posts {
		copy := p.forumCopy(post)
		story := journalStory{Title: copy.Title, Language: copy.Language, Href: path(post.Route), Date: forumReadingDate(p.Code, post.Published), Topic: post.Category.Code, Image: p.forumListImage(post, p.Code)}
		story.TopicLabel = post.Category.Name
		if p.Code != defaultPortalLocale {
			story.TopicLabel = p.forumCategory(post.Category)
		}
		if story.Href == "" {
			return nil, fmt.Errorf("portalgen: missing published journal route")
		}
		if i == 0 {
			story.Excerpt = copy.Excerpt
		}
		if i < forumHubLatest {
			j.Stories = append(j.Stories, story)
			continue
		}
		buffer = append(buffer, story)
		if len(buffer) == 100 || i == j.Total-1 {
			raw, err := json.Marshal(buffer)
			if err != nil {
				return nil, err
			}
			target := base.Route + "archive-" + strings.TrimPrefix(digestBytes(raw), "sha256:")[:16] + ".json"
			if err = p.writeAsset(strings.TrimPrefix(target, "/"), raw); err != nil {
				return nil, err
			}
			chunks = append(chunks, target)
			buffer = buffer[:0]
		}
	}
	j.Archive = strings.Join(chunks, " ")
	if len(chunks) > 0 {
		j.Limit = p.text("forum.hubLimit", "shown", p.integer(len(j.Stories)), "total", p.integer(j.Total))
	}
	return j, nil
}

const forumScreen = "/assets/app/forum-01-forum-feed-720w.webp"
