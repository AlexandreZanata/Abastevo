package e2e

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/smtp"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheJourneysRefuseProduction(t *testing.T) {
	for _, address := range []string{
		"https://abastevo.com.br", "https://api.abastevo.com.br", "https://API.Abastevo.com.br./", "http://api.abastevo.com.br:8080",
		"https://www.abastevo.com.br", "https://admin.abastevo.com.br", "ftp://127.0.0.1", "127.0.0.1:8080", "https://user@127.0.0.1", "http://127.0.0.1/v1", "",
	} {
		if err := CheckAddress(address); err == nil {
			t.Errorf("%q was accepted", address)
		}
	}
	for _, address := range []string{"http://127.0.0.1:18080", "http://[::1]:18080", "http://api:8080/", "https://notabastevo.com.br.test.invalid"} {
		if err := CheckAddress(address); err != nil {
			t.Errorf("%q: %v", address, err)
		}
	}
	for _, host := range []string{"abastevo.com.br", "api.abastevo.com.br:443", "Api.Abastevo.Com.Br.", ""} {
		if err := CheckHost(host); err == nil {
			t.Errorf("%q was accepted", host)
		}
	}
	if _, err := NewStack(t.Context(), t.TempDir(), StackOptions{Host: "api.abastevo.com.br"}); err == nil {
		t.Error("a stack was made for the production host")
	}
	if _, err := StartProvider(t.Context(), ProviderOptions{Storage: "https://storage.abastevo.com.br", Bucket: "photos"}); err == nil {
		t.Error("the production object store was accepted")
	}
}

// TestIsolationHelperProcess is a process that calls the address in
// E2E_ISOLATION_URL with Go's default client, as the API and the worker do.
func TestIsolationHelperProcess(t *testing.T) {
	address := os.Getenv("E2E_ISOLATION_URL")
	if address == "" {
		return
	}
	response, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	t.Logf("answer %d %s", response.StatusCode, body)
}

func isolatedCall(t *testing.T, stack *Stack, address string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestIsolationHelperProcess$", "-test.v")
	cmd.Env = append(append(os.Environ(), stack.Env()...), "E2E_ISOLATION_URL="+address)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func newTestStack(t *testing.T) *Stack {
	t.Helper()
	stack, err := NewStack(t.Context(), t.TempDir(), StackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return stack
}

// A process with the environment of the stack reaches the simulated providers
// and nothing else, and the attempt fails the run.
func TestAProcessOfTheStackReachesOnlyTheSimulator(t *testing.T) {
	stack := newTestStack(t)
	if out, err := isolatedCall(t, stack, "https://www.googleapis.com/oauth2/v3/certs"); err != nil || !strings.Contains(out, `answer 200 {"keys":[{`) || !strings.Contains(out, googleKeyID) {
		t.Fatalf("the simulated Google did not answer: %v: %s", err, out)
	}
	if !Run(t.Context(), io.Discard, "isolation", func(t T) { stack.Provider.CheckIsolation(t) }) {
		t.Fatal("a simulated provider counted as a stranger")
	}
	for _, address := range []string{"https://api.stripe.com/v1/customers", "http://example.invalid/", "https://www.googleapis.com/another/path"} {
		stack := newTestStack(t)
		out, err := isolatedCall(t, stack, address)
		if strings.Contains(out, "answer 200") {
			t.Errorf("%s answered: %v: %s", address, err, out)
		}
		var said strings.Builder
		if Run(t.Context(), &said, "isolation", func(t T) { stack.Provider.CheckIsolation(t) }) {
			t.Errorf("%s did not fail the run", address)
		}
		if host := strings.Split(address, "/")[2]; !strings.Contains(said.String(), host) {
			t.Errorf("the failure does not name %s: %s", host, said.String())
		}
	}
}

// Containers reach the simulators by a name that is not a loopback one. The
// storage and the AdMob keys then still answer without the proxy, which knows
// the providers only; every other call keeps going through it.
func TestTheSideServiceNeedsNoProxyUnderAnyName(t *testing.T) {
	if direct := os.Getenv("E2E_DIRECT_ADDRESS"); direct != "" {
		for address, want := range map[string]bool{direct: false, "simulators.test.invalid:443": true, hostPlay: true} {
			request, err := http.NewRequest(http.MethodGet, "https://"+address+"/", nil)
			if err != nil {
				t.Fatal(err)
			}
			if proxy, err := http.ProxyFromEnvironment(request); err != nil || (proxy != nil) != want {
				t.Errorf("%s through the proxy %v, want %t: %v", address, proxy, want, err)
			}
		}
		return
	}
	stack, err := NewStack(t.Context(), t.TempDir(), StackOptions{ProviderOptions: ProviderOptions{Advertise: "simulators.test.invalid"}})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTheSideServiceNeedsNoProxyUnderAnyName$")
	cmd.Env = append(append(os.Environ(), stack.Env()...), "E2E_DIRECT_ADDRESS="+stack.Provider.sideAddr)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// A process of the stack trusts the authority of the run and none of the
// machine: without the proxy a real provider would still be refused.
func TestAProcessOfTheStackTrustsOnlyItsAuthority(t *testing.T) {
	if file := os.Getenv("E2E_ONLY_AUTHORITY"); file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		only := x509.NewCertPool()
		only.AppendCertsFromPEM(raw)
		trusted, err := x509.SystemCertPool()
		if err != nil || !trusted.Equal(only) {
			t.Fatalf("the process trusts other authorities: %v", err)
		}
		return
	}
	stack := newTestStack(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestAProcessOfTheStackTrustsOnlyItsAuthority$")
	cmd.Env = append(append(os.Environ(), stack.Env()...), "E2E_ONLY_AUTHORITY="+filepath.Join(stack.dir, "authority.pem"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func TestTheMailServerKeepsOnlyInvalidAddresses(t *testing.T) {
	stack := newTestStack(t)
	send := func(password, to string) error {
		roots := x509.NewCertPool()
		roots.AppendCertsFromPEM(stack.Provider.authority)
		conn, err := tls.Dial("tcp", stack.Provider.mailAddr, &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})
		if err != nil {
			t.Fatal(err)
		}
		client, err := smtp.NewClient(conn, "localhost")
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		if err := client.Auth(smtp.PlainAuth("", MailUser, password, "localhost")); err != nil {
			return err
		}
		if err := client.Mail("no-reply@test.invalid"); err != nil {
			return err
		}
		if err := client.Rcpt(to); err != nil {
			return err
		}
		w, err := client.Data()
		if err != nil {
			return err
		}
		if _, err := io.WriteString(w, "Subject: code\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nSeu c=C3=B3digo: 012345\r\n"); err != nil {
			return err
		}
		return w.Close()
	}
	if err := send(stack.Provider.mailPassword, "Driver@test.invalid"); err != nil {
		t.Fatal(err)
	}
	if code := stack.Provider.Code(t, "driver@test.invalid", 1); code != "012345" {
		t.Fatalf("code %q", code)
	}
	if err := send("wrong", "driver@test.invalid"); err == nil {
		t.Error("another password signed in")
	}
	if err := send(stack.Provider.mailPassword, "driver@example.com"); err == nil {
		t.Error("a deliverable address was accepted")
	}
	if Run(t.Context(), io.Discard, "isolation", func(t T) { stack.Provider.CheckIsolation(t) }) {
		t.Error("refused mail did not fail the run")
	}
}

func TestRunReportsFailuresAndCrashes(t *testing.T) {
	order := ""
	for name, tc := range map[string]struct {
		check func(T)
		want  bool
	}{
		"passes":  {func(t T) { t.Cleanup(func() { order += "2" }); t.Cleanup(func() { order += "1" }) }, true},
		"errors":  {func(t T) { t.Errorf("wrong value") }, false},
		"stops":   {func(t T) { t.Fatalf("wrong value"); panic("Fatalf returned") }, false},
		"crashes": {func(T) { panic("no answer") }, false},
	} {
		if got := Run(context.Background(), io.Discard, name, tc.check); got != tc.want {
			t.Errorf("%s: %t", name, got)
		}
	}
	if order != "12" {
		t.Errorf("clean-ups ran as %q", order)
	}
}

func TestAnswerChecksReadValuesByPath(t *testing.T) {
	answer := func(t T) Answer {
		return Answer{t: t, name: "GET /", Status: 200, Raw: []byte(`{"plan":"business","end":null,"items":[{"amount":5900}]}`)}
	}
	if !Run(t.Context(), io.Discard, "right", func(t T) {
		answer(t).Want(200).Is("plan", "business", "items.0.amount", 5900, "end", nil)
	}) {
		t.Error("right values were refused")
	}
	for name, check := range map[string]func(Answer){
		"another value": func(a Answer) { a.Is("items.0.amount", 5901) }, "no such path": func(a Answer) { a.Is("items.1.amount", 5900) },
		"status": func(a Answer) { a.Want(201) }, "cacheable refusal": func(a Answer) { a.Refused(200, "") },
	} {
		if Run(t.Context(), io.Discard, name, func(t T) { check(answer(t)) }) {
			t.Errorf("%s passed", name)
		}
	}
}

// A runner that was given the wrong address must not write there.
func TestTheRunnerWritesOnlyToItsOwnDatabase(t *testing.T) {
	name := "Posto de Outra Pessoa"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Host != "test.invalid" {
			t.Errorf("%s to %s", r.Method, r.Host)
		}
		fmt.Fprintf(w, `{"display_name":%q}`, name)
	}))
	defer server.Close()
	target := &Target{API: server.URL, Stack: &Stack{Host: "test.invalid"}}
	if err := target.WaitReady(t.Context()); err == nil || !strings.Contains(err.Error(), "another database") {
		t.Errorf("got %v", err)
	}
	name = "Posto Ensaio 1"
	if err := target.WaitReady(t.Context()); err != nil {
		t.Error(err)
	}
}
