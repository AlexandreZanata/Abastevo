package domain

import (
	"encoding/base64"
	"net/url"
	"regexp"
	"strings"
)

const Read = "prices.read"
const Prepare = "budget.prepare"

type Client struct {
	ID       string `json:"client_id"`
	Name     string `json:"name"`
	Redirect string `json:"redirect_uri"`
}
type Request struct {
	Client                  Client
	Scope, State, Challenge string
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9._~-]{1,100}$`)
var label = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9 ._-]{0,59}$`)
var state = regexp.MustCompile(`^[!-~]{1,512}$`)
var Verifier = regexp.MustCompile(`^[a-zA-Z0-9._~-]{43,128}$`)

func ValidClients(origin string, clients []Client) bool {
	issuer, err := url.Parse(origin)
	if err != nil || issuer.Scheme != "https" || issuer.Hostname() == "" || origin != "https://"+issuer.Host || len(clients) == 0 || len(clients) > 32 {
		return false
	}
	ids := map[string]bool{}
	names := map[string]bool{}
	callbacks := map[string]bool{}
	for _, c := range clients {
		// The review screen identifies the client by its display name.
		name := strings.ToLower(strings.Join(strings.Fields(c.Name), " "))
		u, err := url.Parse(c.Redirect)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(c.Redirect, "#\\") || u.Path == "" || u.String() != c.Redirect ||
			(u.Scheme != "https" && !(u.Scheme == "http" && u.Port() != "" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"))) ||
			!identifier.MatchString(c.ID) || !label.MatchString(c.Name) || ids[c.ID] || names[name] || callbacks[c.Redirect] {
			return false
		}
		ids[c.ID] = true
		names[name] = true
		callbacks[c.Redirect] = true
	}
	return true
}

func ParseRequest(raw string, clients []Client, resource string) (Request, error) {
	v, err := url.ParseQuery(raw)
	if err != nil || len(v) != 8 || v.Get("resource") != resource || v.Get("response_type") != "code" ||
		v.Get("code_challenge_method") != "S256" || !state.MatchString(v.Get("state")) {
		return Request{}, ErrInvalid
	}
	for _, values := range v {
		if len(values) != 1 {
			return Request{}, ErrInvalid
		}
	}
	challenge := v.Get("code_challenge")
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(challenge)
	if err != nil || len(decoded) != 32 || len(challenge) != 43 {
		return Request{}, ErrInvalid
	}
	scope := v.Get("scope")
	if scope == Prepare+" "+Read {
		scope = Read + " " + Prepare
	}
	if scope != Read && scope != Read+" "+Prepare {
		return Request{}, ErrInvalid
	}
	for _, c := range clients {
		if c.ID == v.Get("client_id") && c.Redirect == v.Get("redirect_uri") {
			return Request{c, scope, v.Get("state"), challenge}, nil
		}
	}
	return Request{}, ErrInvalid
}
