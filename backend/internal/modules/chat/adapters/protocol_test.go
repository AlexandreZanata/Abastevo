package adapters

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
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
