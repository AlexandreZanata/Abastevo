package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestQuotaPolicyLookup(t *testing.T) {
	p := DefaultQuotaPolicy()
	if p.Version != 1 {
		t.Errorf("version = %d", p.Version)
	}
	for _, op := range []string{OperationRegister, OperationWrite, OperationChallenge} {
		q, err := p.Lookup(op)
		if err != nil || q.Limit <= 0 || q.Window <= 0 {
			t.Errorf("%s = %+v, %v", op, q, err)
		}
	}
	if _, err := p.Lookup("nope"); err == nil {
		t.Error("unknown operation accepted")
	}
	empty := QuotaPolicy{Version: 2, Ops: map[string]OperationQuota{}}
	if _, err := empty.Lookup(OperationWrite); err == nil {
		t.Error("empty policy accepted")
	}
}

func TestHashIPSubject(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	a, err := HashIPSubject("k1", key, "192.0.2.10")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !strings.HasPrefix(a, "ip:k1:") {
		t.Errorf("subject = %q", a)
	}
	b, err := HashIPSubject("k1", key, "192.0.2.10")
	if err != nil || a != b {
		t.Errorf("unstable digest: %q vs %q, %v", a, b, err)
	}
	c, err := HashIPSubject("k2", key, "192.0.2.10")
	if err != nil || c == a {
		t.Errorf("rotation does not retire digests: %q", c)
	}
	d, err := HashIPSubject("k1", key, "192.0.2.11")
	if err != nil || d == a {
		t.Errorf("addresses collide: %q", d)
	}
	if strings.Contains(a, "192.0.2.10") {
		t.Errorf("raw IP leaks into subject: %q", a)
	}
	for _, tc := range []struct {
		keyID, ip string
		key       []byte
	}{
		{"", "192.0.2.10", key},
		{"k1", "192.0.2.10", nil},
		{"k1", "not-an-ip", key},
		{"k1", "", key},
	} {
		if _, err := HashIPSubject(tc.keyID, tc.key, tc.ip); err == nil {
			t.Errorf("bad input accepted: %+v", tc)
		}
	}
}

func TestWindowStart(t *testing.T) {
	now := time.Date(2026, 9, 28, 15, 4, 5, 0, time.UTC)
	if got := WindowStart(now, time.Hour); !got.Equal(time.Date(2026, 9, 28, 15, 0, 0, 0, time.UTC)) {
		t.Errorf("window = %v", got)
	}
}

func TestHashIPSubjectNormalizesForms(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	plain, err := HashIPSubject("k1", key, "192.0.2.10")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	// IPv4-mapped IPv6 is the same host: one budget, no farm split.
	mapped, err := HashIPSubject("k1", key, "::ffff:192.0.2.10")
	if err != nil || mapped != plain {
		t.Errorf("mapped = %q, want %q (%v)", mapped, plain, err)
	}
	// Case and leading zeros do not fork subjects either.
	upper, err := HashIPSubject("k1", key, "2001:DB8::1")
	lower, err2 := HashIPSubject("k1", key, "2001:db8::1")
	if err != nil || err2 != nil || upper != lower {
		t.Errorf("case fork: %q vs %q (%v %v)", upper, lower, err, err2)
	}
	for _, bad := range []string{"fe80::1%eth0", "192.0.2.10 ", " 192.0.2.10", "::ffff:999.0.0.1"} {
		if _, err := HashIPSubject("k1", key, bad); err == nil {
			t.Errorf("ambiguous input accepted: %q", bad)
		}
	}
}

// The key identifier is part of what is digested. A new day or another budget
// class therefore gives the same client a digest that cannot be matched to the
// former one, whatever the visible prefix says.
func TestIPDigestChangesWithTheKeyIdentifier(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	digest := func(hash func(string, []byte, string) (string, error), keyID, ip string) string {
		t.Helper()
		subject, err := hash(keyID, key, ip)
		if err != nil {
			t.Fatalf("%s: %v", ip, err)
		}
		rest, found := strings.CutPrefix(subject, "ip:"+keyID+":")
		if !found || len(rest) != 64 {
			t.Fatalf("subject = %q, want ip:%s:<hex>", subject, keyID)
		}
		return rest
	}
	for name, client := range map[string]struct {
		hash func(string, []byte, string) (string, error)
		ip   string
	}{
		"IPv4":     {HashIPSubject, "192.0.2.10"},
		"IPv6 /64": {HashIPSubject, "2001:db8:1:2::1"},
		"IPv6 /48": {HashWideIPSubject, "2001:db8:1:2::1"},
	} {
		today := digest(client.hash, "2026-12-25", client.ip)
		if today != digest(client.hash, "2026-12-25", client.ip) {
			t.Errorf("%s: the digest changes within a day", name)
		}
		if today == digest(client.hash, "2026-12-26", client.ip) {
			t.Errorf("%s: the digest of the next day is the same", name)
		}
		if digest(client.hash, "account-create.v1", client.ip) == digest(client.hash, "account-code.v1", client.ip) {
			t.Errorf("%s: two budget classes share a digest", name)
		}
	}
}

// One IPv6 line owns a whole /64, so it has one allowance like one IPv4
// address. The digest covers the key identifier and the client, in this order.
func TestHashIPSubjectGroupsIPv6Networks(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	subject := func(ip string) string {
		t.Helper()
		s, err := HashIPSubject("k1", key, ip)
		if err != nil {
			t.Fatalf("%s: %v", ip, err)
		}
		return s
	}
	if subject("2001:db8:1:2::1") != subject("2001:db8:1:2:ffff::2") {
		t.Error("two addresses of one /64 get two budgets")
	}
	if subject("2001:db8:1:2::1") == subject("2001:db8:1:3::1") {
		t.Error("two /64 networks share one budget")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("k1\x00192.0.2.10"))
	if want := "ip:k1:" + hex.EncodeToString(mac.Sum(nil)); subject("192.0.2.10") != want {
		t.Errorf("IPv4 digest changed: %q", subject("192.0.2.10"))
	}
}

// The wider budget is per /48 and exists only for IPv6. Its digest never
// equals the /64 one, so both can count the same request.
func TestHashWideIPSubject(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	first, err := HashWideIPSubject("k1", key, "2001:db8:1:2::1")
	if err != nil || first == "" {
		t.Fatalf("wide = %q, %v", first, err)
	}
	if same, _ := HashWideIPSubject("k1", key, "2001:db8:1:ffff::9"); same != first {
		t.Error("two networks of one /48 get two wide budgets")
	}
	if other, _ := HashWideIPSubject("k1", key, "2001:db8:2:2::1"); other == first {
		t.Error("two /48 networks share a wide budget")
	}
	if narrow, _ := HashIPSubject("k1", key, "2001:db8:1::1"); narrow == first {
		t.Error("the /64 and /48 digests collide")
	}
	for _, v4 := range []string{"192.0.2.10", "::ffff:192.0.2.10"} {
		if got, err := HashWideIPSubject("k1", key, v4); got != "" || err != nil {
			t.Errorf("%s has a wide budget: %q %v", v4, got, err)
		}
	}
	for _, bad := range []string{"", "not-an-ip", "fe80::1%eth0"} {
		if _, err := HashWideIPSubject("k1", key, bad); err == nil {
			t.Errorf("bad address accepted: %q", bad)
		}
	}
	policy := DefaultQuotaPolicy()
	wide := policy.Widened()
	for operation, q := range policy.Ops {
		if wide.Ops[operation].Limit != WideClientFactor*q.Limit || wide.Ops[operation].Window != q.Window {
			t.Errorf("%s widened to %+v", operation, wide.Ops[operation])
		}
	}
}

// Many people share one address, one person has one key. The key budget is
// also the base of the invitation and company write limits, so it never
// grows together with the address budget.
func TestAddressPolicyIsSeparateFromTheKeyPolicy(t *testing.T) {
	key, address, wide := DefaultQuotaPolicy(), AddressQuotaPolicy(), WideAddressQuotaPolicy()
	if key.Ops[OperationRegister].Limit != 10 || key.Ops[OperationChallenge].Limit != 60 || key.Ops[OperationWrite].Limit != 200 {
		t.Errorf("key budget changed: %+v", key.Ops)
	}
	if address.Ops[OperationRegister].Limit != 100 || address.Ops[OperationChallenge].Limit != 1200 {
		t.Errorf("address budget = %+v", address.Ops)
	}
	if wide.Ops[OperationRegister].Limit != 400 {
		t.Errorf("wide budget = %+v", wide.Ops)
	}
	if _, limited := wide.Ops[OperationChallenge]; limited {
		t.Error("a whole carrier network shares one challenge budget")
	}
}
