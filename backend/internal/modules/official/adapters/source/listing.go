package source

import (
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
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

// WeekLinks is one survey week of the listing page, with the period exactly as
// its header states it.
type WeekLinks struct {
	Start, End time.Time
	// Stations are the station workbooks inside the allowlist, in page order.
	Stations []string
	// Summaries are separate from station discovery, even in a summary-only week.
	Summaries []string
	// Refused are the station files outside of it. They are told, never asked for.
	Refused []string
	// other are the workbooks that do not say what they hold. They count only in
	// a week where no file says that it is of the stations.
	other []string
}

// HasFiles tells whether the page links a station file for the week, also one
// that is refused.
func (w WeekLinks) HasFiles() bool { return len(w.Stations)+len(w.Refused) > 0 }

// maxWeekLinks bounds the links that are kept of one week, which has two files.
const maxWeekLinks = 20

var (
	// The start of a comment, or one whole tag.
	markup     = regexp.MustCompile(`<!--|<(?:"[^"]*"|'[^']*'|[^'">])*>`)
	commentEnd = regexp.MustCompile(`^-?>|--!?>`)
	scriptTag  = regexp.MustCompile(`(?i)^<script\b`)
	scriptEnd  = regexp.MustCompile(`(?i)</script\s*>`)
	styleTag   = regexp.MustCompile(`(?i)^<style\b`)
	styleEnd   = regexp.MustCompile(`(?i)</style\s*>`)
	// Tags that only dress a text, and so do not end it.
	inlineTag = regexp.MustCompile(`(?i)^</?(?:strong|b|em|i|span|u|font|small|sup)\b`)
	linkTag   = regexp.MustCompile(`(?i)^<(/?)a\b`)
	// The first date may leave its year to the second one, as in the pages of 2023.
	weekHeader = regexp.MustCompile(`(?i)^\D{0,20}(\d{1,2})/(\d{1,2})(?:/(\d{4}))?\s*(?:a|à|até|-|–)\s*(\d{1,2})/(\d{1,2})/(\d{4})\D{0,20}$`)
	dataFile   = regexp.MustCompile(`(?i)\.(?:xlsx|xlsm|xls|ods|csv|zip)$`)
	summaryOf  = regexp.MustCompile(`(?i)resumo|m[eé]dios`)
	stationsOf = regexp.MustCompile(`(?i)posto|revend`)
)

// Weeks groups the station files of a listing page under their week headers, in
// page order. A header is a text that holds only a period, so a notice that
// mentions dates is not one; one whose dates do not exist ends the week before
// it, because the links that follow are not of that week.
func Weeks(allow []Entry, pageURL string, page []byte) ([]WeekLinks, error) {
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil, ErrURLRejected
	}
	var weeks []WeekLinks
	known := map[[2]time.Time]int{}
	current := -1 // the week whose links are being read
	var text []byte
	link := ""
	endBlock := func() string {
		block := strings.Join(strings.Fields(html.UnescapeString(string(text))), " ")
		text = text[:0]
		if m := weekHeader.FindStringSubmatch(block); m != nil {
			current = -1
			if start, end, ok := headerPeriod(m); ok {
				period := [2]time.Time{start, end}
				at, seen := known[period]
				if !seen {
					at = len(weeks)
					known[period] = at
					weeks = append(weeks, WeekLinks{Start: start, End: end})
				}
				current = at
			}
		}
		return block
	}
	for {
		tag := markup.FindIndex(page)
		if tag == nil {
			break
		}
		text = append(text, page[:tag[0]]...)
		name := page[tag[0]:tag[1]]
		page = page[tag[1]:]
		page = page[hiddenAfter(name, page):]
		if inlineTag.Match(name) {
			continue
		}
		block := endBlock()
		anchor := linkTag.FindSubmatch(name)
		if anchor == nil {
			continue
		}
		if len(anchor[1]) == 0 {
			link = ""
			if m := linkTarget.FindSubmatch(name); m != nil {
				link = html.UnescapeString(string(m[1]) + string(m[2]))
			}
			continue
		}
		if link != "" && current >= 0 {
			weeks[current].add(allow, base, link, block)
		}
		link = ""
	}
	for i := range weeks {
		if len(weeks[i].Stations) == 0 {
			weeks[i].Stations = weeks[i].other
		}
		weeks[i].other = nil
	}
	return weeks, nil
}

// hiddenAfter returns how much of the rest of a page belongs to a comment, a
// script or a style that starts here. One without an end hides the whole rest, as
// in a browser, and so nothing is searched twice: a broken page costs no more
// time than a good one.
func hiddenAfter(tag, rest []byte) int {
	var end []int
	switch {
	case string(tag) == "<!--":
		end = commentEnd.FindIndex(rest)
	case scriptTag.Match(tag):
		end = scriptEnd.FindIndex(rest)
	case styleTag.Match(tag):
		end = styleEnd.FindIndex(rest)
	default:
		return 0
	}
	if end == nil {
		return len(rest)
	}
	return end[1]
}

func (w *WeekLinks) add(allow []Entry, base *url.URL, link, label string) {
	target, err := base.Parse(link)
	if err != nil || !dataFile.MatchString(target.Path) {
		return
	}
	says := label + " " + path.Base(target.Path)
	if summaryOf.MatchString(says) {
		address := target.String()
		entry, err := Match(allow, address)
		if err == nil && (entry.Kind == KindWeeklySummary || entry.Kind == KindListedWorkbook) && len(w.Summaries) < maxWeekLinks && !slices.Contains(w.Summaries, address) {
			w.Summaries = append(w.Summaries, address)
		}
		return
	}
	link = target.String()
	into := &w.Stations
	if !stationsOf.MatchString(says) {
		into = &w.other
	}
	if entry, err := Match(allow, link); err != nil {
		into = &w.Refused
	} else if entry.Kind != KindStationDetail && entry.Kind != KindListedWorkbook {
		return
	}
	if len(*into) < maxWeekLinks && !slices.Contains(*into, link) {
		*into = append(*into, link)
	}
}

// headerPeriod reads the two dates of a week header.
func headerPeriod(m []string) (start, end time.Time, ok bool) {
	end, ok = calendarDay(m[6], m[5], m[4])
	if !ok {
		return start, end, false
	}
	if m[3] != "" {
		start, ok = calendarDay(m[3], m[2], m[1])
		return start, end, ok
	}
	if start, ok = calendarDay(m[6], m[2], m[1]); ok && start.After(end) {
		start, ok = calendarDay(strconv.Itoa(end.Year()-1), m[2], m[1])
	}
	return start, end, ok
}

func calendarDay(year, month, day string) (time.Time, bool) {
	t, err := time.Parse("2006-1-2", year+"-"+month+"-"+day)
	return t, err == nil
}

// UnderRoot reports whether a refused link is inside a folder of the survey
// files, where only its name or form is wrong and not its address.
func UnderRoot(allow []Entry, link string) bool {
	target, err := url.Parse(link)
	if err != nil || target.Scheme != "https" {
		return false
	}
	return slices.ContainsFunc(allow, func(e Entry) bool {
		return e.Kind == KindListedWorkbook && strings.EqualFold(target.Hostname(), e.Host) &&
			strings.HasPrefix(path.Clean(target.Path), e.PathPrefix)
	})
}
