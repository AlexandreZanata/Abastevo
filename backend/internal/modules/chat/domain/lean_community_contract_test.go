package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanCommunityChatBudget(t *testing.T) {
	type in struct {
		Num, Den, Count, Days int64
		Known                 bool
		Litres                int
	}
	start := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "community/chat-budget", func(c in) *int64 {
		var cents *int64
		// Every state and fuel of the list is known, and nothing else is.
		states, fuels := strings.Fields(States), strings.Fields(Fuels)
		if !c.Known {
			states, fuels = []string{"XX", "sp", ""}, []string{"ETHANOL", "GASOLINE_PREMIUM"}
		}
		for i, state := range states {
			q := Quote{State: state, Fuel: fuels[i%len(fuels)], Start: start.Format(time.DateOnly),
				End: start.AddDate(0, 0, int(c.Days)).Format(time.DateOnly), Count: c.Count, Numerator: c.Num, Denominator: c.Den}
			b, err := q.Budget(c.Litres)
			if err != nil {
				cents = nil
				continue
			}
			if b.Quote != q || b.Litres != c.Litres {
				t.Errorf("the budget changed its survey: %+v", b)
			}
			cents = &b.Cents
		}
		return cents
	})
}

func TestLeanCommunityChatClient(t *testing.T) {
	type client struct {
		ID, Name, Callback, Method string
		Unlisted                   bool
		Secret                     *string
	}
	type in struct {
		Clients []client
		Tries   [][]string
	}
	type out struct {
		Valid     bool
		Directory []string
		Passes    []bool
	}
	leancontract.Replay(t, "community/chat-client", func(c in) out {
		var clients []Client
		var digests []ClientDigest
		for _, one := range c.Clients {
			clients = append(clients, Client{
				ID: one.ID, Name: one.Name, Redirect: one.Callback,
				Method: one.Method, Unlisted: one.Unlisted,
			})
			if one.Secret != nil {
				sum := sha256.Sum256([]byte(*one.Secret))
				digests = append(digests, ClientDigest{ID: one.ID, SHA256: hex.EncodeToString(sum[:])})
			}
		}
		registry, valid := NewRegistry("https://chat.invalid", clients, digests)
		answer := out{Valid: valid, Directory: []string{}, Passes: []bool{}}
		if valid {
			for _, listed := range ListedClients(clients) {
				answer.Directory = append(answer.Directory, listed.ID)
			}
		}
		for _, try := range c.Tries {
			answer.Passes = append(answer.Passes, registry.Authenticate(try[0], try[1], try[2]))
		}
		return answer
	})
}

func TestLeanCommunityChatRequest(t *testing.T) {
	type in struct{ Params [][]string }
	clients := []Client{
		{ID: "demo", Name: "Demo", Redirect: "https://client.invalid/cb"},
		{ID: "second", Name: "Second", Redirect: "https://second.invalid/cb"},
	}
	leancontract.Replay(t, "community/chat-request", func(c in) []string {
		var pairs []string
		for _, p := range c.Params {
			pairs = append(pairs, url.QueryEscape(p[0])+"="+url.QueryEscape(p[1]))
		}
		request, err := ParseRequest(strings.Join(pairs, "&"), clients, "https://chat.invalid/mcp")
		if err != nil {
			return []string{}
		}
		return []string{request.Client.ID, request.Client.Redirect, request.Scope}
	})
}
