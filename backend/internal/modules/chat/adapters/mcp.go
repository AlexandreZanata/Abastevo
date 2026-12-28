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

const protocol = "2025-11-25"
const readTool = "anp_weekly_price"
const budgetTool = "prepare_fuel_budget"

func tool(name, description string, prepare bool) object {
	props := object{
		"state": object{"type": "string", "enum": strings.Fields(domain.States)},
		"fuel":  object{"type": "string", "enum": strings.Fields(domain.Fuels)},
	}
	required := []string{"state", "fuel"}
	scopes := []string{domain.Read}
	if prepare {
		props["litres"] = object{"type": "integer", "minimum": 1, "maximum": 1000}
		required = append(required, "litres")
		scopes = append(scopes, domain.Prepare)
	}
	return object{"name": name, "description": description,
		"inputSchema":     object{"type": "object", "properties": props, "required": required, "additionalProperties": false},
		"annotations":     object{"readOnlyHint": !prepare, "destructiveHint": false, "openWorldHint": false, "idempotentHint": !prepare},
		"securitySchemes": []object{{"type": "oauth2", "scopes": scopes}}}
}
func tools(a app.Access) []object {
	list := []object{tool(readTool, "Latest published ANP weekly sample mean per litre in one Brazilian state. Divide numerator by denominator and 1000 for BRL. Not a live price.", false)}
	if a.PrepareAllowed {
		list = append(list, tool(budgetTool, "Queue a monthly fuel budget for the signed-in user to review and download in Abastevo. No automatic approval, payment or publication.", true))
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
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+s.Origin+`/.well-known/oauth-protected-resource/mcp", scope="prices.read"`)
		w.WriteHeader(401)
		return
	}
	if versions := r.Header.Values("MCP-Protocol-Version"); len(versions) > 1 || len(versions) == 1 && versions[0] != protocol {
		w.WriteHeader(400)
		return
	}
	raw, err := body(r, "application/json")
	var msg rpc
	if err != nil || httpapi.DecodeJSON(raw, &msg) != nil || msg.Version != "2.0" || msg.Method == "" {
		w.WriteHeader(400)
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
	respond := func(result any) { write(w, 200, object{"jsonrpc": "2.0", "id": msg.ID, "result": result}) }
	fail := func(code int, text string) {
		write(w, 200, object{"jsonrpc": "2.0", "id": msg.ID, "error": object{"code": code, "message": text}})
	}
	switch msg.Method {
	case "initialize":
		respond(object{"protocolVersion": protocol, "capabilities": object{"tools": object{}}, "serverInfo": object{"name": "abastevo", "version": "1.0.0"}})
	case "ping":
		respond(object{})
	case "tools/list":
		respond(object{"tools": tools(a)})
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      json.RawMessage `json:"_meta"`
		}
		if httpapi.DecodeJSON(msg.Params, &params) != nil || params.Name != readTool && (params.Name != budgetTool || !a.PrepareAllowed) {
			fail(-32602, "Unknown or unavailable tool")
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
		result := object{"source": "ANP_WEEKLY", "sampled": true, "unit": "L", "quote": quote}
		if preparing {
			id := string(msg.ID)
			if msg.ID[0] == '"' {
				var value string
				_ = json.Unmarshal(msg.ID, &value)
				id = "s:" + value
			}
			ok := s.ledger.Prepare(r.Context(), a, budget, id)
			s.Audit.Info("chat", "event", "prepare", "allowed", ok)
			if !ok {
				respond(toolError("Request expired, repeated or already pending."))
				return
			}
			result["status"] = "pending_confirmation"
			result["monthly_brl_cents"] = budget.Cents
			result["litres"] = budget.Litres
			result["review_url"] = s.Origin + "/#budgets"
		} else {
			s.Audit.Info("chat", "event", "price")
		}
		text, _ := json.Marshal(result)
		respond(object{"content": []object{{"type": "text", "text": string(text)}}, "structuredContent": result})
	default:
		fail(-32601, "Method not found")
	}
}
func toolError(message string) object {
	return object{"isError": true, "content": []object{{"type": "text", "text": message}}}
}
