package native

import (
	"context"
	"html"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/adapters/prepared"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/application"
)

const FineListingPage = "https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/multas-aplicadas-com-vencimento-a-partir-de-2016"

type FineRef struct{ URL, Period string }

// FineListing is what the page of the fines offers: the files that have a known
// form, and the addresses of files of data that are not in the contract.
type FineListing struct {
	Refs    []FineRef
	Unknown []string
}

var fineHref = regexp.MustCompile(`(?i)\bhref\s*=\s*(?:"([^"<>]{1,1000})"|'([^'<>]{1,1000})')`)

// fineData names a file with rows. Documents and pages have nothing to read.
var fineData = regexp.MustCompile(`(?i)\.(csv|xls|xlsx|ods|zip)$`)

// fineEnding is what the site adds to the address of a file to show it on a page
// or to download it.
var fineEnding = regexp.MustCompile(`/(view|@@download(/.*)?)$`)

// ParseFineListingPage returns the hrefs of the verified source resources.
// Grouped periods stay grouped; the misnamed2021 CSV keeps its actual filename.
// Unverified formats/URLs never invent coverage, and labels are not evidence:
// they are named in Unknown, even when the page has no known file and is refused.
func ParseFineListingPage(page string, body []byte) (FineListing, error) {
	if page != FineListingPage || len(body) == 0 || len(body) > MaxListingBytes {
		return FineListing{}, refused("fine listing identity or budget")
	}
	base, _ := url.Parse(page)
	seen, unknown := map[string]bool{}, map[string]bool{}
	var out FineListing
	for _, match := range fineHref.FindAllSubmatch(body, -1) {
		href := string(match[1])
		if href == "" {
			href = string(match[2])
		}
		u, e := url.Parse(html.UnescapeString(strings.TrimSpace(href)))
		if e != nil {
			continue
		}
		target := base.ResolveReference(u)
		raw := target.String()
		period, e := FineResourcePeriod(raw)
		if e != nil {
			if fineFile(target) {
				unknown[fineAddress(target)] = true
			}
			continue
		}
		if seen[raw] {
			continue
		}
		seen[raw] = true
		out.Refs = append(out.Refs, FineRef{URL: raw, Period: period})
	}
	for address := range unknown {
		// Another form of the link of a file that is read is not another file.
		if !seen[fineEnding.ReplaceAllString(address, "")] {
			out.Unknown = append(out.Unknown, address)
		}
	}
	sort.Strings(out.Unknown)
	if len(out.Refs) == 0 {
		return out, refused("fine verified source hrefs unavailable")
	}
	sort.Slice(out.Refs, func(i, j int) bool { return out.Refs[i].URL < out.Refs[j].URL })
	return out, nil
}

// fineFile says whether a link is a file of data about fines: it is in the
// folder of the fines, or its name says so.
func fineFile(u *url.URL) bool {
	name := strings.ToLower(path.Base(fineEnding.ReplaceAllString(u.Path, "")))
	return fineData.MatchString(name) &&
		(strings.HasPrefix(name, "multas") || u.Host == "www.gov.br" && strings.HasPrefix(u.Path, FineResourcePrefix))
}

// fineAddress is the link without what may be private or change at every visit.
func fineAddress(u *url.URL) string {
	return (&url.URL{Scheme: "https", Host: u.Host, Path: u.Path, RawPath: u.RawPath}).String()
}

// InspectFineFile verifies the private file against its fetch identity before
// discovery freezes that identity into an import job. It parses no private rows.
func InspectFineFile(ctx context.Context, path string, ref FineRef, identity prepared.InputIdentity) (application.InventoryEntry, error) {
	if ValidateFineResourceSelection(ref.URL, ref.Period) != nil {
		return application.InventoryEntry{}, refused("fine inspection selection")
	}
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return application.InventoryEntry{}, refused("fine inspection file")
	}
	f, e := os.Open(path)
	if e != nil {
		return application.InventoryEntry{}, refused("fine inspection unavailable")
	}
	defer f.Close()
	current, e := f.Stat()
	if e != nil || !os.SameFile(info, current) {
		return application.InventoryEntry{}, refused("fine inspection replacement")
	}
	if e = verify(ctx, f, identity); e != nil {
		return application.InventoryEntry{}, e
	}
	return application.InventoryEntry{URL: ref.URL, Label: ref.Period, SHA256: identity.SHA256, Bytes: uint64(identity.Bytes)}, nil
}
