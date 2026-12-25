package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeReset struct {
	member, reason string
	removed        bool
	err            error
}

func (f *fakeReset) ResetSecondFactor(_ context.Context, member, reason string) (bool, error) {
	f.member, f.reason = member, reason
	return f.removed, f.err
}

func TestSecondFactorResetArguments(t *testing.T) {
	none := func(string) string { return "" }
	got, err := parseSecondFactorReset([]string{"reset", "--owner", "--reason", "lost the authenticator", "--operator", "ops-1"}, none)
	if err != nil || got.member != "" || got.reason != "operator ops-1: lost the authenticator" {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = parseSecondFactorReset([]string{"reset", "--member", adminTarget, "--reason", "lost the authenticator"}, func(string) string { return "ops-2" })
	if err != nil || got.member != adminTarget {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []string{
		"", "status", "reset --reason lost-the-phone", "reset --owner --member " + adminTarget + " --reason lost-the-phone",
		"reset --member nobody --reason lost-the-phone", "reset --owner --reason short", "reset --owner --reason lost-the-phone extra",
		"reset --owner --reason " + strings.Repeat("x", 500),
	} {
		if _, err := parseSecondFactorReset(strings.Fields(bad), func(string) string { return "ops-3" }); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := parseSecondFactorReset([]string{"reset", "--owner", "--reason", "lost the authenticator"}, none); err == nil {
		t.Error("accepted without an operator")
	}
}

func TestSecondFactorResetReports(t *testing.T) {
	for removed, want := range map[bool]string{true: "second factor removed", false: "nothing changed"} {
		var out bytes.Buffer
		store := &fakeReset{removed: removed}
		if err := resetSecondFactor(context.Background(), &out, store, secondFactorReset{member: adminTarget, reason: "why it happened"}); err != nil ||
			!strings.Contains(out.String(), want) || store.member != adminTarget {
			t.Errorf("%q %v", out.String(), err)
		}
	}
	if err := resetSecondFactor(context.Background(), &bytes.Buffer{}, &fakeReset{err: errors.New("down")}, secondFactorReset{}); err == nil {
		t.Error("error lost")
	}
}

// An enrolled operator gives the code as a second line of the private pipe, so
// it never reaches the arguments of a process.
func TestAdminCLISendsTheSecondLineAsCode(t *testing.T) {
	for _, tc := range []struct{ stdin, body string }{
		{syntheticAdminKey() + "\n", `{"key":"` + syntheticAdminKey() + `"}`},
		{syntheticAdminKey() + "\n123456\n", `{"code":"123456","key":"` + syntheticAdminKey() + `"}`},
		{syntheticAdminKey() + "\r\naaaa-bbbb-cccc-dddd", `{"code":"aaaa-bbbb-cccc-dddd","key":"` + syntheticAdminKey() + `"}`},
		{syntheticAdminKey() + "\n\n", ""},
		{syntheticAdminKey() + "\n123456\nmore\n", ""},
		{syntheticAdminKey() + "\n" + strings.Repeat("1", 65) + "\n", ""},
	} {
		sent := ""
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body bytes.Buffer
			_, _ = body.ReadFrom(r.Body)
			sent = body.String()
			w.WriteHeader(http.StatusUnauthorized)
		}))
		err := runAdminClient([]string{"grants"}, adminCLITestEnv(server.URL), strings.NewReader(tc.stdin), &bytes.Buffer{})
		server.Close()
		if err == nil || sent != tc.body || strings.Contains(err.Error(), "123456") {
			t.Errorf("%q: sent %q err %v", strings.TrimPrefix(tc.stdin, syntheticAdminKey()), strings.ReplaceAll(sent, syntheticAdminKey(), "KEY"), err)
		}
	}
}

// A refusal about the code says what to do; the status alone does not.
func TestAdminCLIExplainsTheCodeRefusals(t *testing.T) {
	for code, want := range map[string]string{
		"admin.code-required": "second line of the same pipe",
		"admin.code-refused":  "wait for the next code",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":"` + code + `"}}`))
		}))
		err := runAdminClient([]string{"grants"}, adminCLITestEnv(server.URL), strings.NewReader(syntheticAdminKey()+"\n"), &bytes.Buffer{})
		server.Close()
		if err == nil || !strings.Contains(err.Error(), "HTTP 403") || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", code, err)
		}
	}
}
