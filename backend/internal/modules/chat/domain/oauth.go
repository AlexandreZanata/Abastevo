package domain

import (
	"encoding/base64"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

const Read = "prices.read"
const Prepare = "budget.prepare"

type Client struct {
	ID       string `json:"client_id"`
	Name     string `json:"name"`
	Redirect string `json:"redirect_uri"`
	Method   string `json:"token_endpoint_auth_method,omitempty"`
	Unlisted bool   `json:"unlisted,omitempty"`
}
type Request struct {
	Client                  Client
	Scope, State, Challenge string
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9._~-]{1,100}$`)
var label = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9 ._-]{0,59}$`)
var localeTag = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)
var state = regexp.MustCompile(`^[!-~]{1,512}$`)
var Verifier = regexp.MustCompile(`^[a-zA-Z0-9._~-]{43,128}$`)

var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func canonicalHost(u *url.URL) bool {
	if len(u.Hostname()) > 253 || strings.HasSuffix(u.Host, ":") {
		return false
	}
	for _, part := range strings.Split(u.Hostname(), ".") {
		if !hostLabel.MatchString(part) {
			return false
		}
	}
	if port := u.Port(); port != "" {
		p, err := strconv.ParseUint(port, 10, 16)
		return err == nil && p != 0 && strconv.FormatUint(p, 10) == port
	}
	return true
}

func validCallback(raw string, issuer *url.URL) bool {
	u, err := url.Parse(raw)
	if err != nil || !canonicalHost(u) || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		strings.ContainsAny(raw, "*%#\\") || u.Path == "" || u.String() != raw {
		return false
	}
	if strings.Contains(u.Path, "//") || (u.Path != "/" && path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/")) {
		return false
	}
	if u.Scheme == "https" {
		return strings.TrimSuffix(u.Host, ":443") != strings.TrimSuffix(issuer.Host, ":443")
	}
	return u.Scheme == "http" && u.Port() != "" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")
}

func ValidClients(origin string, clients []Client) bool {
	issuer, err := url.Parse(origin)
	if err != nil || issuer.Scheme != "https" || !canonicalHost(issuer) || origin != "https://"+issuer.Host || len(clients) == 0 || len(clients) > 32 {
		return false
	}
	ids := map[string]bool{}
	names := map[string]bool{}
	callbacks := map[string]bool{}
	for _, c := range clients {
		// The review screen identifies the client by its display name.
		name := strings.ToLower(strings.Join(strings.Fields(c.Name), " "))
		switch c.Method {
		case "", Public:
			if c.Unlisted {
				return false
			}
		case SecretBasic, SecretPost:
		default:
			return false
		}
		if !validCallback(c.Redirect, issuer) || !identifier.MatchString(c.ID) || !label.MatchString(c.Name) || ids[c.ID] || names[name] || callbacks[c.Redirect] {
			return false
		}
		ids[c.ID] = true
		names[name] = true
		callbacks[c.Redirect] = true
	}
	return true
}

// ListedClients excludes personal registrations from the shared setup directory.
// Authorization and consent use the full registry, including the exact callback.
func ListedClients(clients []Client) []Client {
	listed := make([]Client, 0, len(clients))
	for _, client := range clients {
		if !client.Unlisted {
			listed = append(listed, client)
		}
	}
	return listed
}

func ParseRequest(raw string, clients []Client, resource string) (Request, error) {
	v, err := url.ParseQuery(raw)
	if err != nil {
		return Request{}, ErrInvalid
	}
	// Hosted clients may send a display preference. Keep it out of the grant.
	if hints, ok := v["ui_locales"]; ok {
		if len(hints) != 1 || len(hints[0]) > 256 {
			return Request{}, ErrInvalid
		}
		for _, tag := range strings.Split(hints[0], " ") {
			if !localeTag.MatchString(tag) {
				return Request{}, ErrInvalid
			}
		}
		delete(v, "ui_locales")
	}
	if len(v) != 8 || v.Get("resource") != resource || v.Get("response_type") != "code" ||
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
