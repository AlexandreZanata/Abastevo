package feed

import (
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanCommunityItemTime(t *testing.T) {
	type in struct {
		Read      int64
		Published *int64
		Form      string
	}
	leancontract.Replay(t, "community/forum-item-time", func(c in) *int64 {
		date := ""
		if c.Published != nil {
			at := time.Unix(*c.Published, 0).UTC()
			date = map[string]string{"rss": "<pubDate>" + at.Format(time.RFC1123Z) + "</pubDate>",
				"atom": "<updated>" + at.Format(time.RFC3339) + "</updated>"}[c.Form]
		}
		feed := fmt.Sprintf(map[string]string{
			"rss": `<rss version="2.0"><channel><item><title>A</title>` +
				`<link>https://news.invalid/a</link>%s</item></channel></rss>`,
			"atom": `<feed xmlns="http://www.w3.org/2005/Atom"><entry><title>A</title>` +
				`<link href="https://news.invalid/a"/>%s</entry></feed>`,
		}[c.Form], date)
		items, err := NewFeedParser().Parse([]byte(feed), time.Unix(c.Read, 0))
		if err != nil || len(items) == 0 {
			return nil
		}
		at := items[0].PublishedAt.Unix()
		return &at
	})
}
