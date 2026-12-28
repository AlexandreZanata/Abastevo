package adapters

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
)

const (
	protocol         = "2025-11-25"
	modern           = "2026-07-28"
	metaVersion      = "io.modelcontextprotocol/protocolVersion"
	metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServer       = "io.modelcontextprotocol/serverInfo"
)

func supportedVersions() []string {
	return []string{modern, protocol}
}

// A modern request must prove its HTTP metadata agrees with the actual RPC.
// Neither the reflected name nor the self-reported client identifies an owner.
func validateHeaders(w http.ResponseWriter, r *http.Request, msg rpc) bool {
	version := single(r, "MCP-Protocol-Version")
	var params struct {
		Name string                     `json:"name"`
		URI  string                     `json:"uri"`
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	if len(msg.Params) > 0 && json.Unmarshal(msg.Params, &params) != nil {
		return badRequest(w, msg, -32602, "Invalid params", nil)
	}
	mismatch := func() bool { return badRequest(w, msg, -32020, "Header mismatch", nil) }
	if len(r.Header.Values("MCP-Protocol-Version")) > 1 {
		return mismatch()
	}
	if version == protocol || (version == "" && msg.Method == "initialize" && len(r.Header.Values("MCP-Protocol-Version")) == 0) {
		if params.Meta[metaVersion] != nil || len(r.Header.Values("Mcp-Method")) != 0 || len(r.Header.Values("Mcp-Name")) != 0 {
			return mismatch()
		}
		return true
	}
	if version == "" {
		return mismatch()
	}
	if version != modern {
		return badRequest(w, msg, -32022, "Unsupported protocol version", object{"requested": version, "supported": supportedVersions()})
	}
	var declared string
	var capabilities object
	if json.Unmarshal(params.Meta[metaVersion], &declared) != nil || json.Unmarshal(params.Meta[metaCapabilities], &capabilities) != nil || capabilities == nil {
		return badRequest(w, msg, -32602, "Invalid params", nil)
	}
	if version != declared || single(r, "Mcp-Method") != msg.Method {
		return mismatch()
	}
	switch msg.Method {
	case "tools/call", "prompts/get", "resources/read":
		expected := params.Name
		if msg.Method == "resources/read" {
			expected = params.URI
		}
		actual := single(r, "Mcp-Name")
		if strings.HasPrefix(actual, "=?base64?") && strings.HasSuffix(actual, "?=") {
			decoded, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSuffix(strings.TrimPrefix(actual, "=?base64?"), "?="))
			if err != nil {
				return mismatch()
			}
			actual = string(decoded)
		}
		if actual == "" || actual != expected {
			return mismatch()
		}
	default:
		if len(r.Header.Values("Mcp-Name")) != 0 {
			return mismatch()
		}
	}
	return true
}

func badRequest(w http.ResponseWriter, msg rpc, code int, reason string, data object) bool {
	err := object{"code": code, "message": reason}
	if data != nil {
		err["data"] = data
	}
	reply := object{"jsonrpc": "2.0", "error": err}
	if validID(msg.ID) {
		reply["id"] = msg.ID
	}
	write(w, http.StatusBadRequest, reply)
	return false
}
