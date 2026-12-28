package adapters

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

const statusTool = "fuel_budget_status"
const readTool = "anp_weekly_price"
const budgetTool = "prepare_fuel_budget"

func tool(name, description string) object {
	props := object{
		"state": object{"type": "string", "enum": strings.Fields(domain.States)},
		"fuel":  object{"type": "string", "enum": strings.Fields(domain.Fuels)},
	}
	required := []string{"state", "fuel"}
	scopes := []string{domain.Read}
	if name == budgetTool {
		props["litres"] = object{"type": "integer", "minimum": 1, "maximum": 1000}
		required = append(required, "litres")
	}
	if name == statusTool {
		props = object{"receipt": object{"type": "string", "minLength": 26, "maxLength": 26}}
		required = []string{"receipt"}
	}
	if name != readTool {
		scopes = append(scopes, domain.Prepare)
	}
	schemes := []object{{"type": "oauth2", "scopes": scopes}}
	return object{"name": name, "description": description,
		"inputSchema":     object{"type": "object", "properties": props, "required": required, "additionalProperties": false},
		"annotations":     object{"readOnlyHint": name != budgetTool, "destructiveHint": false, "openWorldHint": false, "idempotentHint": name != budgetTool},
		"securitySchemes": schemes, "_meta": object{"securitySchemes": schemes}}
}
func tools(a app.Access) []object {
	list := []object{tool(readTool, "Latest published ANP weekly sample mean per litre in one Brazilian state. Report mean_brl_per_litre with dates and observation count. Not a live price.")}
	if a.PrepareAllowed {
		list = append(list, tool(budgetTool, "Queue a monthly fuel budget for the signed-in user to review and download in Abastevo. Use the receipt to check progress. No payment or publication."),
			tool(statusTool, "Check a monthly budget receipt from this connection. Only Abastevo can confirm or reject it. No file is returned."))
	}
	return list
}

type rpc struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func validID(id json.RawMessage) bool {
	if len(id) == 0 || len(id) > 256 {
		return false
	}
	if id[0] == '"' {
		return true
	}
	_, err := strconv.ParseInt(string(id), 10, 64)
	return err == nil
}
func (s *server) mcp(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(single(r, "Authorization"), "Bearer ")
	var a app.Access
	if ok && len(token) >= 52 && len(token) <= 128 {
		a, ok = s.ledger.Access(r.Context(), token)
	} else {
		ok = false
	}
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+s.Origin+`/.well-known/oauth-protected-resource/mcp"`)
		w.WriteHeader(401)
		return
	}
	raw, err := body(r, "application/json")
	var msg rpc
	if err != nil || httpapi.DecodeJSON(raw, &msg) != nil || msg.Version != "2.0" || msg.Method == "" {
		w.WriteHeader(400)
		return
	}
	if !validateHeaders(w, r, msg) {
		return
	}
	if len(msg.ID) == 0 && strings.HasPrefix(msg.Method, "notifications/") {
		w.WriteHeader(202)
		return
	}
	if !validID(msg.ID) {
		w.WriteHeader(400)
		return
	}
	modernRequest := single(r, "Mcp-Protocol-Version") == modern
	respond := func(result object) {
		if modernRequest {
			result["resultType"] = "complete"
		}
		write(w, 200, object{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}
	fail := func(code int, text string) {
		write(w, 200, object{"jsonrpc": "2.0", "id": msg.ID, "error": object{"code": code, "message": text}})
	}
	info := object{"name": "abastevo", "version": "1.1.0"}
	caps := object{"tools": object{}}
	switch msg.Method {
	case "server/discover":
		if !modernRequest {
			fail(-32601, "Method not found")
			return
		}
		respond(object{"supportedVersions": supportedVersions(), "capabilities": caps, "_meta": object{metaServer: info}})
	case "initialize":
		if modernRequest {
			fail(-32601, "Method not found")
			return
		}
		respond(object{"protocolVersion": protocol, "capabilities": caps, "serverInfo": info})
	case "ping":
		respond(object{})
	case "tools/list":
		result := object{"tools": tools(a)}
		if modernRequest {
			// Discovery depends on current, revocable consent.
			result["ttlMs"] = 0
			result["cacheScope"] = "private"
		}
		respond(result)
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      json.RawMessage `json:"_meta"`
		}
		if httpapi.DecodeJSON(msg.Params, &params) != nil || params.Name != readTool && params.Name != budgetTool && params.Name != statusTool {
			fail(-32602, "Unknown or unavailable tool")
			return
		}
		if params.Name != readTool && !a.PrepareAllowed {
			challenge := `Bearer error="insufficient_scope", resource_metadata="` + s.Origin + `/.well-known/oauth-protected-resource/mcp", scope="prices.read budget.prepare"`
			result := toolError("Connect again and grant budget preparation in Abastevo.")
			result["_meta"] = object{"mcp/www_authenticate": []string{challenge}}
			respond(result)
			return
		}
		if params.Name == statusTool {
			var arg struct {
				Receipt string `json:"receipt"`
			}
			if httpapi.DecodeJSON(params.Arguments, &arg) != nil || len(arg.Receipt) != 26 {
				fail(-32602, "Invalid arguments")
				return
			}
			status := s.ledger.Status(a, arg.Receipt)
			s.Audit.Info("chat", "event", "budget_status", "allowed", status != "")
			if status == "" {
				respond(toolError("No such receipt for this connection."))
				return
			}
			respond(toolResult(object{"status": status}))
			return
		}
		var args struct {
			domain.Query
			Litres int `json:"litres"`
		}
		preparing := params.Name == budgetTool
		dest := any(&args.Query)
		if preparing {
			dest = &args
		}
		if httpapi.DecodeJSON(params.Arguments, dest) != nil || !args.Valid() || preparing && (args.Litres < 1 || args.Litres > 1000) {
			fail(-32602, "Invalid arguments")
			return
		}
		quote, err := s.Price(r.Context(), args.Query)
		budget, validation := quote.Budget(max(1, args.Litres))
		if err != nil || validation != nil || quote.State != args.State || quote.Fuel != args.Fuel {
			respond(toolError("No verified survey sample available."))
			return
		}
		result := object{"source": "ANP_WEEKLY", "sampled": true, "unit": "L", "quote": quote, "mean_brl_per_litre": quote.DisplayMean()}
		if preparing {
			id := string(msg.ID)
			if msg.ID[0] == '"' {
				var value string
				_ = json.Unmarshal(msg.ID, &value)
				id = "s:" + value
			}
			receipt := s.ledger.Prepare(r.Context(), a, budget, id)
			ok := receipt != ""
			s.Audit.Info("chat", "event", "prepare", "allowed", ok)
			if !ok {
				respond(toolError("Request expired, repeated or already pending."))
				return
			}
			result["status"] = "pending_confirmation"
			result["receipt"] = receipt
			result["monthly_brl_cents"] = budget.Cents
			result["litres"] = budget.Litres
			result["review_url"] = s.Origin + "/conectar/#budgets"
		} else {
			s.Audit.Info("chat", "event", "price")
		}
		respond(toolResult(result))
	default:
		fail(-32601, "Method not found")
	}
}
func toolResult(result object) object {
	text, _ := json.Marshal(result)
	return object{"content": []object{{"type": "text", "text": string(text)}}, "structuredContent": result}
}

func toolError(message string) object {
	return object{"isError": true, "content": []object{{"type": "text", "text": message}}}
}
