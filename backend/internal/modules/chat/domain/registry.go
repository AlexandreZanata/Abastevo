package domain

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

const (
	Public      = "none"
	SecretBasic = "client_secret_basic"
	SecretPost  = "client_secret_post"
)

// ClientDigest is supplied only through private operator configuration.
// Keep this type separate from the clients displayed for owner consent.
type ClientDigest struct {
	ID     string `json:"client_id"`
	SHA256 string `json:"sha256"`
}

type credential struct {
	method string
	sum    [sha256.Size]byte
}

type Registry struct {
	credentials map[string]credential
}

func NewRegistry(origin string, clients []Client, secrets []ClientDigest) (Registry, bool) {
	if !ValidClients(origin, clients) || len(secrets) > len(clients) {
		return Registry{}, false
	}
	digests := make(map[string][sha256.Size]byte)
	used := make(map[string]bool)
	for _, d := range secrets {
		var sum [sha256.Size]byte
		if len(d.SHA256) != hex.EncodedLen(len(sum)) || used[d.SHA256] || d.SHA256 != strings.ToLower(d.SHA256) {
			return Registry{}, false
		}
		if _, err := hex.Decode(sum[:], []byte(d.SHA256)); err != nil {
			return Registry{}, false
		}
		if _, exists := digests[d.ID]; exists {
			return Registry{}, false
		}
		digests[d.ID] = sum
		used[d.SHA256] = true
	}
	registry := Registry{credentials: make(map[string]credential)}
	for _, client := range clients {
		method := client.Method
		if method == "" {
			method = Public
		}
		sum, found := digests[client.ID]
		if found != (method != Public) {
			return Registry{}, false
		}
		delete(digests, client.ID)
		registry.credentials[client.ID] = credential{method, sum}
	}
	if len(digests) != 0 {
		return Registry{}, false
	}
	return registry, true
}

func (r Registry) Methods() []string {
	var methods []string
	for _, method := range []string{Public, SecretBasic, SecretPost} {
		for _, c := range r.credentials {
			if c.method == method {
				methods = append(methods, method)
				break
			}
		}
	}
	return methods
}

func (r Registry) Authenticate(id, method, secret string) bool {
	c, ok := r.credentials[id]
	if !ok || method != c.method {
		return false
	}
	if method == Public {
		return secret == ""
	}
	if !Verifier.MatchString(secret) {
		return false
	}
	sum := sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(c.sum[:], sum[:]) == 1
}
