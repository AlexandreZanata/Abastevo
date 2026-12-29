package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
)

func TestModernHeadersMustMirrorTheMessage(t *testing.T) {
	for _, tc := range []struct {
		version, method, name, meta string
		code                        int
	}{
		{modern, "tools/call", readTool, modern, 0},
		{modern, "tools/call", "=?base64?YW5wX3dlZWtseV9wcmljZQ==?=", modern, 0},
		{modern, "tools/call", budgetTool, modern, -32020},
		{modern, "tools/call", "", modern, -32020},
		{modern, "ping", readTool, modern, -32020},
		{modern, "tools/call", readTool, protocol, -32020},
		{protocol, "tools/call", readTool, modern, -32020},
		{"", "tools/call", readTool, modern, -32020},
		{"2099-01-01", "tools/call", readTool, "2099-01-01", -32022},
	} {
		req := httptest.NewRequest("POST", "https://example.invalid/mcp", nil)
		req.Header.Set("Mcp-Protocol-Version", tc.version)
		req.Header.Set("Mcp-Method", tc.method)
		req.Header.Set("Mcp-Name", tc.name)
		req.Header.Set("Accept", "application/json, text/event-stream")
		params, _ := json.Marshal(object{"name": readTool, "_meta": object{
			metaVersion: tc.meta, metaCapabilities: object{},
		}})
		msg := rpc{Method: "tools/call", ID: json.RawMessage("1"), Params: params}
		w := httptest.NewRecorder()
		ok := validateHeaders(w, req, msg)
		if tc.code == 0 && ok {
			continue
		}
		var result struct{ Error struct{ Code int } }
		if ok || w.Code != 400 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Error.Code != tc.code || tc.code == 0 {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}

func connectForTools(t *testing.T, ledger *app.Service, owner app.Proof, prepare bool) string {
	t.Helper()
	req := domain.Request{Client: domain.Client{ID: "example", Redirect: "https://client.invalid/cb"}, Scope: "prices.read budget.prepare", Challenge: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"}
	id := ledger.Preview("page", owner, req)
	_, code, ok := ledger.Decide("page", owner, id, true, prepare)
	if !ok {
		t.Fatal("consent")
	}
	token, ok := ledger.Exchange(t.Context(), code, req.Client.ID, req.Client.Redirect, "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if !ok {
		t.Fatal("exchange")
	}
	return token.Token
}

// The two envelopes carry identical Abastevo metadata. Only the canonical
// brand assets are advertised, even behind a forwarding proxy.
func TestMCPServerIdentityUsesOnlyTheCanonicalBrand(t *testing.T) {
	now := time.Unix(1800000000, 0)
	owner := app.Proof{Owner: "owner", Expires: now.Unix() + 600}
	ledger := app.New(func() time.Time { return now }, func(_ context.Context, p app.Proof) bool { return p == owner })
	if !ledger.Open("page", owner) {
		t.Fatal("open")
	}
	token := connectForTools(t, ledger, owner, false)
	s := server{Config: Config{Origin: "https://chat.example.invalid"}, ledger: ledger, slots: make(chan struct{}, 1)}
	for _, version := range []string{protocol, modern} {
		method := "initialize"
		params := object{}
		if version == modern {
			method = "server/discover"
			params["_meta"] = object{metaVersion: modern, metaCapabilities: object{}}
		}
		body, err := json.Marshal(object{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		for _, status := range []int{400, 403, 200} {
			r := httptest.NewRequest("POST", s.Origin+"/mcp", bytes.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("MCP-Protocol-Version", version)
			if version == modern {
				r.Header.Set("Mcp-Method", method)
			}
			if status == 400 {
				r.Host = "outside.invalid"
			}
			if status == 403 {
				r.Header.Set("Origin", "https://outside.invalid")
			}
			r.Header.Set("X-Forwarded-Host", "outside.invalid")
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != status || bytes.Contains(w.Body.Bytes(), []byte("outside.invalid")) {
				t.Fatalf("%s status %d wanted %d, origin must not be reflected", version, w.Code, status)
			}
			if status != 200 {
				continue
			}
			var response struct{ Result object }
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			info := response.Result["serverInfo"]
			if version == modern {
				info = response.Result["_meta"].(object)[metaServer]
			}
			identity := info.(object)
			want := []any{
				object{"src": "https://abastevo.com.br/assets/brand/icon-512.png", "mimeType": "image/png", "sizes": []any{"512x512"}},
				object{"src": "https://abastevo.com.br/assets/brand/icon-192.png", "mimeType": "image/png", "sizes": []any{"192x192"}},
			}
			if identity["name"] != "abastevo" || identity["title"] != "Abastevo" || identity["websiteUrl"] != "https://abastevo.com.br/" || !reflect.DeepEqual(identity["icons"], want) {
				t.Errorf("unexpected %s identity %+v", version, identity)
			}
		}
	}
}
