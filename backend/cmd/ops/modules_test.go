package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/modulehealth"
)

func TestModulesRefusesWhatItDoesNotKnow(t *testing.T) {
	for _, args := range [][]string{
		{}, {"repair"}, {"list", "stray"}, {"check", "--repair"}, {"check", "forum"}, {"probe"}, {"probe", "--base", ""},
	} {
		if err := run(append([]string{"modules"}, args...), func(string) string { return "" }); !errors.Is(err, errModulesUsage) {
			t.Errorf("modules %v = %v, want the usage", args, err)
		}
	}
	// A misspelled module must not look like a healthy one.
	for _, command := range []string{"list", "check", "probe"} {
		if err := runModules([]string{command, "--module", "no-such-module"}); err == nil || !strings.Contains(err.Error(), "no-such-module") {
			t.Errorf("%s of an unknown module = %v", command, err)
		}
	}
	if err := runModules([]string{"list"}); err != nil {
		t.Errorf("list = %v", err)
	}
	for _, command := range []string{"ops modules check", "ops modules list", "ops modules probe"} {
		if !strings.Contains(usage, command) {
			t.Errorf("the usage does not name %q", command)
		}
	}
}

func TestOnlyABrokenContractEndsTheCheckWithAnError(t *testing.T) {
	found := []modulehealth.Finding{
		{Module: "forum", Signal: "http", Level: modulehealth.Healthy, Detail: "answered=9 failed=0 slow=0 refused=0"},
		{Module: "forum", Signal: "agenda-late", Level: modulehealth.Broken, Detail: "rows=2", Took: 12 * time.Millisecond},
		{Module: "prices", Signal: "jobs", Level: modulehealth.Degraded, Detail: "anp-import:dead=1,failing=0,late=0"},
		{Module: "coins", Signal: "ledger", Level: modulehealth.Unknown, Detail: "code=sql_42501"},
	}
	var out bytes.Buffer
	if err := tellFindings(found, "", &out); err == nil || err.Error() != "1 contracts are broken" {
		t.Errorf("all modules = %v, want one broken contract", err)
	}
	want := "HEALTHY   forum/http 0ms answered=9 failed=0 slow=0 refused=0\n" +
		"BROKEN    forum/agenda-late 12ms rows=2\n" +
		"DEGRADED  prices/jobs 0ms anp-import:dead=1,failing=0,late=0\n" +
		"UNKNOWN   coins/ledger 0ms code=sql_42501\n"
	if out.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", out.String(), want)
	}
	for module, broken := range map[string]bool{"forum": true, "prices": false, "coins": false} {
		out.Reset()
		if err := tellFindings(found, module, &out); (err != nil) != broken {
			t.Errorf("%s = %v", module, err)
		}
		for line := range strings.Lines(out.String()) {
			if !strings.Contains(line, " "+module+"/") {
				t.Errorf("%s printed %q", module, line)
			}
		}
	}
}

func TestProbeRefusesAnAddressItMustNotAsk(t *testing.T) {
	contracts := []modulehealth.Contract{{Module: "forum", Label: "Fórum", Probes: []modulehealth.Probe{{Path: "/v1/forum/posts"}}}}
	for _, base := range []string{
		"", "api.example.invalid", "/v1", "://",
		"http://api.example.invalid", "http://localhost.example.invalid", "http://127.0.0.1.example.invalid", "http://192.0.2.1",
		"ftp://api.example.invalid", "https://user:synthetic@api.example.invalid", "http://127.0.0.1@api.example.invalid",
		// The path of a probe would end in the query or the fragment, and the
		// first page would answer for every module.
		"https://api.example.invalid/?", "https://api.example.invalid/?key=synthetic", "https://api.example.invalid/#",
	} {
		var out bytes.Buffer
		if err := probeModules(context.Background(), contracts, base, &out); !errors.Is(err, errModulesUsage) || out.Len() != 0 {
			t.Errorf("%q = %v, asked %q; want the usage and no request", base, err, out.String())
		}
	}
}

func TestProbeIsAnonymousAndFollowsNoRedirect(t *testing.T) {
	var asked []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		for _, header := range []string{"Authorization", "Cookie", "Proxy-Authorization", "X-Api-Key"} {
			if r.Header.Get(header) != "" {
				t.Errorf("%s carries %s", r.URL.Path, header)
			}
		}
		if r.Header.Get("User-Agent") != "abastevo-module-probe/1" {
			t.Errorf("the edge cannot tell the client %q", r.Header.Get("User-Agent"))
		}
		// A cookie of one answer must not come back with the next question.
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "synthetic"})
		switch r.URL.Path {
		case "/v1/moved":
			http.Redirect(w, r, "/v1/elsewhere", http.StatusFound)
		case "/v1/private":
			w.WriteHeader(http.StatusUnauthorized)
		case "/v1/down":
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer api.Close()
	module := func(name string, probes ...modulehealth.Probe) modulehealth.Contract {
		return modulehealth.Contract{Module: name, Label: name, Probes: probes}
	}
	good := []modulehealth.Contract{module("forum", modulehealth.Probe{Path: "/v1/forum/posts?limit=1"}), module("silent"),
		module("accounts", modulehealth.Probe{Path: "/v1/private", Status: http.StatusUnauthorized})}
	var out bytes.Buffer
	if err := probeModules(context.Background(), good, api.URL+"/", &out); err != nil {
		t.Errorf("healthy modules = %v\n%s", err, out.String())
	}
	if got := strings.Join(asked, ", "); got != "GET /v1/forum/posts?limit=1, GET /v1/private" {
		t.Errorf("asked %s", got)
	}

	asked = nil
	out.Reset()
	bad := []modulehealth.Contract{module("moved", modulehealth.Probe{Path: "/v1/moved"}), module("down", modulehealth.Probe{Path: "/v1/down"}), good[0]}
	if err := probeModules(context.Background(), bad, api.URL, &out); err == nil || err.Error() != "2 addresses did not answer as declared" {
		t.Errorf("two wrong answers = %v", err)
	}
	if got := strings.Join(asked, ", "); got != "GET /v1/moved, GET /v1/down, GET /v1/forum/posts?limit=1" {
		t.Errorf("asked %s; a redirect must not be followed, and one fault must not hide the next module", got)
	}
	for _, line := range []string{"WRONG moved /v1/moved status=302 want=200 ", "WRONG down /v1/down status=500 want=200 ", "ok    forum "} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("no line %q in\n%s", line, out.String())
		}
	}

	api.Close()
	out.Reset()
	if err := probeModules(context.Background(), good[:1], api.URL, &out); err == nil || !strings.Contains(out.String(), "status=0") {
		t.Errorf("a server that is away = %v\n%s", err, out.String())
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := probeModules(cancelled, good, api.URL, &out); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled probe = %v", err)
	}
}
