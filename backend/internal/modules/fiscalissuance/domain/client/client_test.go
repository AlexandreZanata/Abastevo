package client

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

const cid = "82ee58b9-6e74-4228-874e-09d6f38bf099"
const rid = "82ee58b9-6e74-4228-874e-09d6f38bf100"
const target = "/v1/fiscal/organizations/82ee58b9-6e74-4228-874e-09d6f38bf101/report/read"
const origin = "https://example.test"

func TestProofBindsAllFieldsAndExactPayload(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := "ed25519:" + base64.RawURLEncoding.EncodeToString(pub)
	body := []byte(`{"month":"2027-01"}`)
	msg := fmt.Sprintf("abastevo-fiscal-v1\n%s\n1700000000\n%s\nPOST\n%s\n%s\n%s", cid, rid, origin, target, body)
	sig := base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(msg)))
	auth := "Fiscal-Ed25519 " + cid + ".1700000000." + rid + "." + sig
	p, ok := Parse(auth)
	if !ok || !p.Verify(pub, origin, target, body) || p.Client != cid || p.Request != rid || p.Unix != 1700000000 {
		t.Fatal("proof was not accepted")
	}
	if !p.Current(p.Unix-60) || !p.Current(p.Unix+60) || p.Current(p.Unix-61) || p.Current(p.Unix+61) {
		t.Fatal("skew")
	}
	for _, bad := range []string{auth + "=", auth + " ", auth + "\n", "Bearer " + auth, strings.ToUpper(auth), strings.Replace(auth, ".17", ".017", 1), strings.Replace(auth, ".17", ".-17", 1), strings.Replace(auth, cid, "", 1), strings.Replace(auth, cid, rid, 1), strings.Replace(auth, rid, cid, 1), strings.Replace(auth, ".17", ".18", 1)} {
		if q, ok := Parse(bad); ok && q.Verify(pub, origin, target, body) {
			t.Fatal("bad proof accepted")
		}
	}
	if p.Verify(pub, origin+"x", target, body) || p.Verify(pub, origin, target+"x", body) || p.Verify(pub, origin, target, append(body, ' ')) || p.Verify(nil, origin, target, body) {
		t.Fatal("unsigned replacement")
	}
	if strings.Contains(fmt.Sprintf("%v %#v", p, p), sig) {
		t.Fatal("leaked proof")
	}
	raw, ok := DecodeKey(key)
	if !ok || !pub.Equal(ed25519.PublicKey(raw)) {
		t.Fatal("public key")
	}
	for _, v := range []string{"", key + "=", key + "\n", key[8:], "ed25519:" + strings.Repeat("A", 43)} {
		if _, ok := DecodeKey(v); ok {
			t.Fatal("invalid key")
		}
	}
}
func TestScopesAndPaidLimits(t *testing.T) {
	if !ValidGrant([]string{"ledger.read", "ledger.write", "cash.read", "cash.write", "schedule.read", "schedule.write"}, 90) || !ValidGrant([]string{"cash.read"}, 1) {
		t.Fatal("grant")
	}
	for _, s := range [][]string{nil, {"cash.read", "cash.read"}, {"schedule.write", "schedule.write"}, {"schedule.admin"}, {"ledger"}, {"cash.write", "admin"}, {"checkout/start"}} {
		if ValidGrant(s, 1) {
			t.Fatal("invalid grant")
		}
	}
	for _, n := range []int{-1, 0, 91} {
		if ValidGrant([]string{"ledger.read"}, n) {
			t.Fatal("duration")
		}
	}
	for code, want := range map[string]int64{"STARTER": 25000, "BUSINESS": 150000, "SCALE": 1000000, "FREE": 0, "": 0} {
		if Limit(code) != want {
			t.Fatal(code)
		}
	}
	for path, scope := range map[string]string{"report/read": "ledger.read", "stock/history": "ledger.read", "stock/read": "ledger.read", "overview/read": "ledger.read", "entries/post": "ledger.write", "drafts/create": "ledger.write", "cash/read": "cash.read", "cash/movements": "cash.read", "cash/history": "cash.read", "cash/record": "cash.write", "cash/agenda": "schedule.read", "cash/terms": "schedule.read", "cash/schedule": "schedule.write", "operations/read": "any", "clients/grant": "", "checkout/start": "", "webhook": "", "": ""} {
		if RequiredScope(path) != scope {
			t.Fatal(path)
		}
	}
}

// B-BR-FIS-193. Any grant may confirm an operation, never more than its area.
func TestStatusGrant(t *testing.T) {
	if ValidGrant([]string{AnyScope}, 1) || Allowed(nil, StatusAction) || !Allowed([]string{"cash.read"}, StatusAction) {
		t.Fatal("status permission")
	}
	if Allowed([]string{"ledger.read"}, "entries/post") || Allowed([]string{"any", ""}, "clients/grant") || !Allowed([]string{"cash.read", "ledger.write"}, "entries/post") {
		t.Fatal("ordinary permission changed")
	}
	for _, tc := range []struct {
		scope, action string
		want          bool
	}{
		{"ledger.read", "entries/post", true}, {"ledger.write", "drafts/create", true}, {"ledger.write", "cash/record", false},
		{"cash.read", "cash/record", true}, {"cash.write", "cash/schedule", false}, {"schedule.read", "cash/schedule", true},
		{"ledger.read", "clients/grant", false}, {"ledger.read", StatusAction, false},
	} {
		if Covers([]string{tc.scope}, tc.action) != tc.want {
			t.Error(tc)
		}
	}
}

// B-BR-FIS-245.
func TestDocumentAllowance(t *testing.T) {
	for plan, want := range map[string]int64{"STARTER": 100, "BUSINESS": 1000, "SCALE": 5000, "FREE": 0, "": 0} {
		if DocumentLimit(plan) != want {
			t.Error("unexpected document allowance", plan)
		}
	}
	const max = 1<<63 - 1
	for _, c := range []struct {
		plan               string
		confirmed, pending int64
		fits               bool
	}{
		{"STARTER", 0, 0, true}, {"STARTER", 99, 0, true}, {"STARTER", 0, 99, true}, {"STARTER", 60, 39, true},
		{"STARTER", 100, 0, false}, {"STARTER", 0, 100, false}, {"STARTER", 60, 40, false}, {"STARTER", 101, 0, false},
		{"BUSINESS", 60, 40, true}, {"", 0, 0, false}, {"FREE", 0, 0, false},
		{"SCALE", -1, 0, false}, {"SCALE", 0, -1, false}, {"SCALE", max, max, false}, {"SCALE", 1, max, false},
	} {
		if DocumentFits(c.plan, c.confirmed, c.pending) != c.fits {
			t.Error("unexpected answer", c)
		}
	}
}
