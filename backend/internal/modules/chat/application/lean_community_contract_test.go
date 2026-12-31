package application

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// A history of one account: the same calls as the HTTP adapter makes, in the
// same order, with the codes, tokens and receipts that the service gave.
func TestLeanCommunityChatLedger(t *testing.T) {
	type op struct {
		Op      string
		N, M, K int
		A, B    bool
	}
	type in struct{ Ops []op }
	const browser = "key"
	leancontract.Replay(t, "community/chat-ledger", func(c in) []string {
		now, live := time.Unix(1_000_000, 0), true
		ctx := t.Context()
		s := New(func() time.Time { return now }, func(context.Context, Proof) bool { return live })
		owner := Proof{Owner: "owner", Family: "family", Expires: now.Unix() + 600}
		if !s.Open(browser, owner) {
			t.Fatal("the sign-in was refused")
		}
		client := domain.Client{ID: "demo", Name: "Demo", Redirect: "https://client.invalid/cb"}
		var codes, receipts, approvals []string
		tokens := map[int]string{}
		token := func(i int) string {
			if known := tokens[i]; known != "" {
				return known
			}
			return "no such token"
		}
		code := func(i int) string {
			if i < len(codes) {
				return codes[i]
			}
			return "no such code"
		}
		yes := func(ok bool, answer string) string {
			if ok {
				return answer
			}
			return "refused"
		}
		one := func(o op) string {
			switch o.Op {
			case "consent":
				p, ok := s.Browser(ctx, browser)
				if !ok {
					return "refused"
				}
				scope := domain.Read
				if o.A {
					scope += " " + domain.Prepare
				}
				id := s.Preview(browser, p, domain.Request{Client: client, Scope: scope, Challenge: digest(verifier)})
				_, given, ok := s.Decide(browser, p, id, true, o.B)
				if _, _, again := s.Decide(browser, p, id, true, o.B); again {
					t.Error("one consent was used twice")
				}
				if ok {
					codes = append(codes, given)
				}
				return yes(ok, "granted")
			case "exchange":
				given, ok := s.Exchange(ctx, code(o.N), client.ID, client.Redirect, verifier)
				if ok {
					tokens[o.N] = given.Token
				}
				return yes(ok, "token")
			case "steal":
				other := verifier[1:] + "x"
				_, a := s.Exchange(ctx, code(o.N), client.ID, client.Redirect, other)
				_, b := s.Exchange(ctx, code(o.N), "other", client.Redirect, verifier)
				_, d := s.Exchange(ctx, code(o.N), client.ID, client.Redirect+"/", verifier)
				return yes(a || b || d, "token")
			case "price":
				_, ok := s.Access(ctx, token(o.N))
				return yes(ok, "allowed")
			case "prepare":
				access, ok := s.Access(ctx, token(o.N))
				if !ok {
					return "refused"
				}
				receipt := s.Prepare(ctx, access, domain.Budget{Litres: o.M + 1}, strconv.Itoa(o.K))
				if receipt == "" {
					return "refused"
				}
				approval := ""
				for _, connection := range s.List(ctx, owner) {
					if p := connection.Pending; p != nil && p.Litres == o.M+1 && !known(approvals, p.ID) {
						approval = p.ID
					}
				}
				receipts, approvals = append(receipts, receipt), append(approvals, approval)
				return "receipt"
			case "status":
				access, ok := s.Access(ctx, token(o.N))
				if !ok {
					return "refused"
				}
				receipt := "no such receipt"
				if o.M < len(receipts) {
					receipt = receipts[o.M]
				}
				if state := s.Status(access, receipt); state != "" {
					return state
				}
				return "unknown"
			case "resolve":
				if o.N >= len(approvals) {
					return "refused"
				}
				if _, ok := s.Resolve(ctx, Proof{Owner: "other", Expires: owner.Expires}, approvals[o.N], o.A); ok {
					t.Error("another account decided a budget")
				}
				if _, ok := s.Resolve(ctx, owner, receipts[o.N], o.A); ok {
					t.Error("a receipt decided a budget")
				}
				_, ok := s.Resolve(ctx, owner, approvals[o.N], o.A)
				return yes(ok, map[bool]string{true: "file", false: "rejected"}[o.A])
			case "revoke":
				// The connection is found by its code, before or after its exchange.
				g := s.grants[digest(code(o.N))]
				s.RevokeToken("other", token(o.N))
				if g != s.grants[digest(code(o.N))] {
					t.Error("another client revoked a token")
				}
				return yes(g != nil && !s.Revoke(Proof{Owner: "other"}, g.ID) && s.Revoke(owner, g.ID), "done")
			case "wait":
				now = now.Add(time.Duration(o.N) * time.Second)
				s.List(ctx, owner)
				return "done"
			case "account":
				live = o.A
				return "done"
			}
			t.Fatalf("unknown operation %q", o.Op)
			return ""
		}
		answers := []string{}
		for _, o := range c.Ops {
			answers = append(answers, one(o))
		}
		return answers
	})
}

// The memory holds 512 grants of everybody together, and an expired one gives its place back.
func TestLeanCommunityChatMemoryIsBounded(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	s := New(func() time.Time { return now }, func(context.Context, Proof) bool { return true })
	grant := func(n int) bool {
		// Six grants is the limit of one account.
		browser := strconv.Itoa(n / 6)
		p := Proof{Owner: "owner" + browser, Family: "family", Expires: 1_000_000 + 600}
		if n > 512 {
			p.Expires += 601
		}
		if known, ok := s.Browser(t.Context(), browser); (!ok || known != p) && !s.Open(browser, p) {
			t.Fatal("the sign-in was refused")
		}
		request := domain.Request{Client: domain.Client{ID: "demo"}, Scope: domain.Read, Challenge: digest(verifier)}
		_, _, ok := s.Decide(browser, p, s.Preview(browser, p, request), true, false)
		return ok
	}
	for n := range 512 {
		if !grant(n) {
			t.Fatalf("grant %d was refused", n+1)
		}
	}
	if grant(512) || len(s.grants) != 512 {
		t.Fatalf("the memory took more than 512 grants: %d", len(s.grants))
	}
	now = now.Add(601 * time.Second)
	if !grant(513) || len(s.grants) != 1 {
		t.Fatalf("expired grants kept their places: %d", len(s.grants))
	}
}

func known(ids []string, id string) bool {
	for _, one := range ids {
		if one == id {
			return true
		}
	}
	return false
}
