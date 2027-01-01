package adapters

import (
	"encoding/csv"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters/auth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/profile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

type publicKey struct {
	X string `json:"x"`
	Y string `json:"y"`
}
type command struct {
	publicKey
	Action  string `json:"action"`
	Key     string `json:"account_key,omitempty"`
	Request string `json:"request,omitempty"`
	ID      string `json:"id,omitempty"`
	Prepare bool   `json:"prepare,omitempty"`
}

func (s *server) verified(r *http.Request, raw []byte, k publicKey, fp string) bool {
	nonce := single(r, auth.HeaderNonce)
	id, tail, ok := strings.Cut(nonce, ".")
	if !ok || len(tail) != 36 || single(r, auth.HeaderKeyID) != fp {
		return false
	}
	lines := auth.BaseLines(r, strings.TrimPrefix(s.Origin, "https://"), single(r, auth.HeaderCreated), single(r, auth.HeaderExpires), fp, nonce, raw, true)
	return profile.Verify(k.X, k.Y, lines, single(r, auth.HeaderSignature), time.Now()) == nil && s.spend(fp, id)
}

func (s *server) manage(w http.ResponseWriter, r *http.Request) {
	raw, err := body(r, "application/json")
	if err != nil {
		w.WriteHeader(400)
		return
	}
	if r.URL.Path == "/challenge" {
		var k publicKey
		if httpapi.DecodeJSON(raw, &k) != nil {
			w.WriteHeader(400)
			return
		}
		fp, err := profile.Thumbprint(k.X, k.Y)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		id := s.issue(fp)
		if id == "" {
			w.WriteHeader(429)
			return
		}
		write(w, 200, object{"challenge": id, "keyid": fp, "created": time.Now().Unix()})
		return
	}
	var c command
	if httpapi.DecodeJSON(raw, &c) != nil {
		w.WriteHeader(400)
		return
	}
	fp, err := profile.Thumbprint(c.X, c.Y)
	if err != nil || !s.verified(r, raw, c.publicKey, fp) {
		s.Audit.Info("chat", "event", "proof_refused")
		w.WriteHeader(401)
		return
	}
	ctx := r.Context()
	if c.Action == "login" {
		if !s.admit(true) {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(429)
			return
		}
		p, err := s.Accounts.Login(ctx, c.Key)
		ok := err == nil && s.ledger.Open(fp, p)
		s.Audit.Info("chat", "event", "login", "allowed", ok)
		if !ok {
			if err == nil {
				_ = s.Accounts.Logout(ctx, p)
			}
			w.WriteHeader(401)
			return
		}
		write(w, 200, object{"expires": p.Expires})
		return
	}
	p, ok := s.ledger.Browser(ctx, fp)
	if !ok {
		w.WriteHeader(401)
		return
	}
	switch c.Action {
	case "preview":
		req, err := domain.ParseRequest(c.Request, s.Clients, s.Origin+"/mcp")
		if err != nil {
			w.WriteHeader(400)
			return
		}
		id := s.ledger.Preview(fp, p, req)
		if id == "" {
			w.WriteHeader(409)
			return
		}
		write(w, 200, object{"client": req.Client, "scope": req.Scope, "id": id})
	case "allow", "deny":
		req, code, ok := s.ledger.Decide(fp, p, c.ID, c.Action == "allow", c.Prepare)
		s.Audit.Info("chat", "event", "consent", "allowed", ok && code != "")
		if !ok {
			w.WriteHeader(409)
			return
		}
		params := url.Values{"state": {req.State}, "iss": {s.Origin}}
		if code == "" {
			params.Set("error", "access_denied")
		} else {
			params.Set("code", code)
		}
		write(w, 200, object{"redirect": req.Client.Redirect + "?" + params.Encode()})
	case "list":
		write(w, 200, object{"connections": s.ledger.List(ctx, p), "clients": s.listed})
	case "revoke":
		ok := s.ledger.Revoke(p, c.ID)
		s.Audit.Info("chat", "event", "disconnect", "allowed", ok)
		if !ok {
			w.WriteHeader(409)
			return
		}
		write(w, 200, object{})
	case "confirm", "reject":
		budget, ok := s.ledger.Resolve(ctx, p, c.ID, c.Action == "confirm")
		s.Audit.Info("chat", "event", c.Action, "allowed", ok)
		if !ok {
			w.WriteHeader(409)
			return
		}
		if c.Action == "reject" {
			write(w, 200, object{})
			return
		}
		write(w, 200, object{"csv": report(budget)})
	case "logout":
		s.ledger.Close(fp, p)
		if s.Accounts.Logout(ctx, p) != nil {
			w.WriteHeader(503)
			return
		}
		write(w, 200, object{})
	default:
		w.WriteHeader(400)
	}
}

// Only typed, checked values from the frozen snapshot reach the file.
func report(b domain.Budget) string {
	var out strings.Builder
	w := csv.NewWriter(&out)
	w.Comma = ';'
	dec := func(n int64) string { return strconv.FormatInt(n, 10) }
	header := []string{"source", "start", "end", "state", "fuel", "observations", "mean_milli_brl_numerator", "mean_milli_brl_denominator", "monthly_litres", "monthly_brl_cents"}
	litres := strconv.Itoa(b.Litres)
	if b.Fleet.MonthlyKM > 0 {
		// A Portuguese spreadsheet reads a dot as a thousands separator, and an
		// English one reads a comma so. A whole volume uses neither.
		litres = strings.Replace(strings.TrimSuffix(b.Fleet.MonthlyLitres, ".000"), ".", ",", 1)
	}
	data := []string{"ANP_WEEKLY", b.Start, b.End, b.State, b.Fuel, dec(b.Count), dec(b.Numerator), dec(b.Denominator), litres, dec(b.Cents)}
	if f := b.Fleet; f.MonthlyKM > 0 {
		header = append(header, "trip_km", "trips_per_month", "km_per_litre_tenths", "monthly_km", "litres_numerator", "litres_denominator")
		data = append(data, dec(f.TripKM), dec(f.TripsPerMonth), dec(f.KMPerLitreTenths), dec(f.MonthlyKM), dec(f.LitresNumerator), dec(f.LitresDenominator))
	}
	_ = w.Write(header)
	_ = w.Write(data)
	w.Flush()
	return out.String()
}
