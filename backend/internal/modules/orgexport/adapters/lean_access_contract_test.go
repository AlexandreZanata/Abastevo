package adapters_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/AccessExpiry.lean: numbers stand
// for ids and times are seconds. The case may carry a deadline that the server
// never writes, so the link is signed here with the documented binding.
func TestLeanAccessFileLink(t *testing.T) {
	const origin = "https://api.example.invalid"
	secret := []byte(strings.Repeat("synthetic-", 4))
	tokens, err := adapters.NewTokens(origin, secret)
	if err != nil {
		t.Fatal(err)
	}
	id := func(kind, n int) string { return fmt.Sprintf("7b0e2a54-0000-4000-8000-%011d%d", kind, n) }
	type in struct {
		Member, Document, Company, Revision int
		Issued, Expires, Now                int64
		Genuine                             bool
	}
	// An export never changes: another version is another file, with another digest.
	ask := func(company, member, document, revision int) (kernel.OrgScope, app.Requester, domain.Object) {
		org, err := kernel.ParseOrgID(id(1, company))
		if err != nil {
			t.Fatal(err)
		}
		scope, err := kernel.NewOrgScope(org)
		if err != nil {
			t.Fatal(err)
		}
		return scope, app.Requester{AccountID: id(2, member), MembershipID: id(3, member)}, domain.Object{OrgID: id(1, company), ExportID: id(4, document),
			SHA256: strings.Repeat(fmt.Sprint(revision), 64), MediaType: "text/csv", Bytes: 9, Rows: 1}
	}
	leancontract.Replay(t, "access/file-link", func(c in) bool {
		scope, member, object := ask(1, 1, 1, 1)
		binding, err := json.Marshal([]any{"orgexport.access.v1", origin, object.OrgID, member.AccountID, member.MembershipID,
			object.ExportID, object.SHA256, object.MediaType, object.Bytes, object.Rows})
		if err != nil {
			t.Fatal(err)
		}
		signer := secret
		if !c.Genuine {
			signer = []byte(strings.Repeat("different-", 4))
		}
		payload := fmt.Sprintf(`{"id":%q,"iat":%d,"exp":%d}`, id(9, 1), c.Issued, c.Expires)
		link := httpapi.Seal(signer, httpapi.FilterHash(string(binding)), payload, time.Unix(c.Issued, 0))
		if c.Genuine && c.Expires == c.Issued+300 {
			// The end of its second: a part of a second never makes a link longer.
			issued, err := tokens.Issue(scope, member, object, id(9, 1), time.Unix(c.Issued, 999_000_000))
			if err != nil || issued.Token != link || issued.ExpiresAt.Unix() != c.Expires {
				t.Fatalf("%+v: the server issues another link: %v until %v", c, err, issued.ExpiresAt)
			}
		}
		scope, member, object = ask(c.Company, c.Member, c.Document, c.Revision)
		got, err := tokens.Verify(scope, member, object, link, time.Unix(c.Now, 0))
		if err == nil && got != id(9, 1) {
			t.Errorf("%+v: opened as %q", c, got)
		}
		return err == nil
	})
}
