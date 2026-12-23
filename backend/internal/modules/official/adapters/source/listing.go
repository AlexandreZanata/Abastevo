package source

import (
	"html"
	"net/url"
	"regexp"
)

var linkTarget = regexp.MustCompile(`(?i)\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')`)

// StationWorkbooks returns the station workbooks linked by a listing page, in
// page order (newest week first) and without repetition. ANP named its older
// files in many ways, so the page is the only reliable list of them. A link
// outside the allowlist is not returned.
func StationWorkbooks(allow []Entry, pageURL string, page []byte) ([]string, error) {
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil, ErrURLRejected
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range linkTarget.FindAllSubmatch(page, -1) {
		target, err := base.Parse(html.UnescapeString(string(m[1]) + string(m[2])))
		if err != nil {
			continue
		}
		link := target.String()
		entry, err := Match(allow, link)
		if err != nil || entry.Kind != KindStationDetail || seen[link] {
			continue
		}
		seen[link] = true
		out = append(out, link)
	}
	return out, nil
}
