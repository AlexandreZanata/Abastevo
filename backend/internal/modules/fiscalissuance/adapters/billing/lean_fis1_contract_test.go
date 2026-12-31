package billing

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractFis1Resume(t *testing.T) {
	type in struct {
		SalesOn    bool `json:"sales_on"`
		Links      [][]int
		State      string
		StatePlan  string `json:"state_plan"`
		StateSales bool   `json:"state_sales"`
		CanWrite   bool   `json:"can_write"`
		Pending    *struct {
			Operation, Member int
			Plan              string
			Link              []int
			Nonce, Reference  bool
		}
		Member, Operation int
		Plan              string
	}
	type out struct {
		Refused string
		Link    []int
	}
	id := func(n int) string { return fmt.Sprintf("20000000-0000-4000-8000-%012d", n) }
	slot := func(l []int) hostedLink {
		var h hostedLink
		if l[0] != 0 {
			h.id = fmt.Sprint("plink_test_", l[0])
		}
		if l[1] != 0 {
			h.url = fmt.Sprint("https://buy.stripe.com/test_", l[1])
		}
		return h
	}
	leancontract.Replay(t, "fis1/billing-resume", func(c in) out {
		s := &Service{sales: c.SalesOn, links: map[string][]hostedLink{}}
		for _, l := range c.Links {
			s.links[c.Plan] = append(s.links[c.Plan], slot(l))
		}
		var pending *db.CheckoutAttemptsRow
		if p := c.Pending; p != nil {
			nonce := bytes.Repeat([]byte{7}, 32)
			assigned := slot(p.Link)
			pending = &db.CheckoutAttemptsRow{OperationID: id(p.Operation), Member: id(p.Member), Plan: p.Plan, Nonce: nonce,
				LinkDigest: digest(assigned.id), LinkUrlDigest: digest(assigned.url), ReferenceDigest: digest(reference(nonce))}
			if !p.Nonce {
				pending.Nonce = nonce[:31]
				pending.ReferenceDigest = digest(reference(pending.Nonce))
			}
			if !p.Reference {
				pending.ReferenceDigest = digest("another reference")
			}
		}
		link, err := s.replayLink(app.Status{State: c.State, Plan: c.StatePlan, Sales: c.StateSales,
			CanWrite: c.CanWrite}, pending,
			id(c.Member), id(c.Operation), c.Plan)
		switch {
		case errors.Is(err, app.ErrConflict):
			return out{Refused: "conflict"}
		case errors.Is(err, app.ErrUnavailable):
			return out{Refused: "unavailable"}
		case err != nil:
			return out{Refused: err.Error()}
		}
		for _, l := range c.Links {
			if slot(l) == link {
				return out{Link: l}
			}
		}
		return out{Refused: "a link outside the catalog"}
	})
}
