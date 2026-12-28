// Package application owns a bounded, single-instance authorization ledger.
// The only persisted session is the normal Abastevo web login.
package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"sync"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
)

type Proof struct {
	Owner, Family, Verifier string
	Expires                 int64
}
type browser struct {
	proof   Proof
	request domain.Request
	preview string
}
type Pending struct {
	ID string `json:"id"`
	domain.Budget
}
type Connection struct {
	ID      string   `json:"id"`
	Client  string   `json:"client"`
	Scope   string   `json:"scope"`
	Expires int64    `json:"expires"`
	Pending *Pending `json:"pending,omitempty"`
}
type grant struct {
	Connection
	proof          Proof
	client         domain.Client
	challenge      string
	redeemBy       int64
	token          string
	calls          int
	requests       map[string]bool
	budgets        map[domain.Budget]bool
	receipts       map[string]string
	pendingReceipt string
}

type Service struct {
	mu       sync.Mutex
	now      func() time.Time
	live     func(context.Context, Proof) bool
	browsers map[string]browser
	grants   map[string]*grant // indexed by code digest, even after redemption
	tokens   map[string]string // access digest to code digest
}

func New(now func() time.Time, live func(context.Context, Proof) bool) *Service {
	return &Service{now: now, live: live, browsers: map[string]browser{}, grants: map[string]*grant{}, tokens: map[string]string{}}
}

func digest(s string) string {
	hash := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

func (s *Service) drop(key string) {
	if g := s.grants[key]; g != nil {
		delete(s.tokens, g.token)
		delete(s.grants, key)
	}
}
func (s *Service) sweep() {
	now := s.now().Unix()
	for k, b := range s.browsers {
		if b.proof.Expires <= now {
			delete(s.browsers, k)
		}
	}
	for k, g := range s.grants {
		if g.Expires <= now || (g.token == "" && g.redeemBy <= now) {
			s.drop(k)
		}
	}
}

func (s *Service) Open(fp string, p Proof) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	if p.Owner == "" || p.Expires <= s.now().Unix() || s.browsers[fp].proof.Owner != "" || len(s.browsers) >= 512 {
		return false
	}
	s.browsers[fp] = browser{proof: p}
	return true
}
func (s *Service) Browser(ctx context.Context, fp string) (Proof, bool) {
	s.mu.Lock()
	s.sweep()
	b, ok := s.browsers[fp]
	s.mu.Unlock()
	return b.proof, ok && s.live(ctx, b.proof)
}
func (s *Service) Close(fp string, p Proof) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b, ok := s.browsers[fp]; ok && b.proof == p {
		delete(s.browsers, fp)
		for k, g := range s.grants {
			if g.proof == p {
				s.drop(k)
			}
		}
	}
}
func (s *Service) Preview(fp string, p Proof, req domain.Request) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	b, ok := s.browsers[fp]
	if !ok || b.proof != p {
		return ""
	}
	b.preview = rand.Text()
	b.request = req
	s.browsers[fp] = b
	return b.preview
}
func (s *Service) Decide(fp string, p Proof, id string, allow, prepare bool) (domain.Request, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	b, ok := s.browsers[fp]
	if !ok || b.proof != p || id == "" || b.preview != id {
		return domain.Request{}, "", false
	}
	s.browsers[fp] = browser{proof: p}
	req := b.request
	if !allow {
		return req, "", true
	}
	count := 0
	for _, existing := range s.grants {
		if existing.proof.Owner == p.Owner {
			count++
		}
	}
	if count >= 6 || len(s.grants) >= 512 || prepare && req.Scope == domain.Read {
		return req, "", false
	}
	if !prepare {
		req.Scope = domain.Read
	}
	code := rand.Text() + rand.Text()
	s.grants[digest(code)] = &grant{Connection: Connection{ID: rand.Text(), Client: req.Client.Name, Scope: req.Scope, Expires: p.Expires},
		proof: p, client: req.Client, challenge: req.Challenge, redeemBy: s.now().Unix() + 60, requests: map[string]bool{}, budgets: map[domain.Budget]bool{}, receipts: map[string]string{}}
	return req, code, true
}

type Token struct {
	Token string `json:"access_token"`
	Type  string `json:"token_type"`
	TTL   int64  `json:"expires_in"`
	Scope string `json:"scope"`
}

// Never hold the process lock across account or ranking I/O. Recheck the
// same grant under lock before every state transition.
func (s *Service) Exchange(ctx context.Context, code, client, redirect, verifier string) (Token, bool) {
	key := digest(code)
	s.mu.Lock()
	s.sweep()
	g := s.grants[key]
	s.mu.Unlock()
	if g == nil || g.client.ID != client || g.client.Redirect != redirect || !domain.Verifier.MatchString(verifier) || digest(verifier) != g.challenge || !s.live(ctx, g.proof) {
		return Token{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	if s.grants[key] != g {
		return Token{}, false
	}
	if g.token != "" {
		s.drop(key)
		return Token{}, false
	}
	token := rand.Text() + rand.Text()
	g.token = digest(token)
	s.tokens[g.token] = key
	return Token{token, "Bearer", g.Expires - s.now().Unix(), g.Scope}, true
}

type Access struct {
	key            string
	PrepareAllowed bool
}

func (s *Service) Access(ctx context.Context, token string) (Access, bool) {
	s.mu.Lock()
	s.sweep()
	key := s.tokens[digest(token)]
	g := s.grants[key]
	s.mu.Unlock()
	if g == nil || !s.live(ctx, g.proof) {
		return Access{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	if s.grants[key] != g || g.calls >= 120 {
		return Access{}, false
	}
	g.calls++
	return Access{key, strings.Contains(g.Scope, domain.Prepare)}, true
}
func (s *Service) RevokeToken(client, token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.tokens[digest(token)]
	if g := s.grants[key]; g != nil && g.client.ID == client {
		s.drop(key)
	}
}

func (s *Service) List(ctx context.Context, p Proof) []Connection {
	type item struct {
		view   Connection
		source Proof
	}
	var snapshot []item
	s.mu.Lock()
	s.sweep()
	for _, g := range s.grants {
		if g.proof.Owner == p.Owner && g.token != "" {
			snapshot = append(snapshot, item{g.Connection, g.proof})
		}
	}
	s.mu.Unlock()
	result := []Connection{}
	for _, entry := range snapshot {
		if s.live(ctx, entry.source) {
			result = append(result, entry.view)
		}
	}
	return result
}
func (s *Service) Revoke(p Proof, id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, g := range s.grants {
		if g.ID == id && g.proof.Owner == p.Owner {
			s.drop(k)
			return true
		}
	}
	return false
}
func (s *Service) Prepare(ctx context.Context, a Access, b domain.Budget, request string) string {
	s.mu.Lock()
	source := s.grants[a.key]
	s.mu.Unlock()
	if source == nil || !s.live(ctx, source.proof) {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	g := s.grants[a.key]
	if g != source || !a.PrepareAllowed || g.Pending != nil || g.requests[digest(request)] || g.budgets[b] || len(g.budgets) >= 10 {
		return ""
	}
	g.requests[digest(request)] = true
	g.budgets[b] = true
	g.Pending = &Pending{rand.Text(), b}
	// A caller can follow progress but must never receive the approval ID.
	receipt := rand.Text()
	g.pendingReceipt = digest(receipt)
	g.receipts[g.pendingReceipt] = "pending_confirmation"
	return receipt
}

func (s *Service) Status(a Access, receipt string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	if g := s.grants[a.key]; g != nil && a.PrepareAllowed {
		return g.receipts[digest(receipt)]
	}
	return ""
}
func (s *Service) Resolve(ctx context.Context, p Proof, id string, confirm bool) (domain.Budget, bool) {
	s.mu.Lock()
	var key string
	var source Proof
	for k, g := range s.grants {
		if g.proof.Owner == p.Owner && g.Pending != nil && g.Pending.ID == id {
			key = k
			source = g.proof
			break
		}
	}
	s.mu.Unlock()
	if key == "" || !s.live(ctx, source) {
		return domain.Budget{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	g := s.grants[key]
	if g == nil || g.Pending == nil || g.Pending.ID != id || p.Expires <= s.now().Unix() {
		return domain.Budget{}, false
	}
	b := g.Pending.Budget
	g.Pending = nil
	decision := "confirmed"
	if !confirm {
		decision = "rejected"
	}
	g.receipts[g.pendingReceipt] = decision
	g.pendingReceipt = ""
	if !confirm {
		return domain.Budget{}, true
	}
	return b, true
}
