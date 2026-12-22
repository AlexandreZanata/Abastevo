package e2e

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	requestTimeout = 30 * time.Second
	maxAnswerBytes = 8 << 20
)

// Body is a JSON request body.
type Body map[string]any

// With returns a copy of the body with more fields.
func (b Body) With(more Body) Body {
	out := make(Body, len(b)+len(more))
	for key, value := range b {
		out[key] = value
	}
	for key, value := range more {
		out[key] = value
	}
	return out
}

// Client is one browser, phone or server that calls the API from one network
// address. The API trusts the runner as its proxy, so the per-address limits
// count every Client apart, as they count people in production.
type Client struct {
	t       T
	target  *Target
	http    *http.Client
	address string
	// Header is sent with every request.
	Header http.Header
}

// NewClient returns a caller with its own address of the benchmark range
// 198.18.0.0/15, which belongs to nobody.
func NewClient(t T, target *Target) *Client {
	t.Helper()
	return &Client{t: t, target: target, http: &http.Client{Timeout: requestTimeout}, address: syntheticAddress(t), Header: http.Header{}}
}

func syntheticAddress(t T) string {
	raw := randomBytes(t, 3)
	return fmt.Sprintf("198.%d.%d.%d", 18+int(raw[0]&1), int(raw[1])%255, 1+int(raw[2])%254)
}

func randomBytes(t T, size int) []byte {
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		t.Fatalf("random source: %v", err)
	}
	return raw
}

// NewID returns a random UUID.
func NewID(t T) string {
	raw := randomBytes(t, 16)
	raw[6], raw[8] = raw[6]&0x0f|0x40, raw[8]&0x3f|0x80
	h := hex.EncodeToString(raw)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// Request builds a request to the canonical host. A nil body sends none.
func (c *Client) Request(method, path string, body any) *http.Request {
	c.t.Helper()
	var raw []byte
	switch value := body.(type) {
	case nil:
	case []byte:
		raw = value
	default:
		var err error
		if raw, err = json.Marshal(value); err != nil {
			c.t.Fatalf("%s %s: encode body: %v", method, path, err)
		}
	}
	request, err := http.NewRequestWithContext(c.t.Context(), method, c.target.API+path, bytes.NewReader(raw))
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	request.Host = c.target.Stack.Host
	for name, values := range c.Header {
		request.Header[name] = append([]string(nil), values...)
	}
	request.Header.Set("X-Forwarded-For", c.address)
	if len(raw) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	return request
}

// Send sends the request and reads the whole answer.
func (c *Client) Send(request *http.Request) Answer {
	c.t.Helper()
	response, err := c.http.Do(request)
	if err != nil {
		c.t.Fatalf("%s %s: %v", request.Method, request.URL.Path, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerBytes))
	if err != nil {
		c.t.Fatalf("%s %s: %v", request.Method, request.URL.Path, err)
	}
	return Answer{t: c.t, name: request.Method + " " + request.URL.RequestURI(), Status: response.StatusCode, Header: response.Header, Raw: raw}
}

// Get reads one path.
func (c *Client) Get(path string) Answer {
	c.t.Helper()
	return c.Send(c.Request(http.MethodGet, path, nil))
}

// Post sends one JSON body.
func (c *Client) Post(path string, body any) Answer {
	c.t.Helper()
	return c.Send(c.Request(http.MethodPost, path, body))
}

// Answer is one response with helpers that check its values.
type Answer struct {
	t      T
	name   string
	Status int
	Header http.Header
	Raw    []byte
}

// Want fails the journey unless the answer has this status.
func (a Answer) Want(status int) Answer {
	a.t.Helper()
	if a.Status != status {
		a.t.Fatalf("%s: got %d, want %d: %.600s", a.name, a.Status, status, a.Raw)
	}
	return a
}

// Refused checks a refusal: its status, its stable error code when one is
// given, and that no cache may keep it.
func (a Answer) Refused(status int, code string) Answer {
	a.t.Helper()
	a.Want(status)
	if code != "" {
		a.Is("error.code", code)
	}
	if cache := a.Header.Get("Cache-Control"); cache != "no-store" {
		a.t.Errorf("%s: a refusal with Cache-Control %q", a.name, cache)
	}
	return a
}

// find walks a dotted path; a number selects an item of a list.
func (a Answer) find(path string) (any, bool) {
	decoder := json.NewDecoder(bytes.NewReader(a.Raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, false
	}
	if path == "" {
		return value, true
	}
	for step := range strings.SplitSeq(path, ".") {
		switch node := value.(type) {
		case map[string]any:
			next, ok := node[step]
			if !ok {
				return nil, false
			}
			value = next
		case []any:
			index, err := strconv.Atoi(step)
			if err != nil || index < 0 || index >= len(node) {
				return nil, false
			}
			value = node[index]
		default:
			return nil, false
		}
	}
	return value, true
}

// Value returns the value at the path, which must exist.
func (a Answer) Value(path string) any {
	a.t.Helper()
	value, ok := a.find(path)
	if !ok {
		a.t.Fatalf("%s: no %q in %.600s", a.name, path, a.Raw)
	}
	return value
}

// Has reports whether the path exists.
func (a Answer) Has(path string) bool {
	_, ok := a.find(path)
	return ok
}

// Text returns a non-empty string.
func (a Answer) Text(path string) string {
	a.t.Helper()
	text, ok := a.Value(path).(string)
	if !ok || text == "" {
		a.t.Fatalf("%s: %q is not a text in %.600s", a.name, path, a.Raw)
	}
	return text
}

// Number returns an exact integer.
func (a Answer) Number(path string) int64 {
	a.t.Helper()
	number, ok := a.Value(path).(json.Number)
	if ok {
		if value, err := number.Int64(); err == nil {
			return value
		}
	}
	a.t.Fatalf("%s: %q is not an integer in %.600s", a.name, path, a.Raw)
	return 0
}

// Size returns the length of a list.
func (a Answer) Size(path string) int {
	a.t.Helper()
	list, ok := a.Value(path).([]any)
	if !ok {
		a.t.Fatalf("%s: %q is not a list in %.600s", a.name, path, a.Raw)
	}
	return len(list)
}

// Is checks values by path: Is("plan", "business", "items.0.amount", 5900).
// nil stands for JSON null.
func (a Answer) Is(pairs ...any) Answer {
	a.t.Helper()
	for i := 0; i+1 < len(pairs); i += 2 {
		path := pairs[i].(string)
		if got, want := fmt.Sprint(a.Value(path)), fmt.Sprint(pairs[i+1]); got != want {
			a.t.Errorf("%s: %s is %s, want %s: %.600s", a.name, path, got, want, a.Raw)
		}
	}
	return a
}

// Device is a phone with its own P-256 key, enrolled as a contributor. It
// builds every proof from its own copy of the published rule and never from
// server code: installed apps keep that copy, so a server that changes the rule
// must fail here.
type Device struct {
	*Client
	private     *ecdsa.PrivateKey
	x, y        string
	Fingerprint string
	Contributor string
}

// NewDevice enrolls a new key with the real registration ceremony.
func NewDevice(t T, target *Target) *Device {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("device key: %v", err)
	}
	point, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatalf("device key: %v", err)
	}
	d := &Device{Client: NewClient(t, target), private: key,
		x: base64.RawURLEncoding.EncodeToString(point[1:33]), y: base64.RawURLEncoding.EncodeToString(point[33:])}
	d.Fingerprint = fmt.Sprintf("fp:%x", sha256.Sum256([]byte(`{"crv":"P-256","kty":"EC","x":"`+d.x+`","y":"`+d.y+`"}`)))
	id, nonce := d.challenge("REGISTER")
	proof := d.prove(d.Request(http.MethodPost, "/v1/contributors", nil), nonce, nil)
	d.Contributor = d.Post("/v1/contributors", Body{
		"public_jwk":   Body{"kty": "EC", "crv": "P-256", "x": d.x, "y": d.y},
		"challenge_id": id, "proof": Body{"lines": proof.lines, "signature": proof.signature},
	}).Want(http.StatusCreated).Text("contributor_id")
	return d
}

func (d *Device) challenge(purpose string) (id, nonce string) {
	d.t.Helper()
	answer := d.Post("/v1/identity/challenges", Body{"fingerprint": d.Fingerprint, "purpose": purpose}).Want(http.StatusCreated)
	return answer.Text("challenge_id"), answer.Text("nonce")
}

type requestProof struct {
	lines                       []string
	signature, created, expires string
}

// prove signs the request lines of the contract, one per line, with SHA-512.
func (d *Device) prove(request *http.Request, nonce string, body []byte) requestProof {
	d.t.Helper()
	now := time.Now().Unix()
	p := requestProof{created: strconv.FormatInt(now-1, 10), expires: strconv.FormatInt(now+240, 10)}
	p.lines = []string{
		`"@method": ` + request.Method,
		`"@authority": ` + d.target.Stack.Host,
		`"@path": ` + request.URL.EscapedPath(),
		`"@query": ` + request.URL.RawQuery,
	}
	if len(body) > 0 {
		sum := sha512.Sum512(body)
		p.lines = append(p.lines, `"content-type": application/json`,
			`"content-digest": "sha-512=:`+base64.StdEncoding.EncodeToString(sum[:])+`:"`)
	}
	p.lines = append(p.lines, `"created": `+p.created, `"expires": `+p.expires,
		`"keyid": "`+d.Fingerprint+`"`, `"nonce": "`+nonce+`"`)
	sum := sha512.Sum512([]byte(strings.Join(p.lines, "\n")))
	p.signature = d.signature(sum[:])
	return p
}

func (d *Device) signature(digest []byte) string {
	d.t.Helper()
	r, s, err := ecdsa.Sign(rand.Reader, d.private, digest)
	if err != nil {
		d.t.Fatalf("sign: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...))
}

// Signed builds a request with this device's proof and a fresh nonce.
func (d *Device) Signed(method, path string, body any) *http.Request {
	d.t.Helper()
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			d.t.Fatalf("%s %s: encode body: %v", method, path, err)
		}
	}
	_, nonce := d.challenge("SIGN")
	request := d.Request(method, path, raw)
	proof := d.prove(request, nonce, raw)
	for name, value := range map[string]string{
		"Signature": proof.signature, "Signature-Created": proof.created, "Signature-Expires": proof.expires,
		"Signature-Keyid": d.Fingerprint, "Signature-Nonce": nonce,
	} {
		request.Header.Set(name, value)
	}
	return request
}

// SignedPost sends a signed JSON body.
func (d *Device) SignedPost(path string, body any) Answer {
	d.t.Helper()
	return d.Send(d.Signed(http.MethodPost, path, body))
}

// Account is a signed-in person.
type Account struct {
	*Client
	ID      string
	Key     string
	Family  string
	Access  string
	Refresh string
}

// NewAccount creates a key account and signs in, optionally for one purpose
// (company_web is the session of the web panels).
func NewAccount(t T, target *Target, purpose string) *Account {
	t.Helper()
	a := &Account{Client: NewClient(t, target)}
	name := "e2e" + hex.EncodeToString(randomBytes(t, 8))
	a.Key = a.Post("/v1/accounts/keys", Body{"username": name}).Want(http.StatusCreated).Text("account_key")
	a.SignIn(purpose)
	return a
}

// SignIn opens a new session with the account key.
func (a *Account) SignIn(purpose string) {
	a.t.Helper()
	body := Body{"account_key": a.Key}
	if purpose != "" {
		body["purpose"] = purpose
	}
	answer := a.Post("/v1/accounts/keys/login", body).Want(http.StatusOK)
	a.adopt(answer)
}

func (a *Account) adopt(answer Answer) {
	a.t.Helper()
	a.ID = answer.Text("account.account_id")
	a.Family, a.Access = answer.Text("session.family_id"), answer.Text("session.access_token")
	if answer.Has("session.refresh_token") {
		a.Refresh = answer.Text("session.refresh_token")
	}
}

// Session is the session proof that private routes read from the body.
func (a *Account) Session() Body {
	return Body{"family_id": a.Family, "access_token": a.Access}
}

// BindProof is what the device signs to join one account.
func (d *Device) BindProof(account string, expiry int64) string {
	d.t.Helper()
	until := strconv.FormatInt(expiry, 10)
	sum := sha256.Sum256([]byte("anpfuel-bind.v1\n" + account + "\n" + d.Contributor + "\n" + until))
	return d.Fingerprint + "." + until + "." + d.signature(sum[:])
}

// Bind joins the device to the account with the real ceremony.
func (a *Account) Bind(d *Device) Answer {
	a.t.Helper()
	return a.Post("/v1/accounts/bindings/bind", a.Session().With(Body{
		"contributor_id": d.Contributor, "proof": d.BindProof(a.ID, time.Now().Unix()+240),
	}))
}

// Member is an account with one bound device: what a signed write needs.
type Member struct {
	*Account
	Device *Device
}

// NewMember creates an account, a device and their binding.
func NewMember(t T, target *Target) *Member {
	t.Helper()
	m := &Member{Account: NewAccount(t, target, ""), Device: NewDevice(t, target)}
	m.Bind(m.Device).Want(http.StatusOK)
	return m
}

// Signed sends a signed body with the member's session in it.
func (m *Member) Signed(path string, body Body) Answer {
	m.t.Helper()
	return m.Device.SignedPost(path, m.Session().With(body))
}

// Eventually repeats a check until it holds or the time is over.
func Eventually(t T, limit time.Duration, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("after %s: %s", limit, what)
		}
		select {
		case <-t.Context().Done():
			t.Fatalf("stopped while waiting: %s", what)
		case <-time.After(100 * time.Millisecond):
		}
	}
}
