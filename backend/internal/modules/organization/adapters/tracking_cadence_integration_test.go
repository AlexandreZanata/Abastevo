//go:build integration

package adapters_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/auth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func TestTrackingCadenceChainedProofIsSingleUseAndLimitedToNewGPSReceipts(t *testing.T) {
	x := trackingFixture(t)
	d := x.syncFixtureState
	x.inForce(t)
	session := onboardingID(t)
	start := x.startTracking(t, d, session, 1, "PRECISE", 2)
	// This fixture ordinarily verifies challenges only. Match the identity-v1
	// HTTP runtime, which also issues them through the same restricted role.
	if _, err := d.f.Admin.Exec(t.Context(), "GRANT INSERT ON identity_challenges TO "+pgx.Identifier{d.f.RuntimeRole}.Sanitize()+";GRANT SELECT,INSERT,UPDATE ON identity_rate_windows TO "+pgx.Identifier{d.f.RuntimeRole}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	accounts := *d.accounts
	accounts.Store, accounts.Clock = accountpg.NewPGStore(d.f.Runtime), syncHTTPClock{}
	if err := enterprisesuite.Register(router, enterprisesuite.Options{Enabled: true, Origin: deviceTestOrigin,
		CursorSecret: bytes.Repeat([]byte{93}, 32), Pool: d.f.Runtime, Accounts: &accounts}); err != nil {
		t.Fatal(err)
	}
	path := "/v1/orgs/" + d.scope.OrgID().String() + "/sync/operations"
	signer := d.person.signer
	request := func(nonce, path string, ops ...protocol.Operation) *http.Request {
		t.Helper()
		var entries []json.RawMessage
		for _, op := range ops {
			entries = append(entries, op.CanonicalBytes())
		}
		body := syncHTTPBody(d.deviceFixtureState, entries...)
		if nonce == "" {
			return deviceSignedRequest(t, d.registrar, signer, path, body, time.Time{})
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, deviceTestOrigin+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		now := time.Now().Unix()
		created, expires := fmt.Sprint(now), fmt.Sprint(now+120)
		r.Header.Set(auth.HeaderCreated, created)
		r.Header.Set(auth.HeaderExpires, expires)
		r.Header.Set(auth.HeaderKeyID, signer.fingerprint)
		r.Header.Set(auth.HeaderNonce, nonce)
		lines := auth.BaseLines(r, deviceTestHost, created, expires, signer.fingerprint, nonce, raw, true)
		r.Header.Set(auth.HeaderSignature, deviceSignLines(t, signer.key, lines))
		return r
	}
	dispatch := func(r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	next := func(r *http.Request, want int, renew bool) string {
		t.Helper()
		w := dispatch(r)
		nonce := w.Header().Get("Abastevo-Next-GPS-Nonce")
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || (nonce != "") != renew ||
			renew && (!strings.Contains(w.Body.String(), `"result":"ACCEPTED"`) || strings.Contains(w.Body.String(), nonce)) {
			t.Fatalf("status %d, continuation %v, expected %d / %v", w.Code, nonce != "", want, renew)
		}
		return nonce
	}
	makeOp := func(i int) protocol.Operation { return x.batchOp(t, d, session, i, []int{i * 3}, nil) }
	first, second := makeOp(1), makeOp(2)
	nonce := next(request("", path, first), 200, true)
	next(request("", path, first), 200, false) // a replay has no new receipt
	next(request("", path, start), 200, false)
	next(request(nonce, path, start), 401, false)
	next(request(nonce, path, second, start), 401, false)
	next(request(nonce, "/v1/orgs/"+onboardingID(t)+"/sync/operations", second), 401, false)
	// One of two concurrently signed deliveries may use the challenge.
	reqs := []*http.Request{request(nonce, path, second), request(nonce, path, second)}
	replies := make([]*httptest.ResponseRecorder, len(reqs))
	var wait sync.WaitGroup
	for i := range reqs {
		wait.Add(1)
		go func() { defer wait.Done(); replies[i] = dispatch(reqs[i]) }()
	}
	wait.Wait()
	ok, denied := 0, 0
	for _, w := range replies {
		n := w.Header().Get("Abastevo-Next-GPS-Nonce")
		if w.Code == 200 && n != "" {
			ok++
			nonce = n
		}
		if w.Code == 401 && n == "" {
			denied++
		}
	}
	if ok != 1 || denied != 1 {
		t.Fatalf("concurrent receipts accepted %d denied %d", ok, denied)
	}
	// More than the ordinary challenge cap in one session, no further challenges requested.
	for i := 3; i <= 62; i++ {
		nonce = next(request(nonce, path, makeOp(i)), 200, true)
	}
	next(request(nonce, path, first), 200, false)
}
