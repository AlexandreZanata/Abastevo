package http

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"
)

// leanCounter is a pool whose server accepts every statement and stores
// nothing: enough for the counter of the calls, and no database.
func leanCounter(t *testing.T) *pgxpool.Pool {
	t.Helper()
	config, err := pgxpool.ParseConfig("postgres://nobody@127.0.0.1:1/none?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	config.ConnConfig.DialFunc = func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			backend := pgproto3.NewBackend(server, server)
			if _, err := backend.ReceiveStartupMessage(); err != nil {
				return
			}
			backend.Send(&pgproto3.AuthenticationOk{})
			for _, setting := range [][2]string{{"standard_conforming_strings", "on"}, {"client_encoding", "UTF8"}} {
				backend.Send(&pgproto3.ParameterStatus{Name: setting[0], Value: setting[1]})
			}
			for {
				backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
				if backend.Flush() != nil {
					return
				}
				if message, err := backend.Receive(); err != nil {
					return
				} else if _, query := message.(*pgproto3.Query); !query {
					return
				}
				backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("INSERT 0 1")})
			}
		}()
		return client, nil
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// The model is in contracts/lean/Abastevo/Rules/AccessApi.lean: times are seconds.
// The key comes from the cache, where the calls of this instance are counted too:
// a case ends with what the next request finds there. The sum of the instances is SQL.
func TestLeanAccessAPIDoor(t *testing.T) {
	const workspace, id = "7b0e2a54-0000-4000-8000-000000000301", "7b0e2a54-0000-4000-8000-000000000302"
	pool := leanCounter(t)
	verifier, err := domain.NewKeyVerifier([]byte(strings.Repeat("synthetic-", 4)), nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := domain.NewBearer(id, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	digest, err := verifier.Digest(workspace, right)
	if err != nil {
		t.Fatal(err)
	}
	type in struct {
		Now                                          int64
		WorkspaceActive, RightSecret, AddressAllowed bool
		State                                        string
		Issued, Expires, Overlap                     int64
		Scopes, Needs                                []string
		Cost, Used, Monthly                          int64
		Status                                       int
	}
	type out struct {
		Answer string
		Used   int64
	}
	leancontract.Replay(t, "access/api-door", func(c in) out {
		entry := adapters.AuthEntry{
			Key: domain.KeyMetadata{ID: id, WorkspaceID: workspace, State: c.State, Scopes: c.Scopes, IPAllowlist: []string{"192.0.2.0/24"},
				IssuedAt: time.Unix(c.Issued, 0), ExpiresAt: time.Unix(c.Expires, 0)},
			Verifier: digest, Plan: domain.Plan{MonthlyCalls: c.Monthly}, WorkspaceState: "SUSPENDED", CallsUsed: c.Used,
		}
		if c.WorkspaceActive {
			entry.WorkspaceState = "ACTIVE"
		}
		if c.Overlap != 0 {
			entry.Key.OverlapUntil = time.Unix(c.Overlap, 0)
		}
		clock := func() time.Time { return time.Unix(c.Now, 0) }
		store := &adapters.Store{Pool: pool, Verifier: verifier, AuthCache: adapters.NewAuthCache(4, 0, clock), Now: clock}
		store.AuthCache.Put(id, entry)
		address, secret, served := "198.51.100.7", strings.Repeat("b", 64), false
		if c.AddressAllowed {
			address = "192.0.2.7"
		}
		if c.RightSecret {
			secret = strings.Repeat("a", 64)
		}
		handler := DataHandler{Store: store, Now: clock, ClientIP: func(*http.Request) netip.Addr { return netip.MustParseAddr(address) }}.
			authed("prices", c.Needs, c.Cost, func(w http.ResponseWriter, _ *http.Request, _ adapters.AuthEntry) (int, bool) {
				served = true
				w.WriteHeader(c.Status)
				return c.Status, false
			})
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/data/stations", nil)
		r.Header.Set("Authorization", "Bearer abv_data_"+id+"."+secret)
		w := httptest.NewRecorder()
		handler(w, r)
		after, kept := store.AuthCache.Get(id)
		if !kept {
			t.Fatal("the key left the cache")
		}
		if served {
			if w.Header().Get("Abastevo-Call-Cost") != strconv.FormatInt(c.Cost, 10) || w.Header().Get("Abastevo-Source-Attribution") != domain.ANPAttribution {
				t.Errorf("%+v: the answer does not say its cost or its source: %v", c, w.Header())
			}
			return out{strconv.Itoa(w.Code), after.CallsUsed}
		}
		var body struct{ Error struct{ Code string } }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err, w.Body)
		}
		if w.Code == http.StatusTooManyRequests && w.Header().Get("Retry-After") == "" {
			t.Errorf("%+v: a refusal of the quota without Retry-After", c)
		}
		return out{strconv.Itoa(w.Code) + " " + body.Error.Code, after.CallsUsed}
	})
}
