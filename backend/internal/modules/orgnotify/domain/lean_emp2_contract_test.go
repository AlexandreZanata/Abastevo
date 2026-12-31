package domain_test

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Emp2Notice.lean.

type leanValue struct {
	Type, Text string
	N          int
}

func leanID(n int) string {
	if n == 0 {
		return "member-zero"
	}
	return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n)
}

func (v leanValue) write() string {
	switch v.Type {
	case "id":
		return leanID(v.N)
	case "count":
		return strconv.Itoa(v.N)
	case "date":
		return "2026-11-14"
	default:
		return v.Text
	}
}

func TestLeanEmp2NoticeRequest(t *testing.T) {
	type in struct {
		Kind, Key, Template string
		Params              map[string]leanValue
		Recipients          []int
	}
	type out struct {
		OK         bool
		Link       *leanValue
		Recipients []int
		Params     int
	}
	kinds := catalog(t)
	leancontract.Replay(t, "emp2/notice-request", func(c in) out {
		request := domain.Request{Key: c.Key, Kind: c.Kind, Template: c.Template, Params: map[string]string{}}
		for name, value := range c.Params {
			request.Params[name] = value.write()
		}
		for _, person := range c.Recipients {
			request.Recipients = append(request.Recipients, leanID(person))
		}
		notice, err := kinds.Prepare(request)
		if err != nil {
			return out{}
		}
		got := out{OK: true, Params: len(notice.Params)}
		for name, value := range notice.Params {
			if value != request.Params[name] {
				t.Errorf("%+v: the parameter %s became %q", c, name, value)
			}
		}
		if notice.Link != "" {
			id := c.Params["report_id"]
			if notice.Link != "/reports/"+id.write() {
				t.Errorf("%+v: the link is %q", c, notice.Link)
			}
			got.Link = &id
		}
		for _, person := range notice.Recipients {
			n, err := strconv.Atoi(person[24:])
			if err != nil {
				t.Fatal(err)
			}
			got.Recipients = append(got.Recipients, n)
		}
		// Another order of the people is the same request.
		slices.Reverse(request.Recipients)
		if again, err := kinds.Prepare(request); err != nil || again.Hash != notice.Hash {
			t.Errorf("%+v: the order of the people changed the request", c)
		}
		return got
	})
}

// The count of the hour is a row in the database; here the limit that it receives is compared in the same way.
func TestLeanEmp2NoticeOutcome(t *testing.T) {
	type in struct {
		Mandatory, Eligible, Muted bool
		Used                       int
	}
	type out struct {
		Outcome domain.Outcome
		Reason  domain.Reason
		Used    int
	}
	leancontract.Replay(t, "emp2/notice-outcome", func(c in) out {
		kind := reportKind()
		if c.Mandatory {
			kind = securityKind()
		}
		if (catalog(t).Mutable(kind.Name) == nil) == c.Mandatory {
			t.Errorf("%+v: the preference of a mandatory kind can be changed", c)
		}
		reason := domain.Screen(kind, c.Eligible, c.Muted)
		if reason == "" && c.Used >= domain.HourlyLimit {
			reason = domain.Limited
		}
		if reason != "" {
			return out{Outcome: domain.Suppressed, Reason: reason, Used: c.Used}
		}
		return out{Outcome: domain.Delivered, Used: c.Used + 1}
	})
}
