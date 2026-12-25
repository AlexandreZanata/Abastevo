//go:build integration

package main

// Response contracts of the help reports. Every helpdesk operation of
// contracts/openapi/v1.yaml runs against the real API process, and every answer
// is held to what that file declares: status, media type, body schema and
// headers. What is asserted on top are the business rules of B-BR-HELP, never
// how they are kept, so a change behind the contract leaves this test alone.
//
// A new operation or a new documented status fails the test until it is
// provoked here or listed in helpdeskUnprovoked with the reason.
//
// Every run creates its own identities, each with its own client address, and
// all runs of one process share one database, so -count=2 repeats the whole
// contract on a database that already holds the first run.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

// The reasons a documented answer is not produced here.
const (
	noAllowance = "no allowance per client or account applies to this operation"
	signInOnly  = "the only allowance of the administration is on signing in"
)

// helpdeskUnprovoked lists the documented answers this test does not provoke.
// An entry that the contract dropped, or that the test does receive, fails it.
var helpdeskUnprovoked = map[string]string{
	"POST " + listRoute + " 429":     noAllowance,
	"POST " + readRoute + " 429":     noAllowance,
	"POST " + closeRoute + " 429":    noAllowance,
	"POST " + completeRoute + " 429": noAllowance,
	"POST " + statusRoute + " 429":   noAllowance,
	"POST " + linkRoute + " 429":     noAllowance,
	"POST " + codesRoute + " 429":    noAllowance,
	"POST " + endRoute + " 429":      noAllowance,
	"PUT " + partRoute + " 409": "only a reservation that lapsed after 30 minutes answers it; " +
		"TestHelpdeskFromThePhoneToSupport moves that time",
	"POST " + answerRoute + " 429":  signInOnly,
	"POST " + resolveRoute + " 429": signInOnly,
	"POST " + shutRoute + " 429":    signInOnly,
	"POST " + openRoute + " 429":    signInOnly,
	"GET " + supportRoute + " 400":  "a malformed identifier answers 404 and the route takes no other input",
}

// contractDatabase is one database for every run of this process.
var contractDatabase struct {
	sync.Mutex
	name, dsn string
}

func TestMain(m *testing.M) {
	code := m.Run()
	if err := dropContractDatabase(); err != nil {
		fmt.Fprintln(os.Stderr, "drop the contract database:", err)
		code = 1
	}
	os.Exit(code)
}

func dropContractDatabase() error {
	contractDatabase.Lock()
	defer contractDatabase.Unlock()
	if contractDatabase.name == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	control, err := pgx.Connect(ctx, os.Getenv("ANPFUEL_TEST_DATABASE_URL"))
	if err != nil {
		return err
	}
	defer control.Close(ctx)
	_, err = control.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{contractDatabase.name}.Sanitize()+" WITH (FORCE)")
	contractDatabase.name = ""
	return err
}

// sharedContractDatabase creates and migrates the database on the first run and
// gives the same one to the next.
func sharedContractDatabase(t *testing.T) string {
	t.Helper()
	contractDatabase.Lock()
	defer contractDatabase.Unlock()
	if contractDatabase.name != "" {
		t.Logf("repeating on the database %s", contractDatabase.name)
		return contractDatabase.dsn
	}
	ctx := t.Context()
	base := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	if base == "" {
		t.Fatal("ANPFUEL_TEST_DATABASE_URL must name disposable test infrastructure")
	}
	location, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	control, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close(context.Background())
	name := "helpdesk_contract_" + syntheticHex(t, 8)
	if _, err := control.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	contractDatabase.name = name
	location.Path = "/" + name
	contractDatabase.dsn = location.String()
	if _, err := migratetest.Apply(ctx, contractDatabase.dsn, dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	t.Logf("contract database %s", name)
	return contractDatabase.dsn
}

type contractOperation struct {
	method, path string
	item         *openapi3.PathItem
	op           *openapi3.Operation
}

// helpdeskContract drives the real process and remembers which documented
// answers it received. Operations are named "METHOD /path/of/the/contract".
type helpdeskContract struct {
	base       string
	client     *http.Client
	operations map[string]contractOperation

	mu   sync.Mutex
	seen map[string]map[int]bool
}

type contractAnswer struct {
	status int
	header http.Header
	body   []byte
}

func (a contractAnswer) json() map[string]any {
	out := map[string]any{}
	_ = json.Unmarshal(a.body, &out)
	return out
}

func newHelpdeskContract(t *testing.T, base string) *helpdeskContract {
	t.Helper()
	c := &helpdeskContract{base: base, client: &http.Client{Timeout: 30 * time.Second},
		operations: map[string]contractOperation{}, seen: map[string]map[int]bool{}}
	for path, item := range contractDocument(t).Paths.Map() {
		for method, op := range item.Operations() {
			// The path catches the support routes, the tag anything that moves.
			if strings.Contains(path, "/helpdesk") || slices.Contains(op.Tags, "helpdesk") {
				c.operations[method+" "+path] = contractOperation{method, path, item, op}
			}
		}
	}
	if len(c.operations) == 0 {
		t.Fatal("the contract names no helpdesk operation")
	}
	return c
}

func (c *helpdeskContract) request(t *testing.T, base, method, path string, body []byte, header map[string]string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, base+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	return req
}

// exchange performs one request of the operation and holds the answer to the
// contract. It is safe to call from several goroutines.
func (c *helpdeskContract) exchange(name string, req *http.Request) (contractAnswer, error) {
	operation, known := c.operations[name]
	if !known {
		return contractAnswer{}, fmt.Errorf("%s is not a helpdesk operation of the contract", name)
	}
	response, err := c.client.Do(req)
	if err != nil {
		return contractAnswer{}, fmt.Errorf("%s: %w", name, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return contractAnswer{}, fmt.Errorf("%s: %w", name, err)
	}
	got := contractAnswer{response.StatusCode, response.Header, body}
	c.mu.Lock()
	if c.seen[name] == nil {
		c.seen[name] = map[int]bool{}
	}
	c.seen[name][response.StatusCode] = true
	c.mu.Unlock()
	problems := []error{documentedAnswer(operation.op, response, body), declaredHeaders(operation.op, response)}
	if response.Header.Get("Cache-Control") != "no-store" {
		problems = append(problems, fmt.Errorf("status %d may be cached", response.StatusCode))
	}
	if err := errors.Join(problems...); err != nil {
		return got, fmt.Errorf("%s: %w: %.300s", name, err, body)
	}
	return got, nil
}

// declaredHeaders holds the headers of an answer to the declared ones. A
// delivered file must carry each of them, and a refusal for going too fast must
// say when to come back.
func declaredHeaders(operation *openapi3.Operation, response *http.Response) error {
	reference := operation.Responses.Status(response.StatusCode)
	if reference == nil {
		return nil // documentedAnswer reports the status
	}
	status := response.StatusCode
	required := status == http.StatusOK || status == http.StatusPartialContent ||
		status == http.StatusRequestedRangeNotSatisfiable || status == http.StatusTooManyRequests
	var problems []error
	if status == http.StatusTooManyRequests {
		if after, err := strconv.Atoi(response.Header.Get("Retry-After")); err != nil || after < 1 {
			problems = append(problems, fmt.Errorf("429 with Retry-After %q", response.Header.Get("Retry-After")))
		}
	}
	for name, header := range reference.Value.Headers {
		value := response.Header.Get(name)
		if value == "" {
			if required || header.Value.Required {
				problems = append(problems, fmt.Errorf("status %d without the header %s", status, name))
			}
			continue
		}
		schema := header.Value.Schema.Value
		var typed any = value
		if schema.Type.Is("integer") {
			number, err := strconv.ParseFloat(value, 64)
			if err != nil {
				problems = append(problems, fmt.Errorf("header %s: %q is not a number", name, value))
				continue
			}
			typed = number
		}
		if err := schema.VisitJSON(typed); err != nil {
			problems = append(problems, fmt.Errorf("header %s=%q: %w", name, value, err))
		}
	}
	return errors.Join(problems...)
}

func (c *helpdeskContract) send(t *testing.T, name string, req *http.Request, want int) contractAnswer {
	t.Helper()
	got, err := c.exchange(name, req)
	if err != nil {
		if got.status == 0 {
			t.Fatal(err)
		}
		t.Error(err)
	}
	if got.status != want {
		t.Fatalf("%s = %d, want %d: %.300s", name, got.status, want, got.body)
	}
	return got
}

// accepts reports how the request schema of the operation judges a body.
func (c *helpdeskContract) accepts(t *testing.T, name string, body map[string]any) error {
	t.Helper()
	request := c.operations[name].op.RequestBody
	if request == nil {
		t.Fatalf("%s takes no body in the contract", name)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	return request.Value.Content.Get("application/json").Schema.Value.VisitJSON(value)
}

func merged(parts ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, part := range parts {
		for k, v := range part {
			out[k] = v
		}
	}
	return out
}

// person is one account of this run, on an address of its own.
type person struct {
	id, ip string
	proof  map[string]any
}

// freshAddress is a client network nobody used before, so that the allowances
// of earlier people and earlier runs never apply.
func freshAddress(t *testing.T) string {
	t.Helper()
	return "2001:db8:" + syntheticHex(t, 2) + ":" + syntheticHex(t, 2) + "::1"
}

// post sends a JSON body to an owner operation from the person's address; ids
// fill the path in order. A body that is accepted must satisfy the contract.
func (c *helpdeskContract) post(t *testing.T, from person, route string, body map[string]any, want int, ids ...string) map[string]any {
	t.Helper()
	name := "POST " + route
	if want < 300 {
		if err := c.accepts(t, name, body); err != nil {
			t.Errorf("%s: the server is asked to accept a body the contract refuses: %v", name, err)
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := c.request(t, c.base, http.MethodPost, filled(route, ids...), raw,
		map[string]string{"Content-Type": "application/json", "X-Forwarded-For": from.ip})
	return c.send(t, name, req, want).json()
}

// invalid sends a body that both the contract and the server must refuse.
func (c *helpdeskContract) invalid(t *testing.T, from person, route string, body map[string]any, ids ...string) {
	t.Helper()
	if c.accepts(t, "POST "+route, body) == nil {
		t.Errorf("POST %s: the contract accepts a body the server must refuse: %v", route, body)
	}
	c.post(t, from, route, body, 400, ids...)
}

// expect posts and checks the machine code of the refusal.
func (c *helpdeskContract) expect(t *testing.T, from person, route string, body map[string]any, status int, code string, ids ...string) {
	t.Helper()
	if got := errorCode(c.post(t, from, route, body, status, ids...)); got != code {
		t.Errorf("POST %s %d: code %q, want %q", route, status, got, code)
	}
}

const oversized = 70 << 10

// refusals provokes what every owner operation with a body shares: a wrong
// proof, a field of nobody, both proofs and a body over the limit.
func (c *helpdeskContract) refusals(t *testing.T, p person, route string, valid map[string]any, ids ...string) {
	t.Helper()
	c.post(t, p, route, merged(valid, map[string]any{"access_token": "wrong"}), 401, ids...)
	c.invalid(t, p, route, merged(valid, map[string]any{"unexpected": true}), ids...)
	c.invalid(t, p, route, merged(valid, map[string]any{"helpdesk_token": "beside-a-session"}), ids...)
	c.expect(t, p, route, merged(valid, map[string]any{"padding": strings.Repeat("a", oversized)}), 413, "helpdesk.too-large", ids...)
}

func (c *helpdeskContract) person(t *testing.T) person {
	t.Helper()
	p := person{ip: freshAddress(t)}
	call := func(path string, body map[string]any, want int) map[string]any {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := c.request(t, c.base, http.MethodPost, path, raw,
			map[string]string{"Content-Type": "application/json", "X-Forwarded-For": p.ip})
		response, err := c.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		out := map[string]any{}
		if err := json.NewDecoder(response.Body).Decode(&out); err != nil || response.StatusCode != want {
			t.Fatalf("%s = %d %v %v", path, response.StatusCode, out, err)
		}
		return out
	}
	created := call("/v1/accounts/keys", map[string]any{"username": "rc" + syntheticHex(t, 7)}, 201)
	logged := call("/v1/accounts/keys/login", map[string]any{"account_key": created["account_key"]}, 200)
	p.id = logged["account"].(map[string]any)["account_id"].(string)
	p.proof = session(logged["session"].(map[string]any))
	return p
}

// open creates a report and returns its identifier.
func (c *helpdeskContract) open(t *testing.T, p person, subject string, files ...string) string {
	t.Helper()
	return reportID(c.post(t, p, reportsRoute, merged(p.proof, newReport(operationID(t), subject, files...)), 201))
}

// address holds a capability address the server answered to the operation it
// names: a path of the API origin with exactly the declared query.
func (c *helpdeskContract) address(t *testing.T, name, raw string) {
	t.Helper()
	operation := c.operations[name]
	got, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Host != "" || got.Scheme != "" {
		t.Errorf("%s: the address %q leaves the API origin", name, got.Host)
	}
	pattern := "^" + regexp.MustCompile(`\\\{[a-z_]+\\\}`).ReplaceAllString(regexp.QuoteMeta(operation.path), "[^/]+") + "$"
	if !regexp.MustCompile(pattern).MatchString(got.Path) {
		t.Errorf("%s: the address %q is another path", name, got.Path)
	}
	query := got.Query()
	for _, reference := range operation.op.Parameters {
		p := reference.Value
		if p.In != "query" || (!p.Required && !query.Has(p.Name)) {
			continue
		}
		value := query.Get(p.Name)
		query.Del(p.Name)
		var typed any = value
		if p.Schema.Value.Type.Is("integer") {
			number, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Errorf("%s: %s=%q is not a number", name, p.Name, value)
			}
			typed = number
		}
		if err := p.Schema.Value.VisitJSON(typed); value == "" || err != nil {
			t.Errorf("%s: parameter %s of the answered address: %q %v", name, p.Name, value, err)
		}
	}
	if len(query) != 0 {
		t.Errorf("%s: the address has parameters the contract does not declare: %v", name, query)
	}
}

// part sends bytes to an address of a reservation.
func (c *helpdeskContract) part(t *testing.T, p person, address string, data []byte, contentType string) *http.Request {
	t.Helper()
	return c.request(t, c.base, http.MethodPut, address, data,
		map[string]string{"Content-Type": contentType, "X-Forwarded-For": p.ip})
}

func (c *helpdeskContract) putPart(t *testing.T, p person, address string, data []byte, want int) {
	t.Helper()
	c.send(t, "PUT "+partRoute, c.part(t, p, address, data, "application/octet-stream"), want)
}

// download reads a capability address.
func (c *helpdeskContract) download(t *testing.T, p person, address, byteRange string, want int) contractAnswer {
	t.Helper()
	req := c.request(t, c.base, http.MethodGet, address, nil, map[string]string{"X-Forwarded-For": p.ip})
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	return c.send(t, "GET "+contentRoute, req, want)
}

func partAddresses(reserved map[string]any) []string {
	var out []string
	for _, item := range reserved["parts"].([]any) {
		address, _ := item.(map[string]any)["url"].(string)
		out = append(out, address)
	}
	return out
}

// reserve declares the bytes and returns the reservation.
func (c *helpdeskContract) reserve(t *testing.T, p person, kind string, data []byte) map[string]any {
	t.Helper()
	return c.post(t, p, filesRoute, merged(p.proof, declaration(operationID(t), kind, data)), 201)
}

// declare reserves a file of a size without having its bytes.
func declare(t *testing.T, kind string, size int) map[string]any {
	t.Helper()
	return map[string]any{"client_token": operationID(t), "kind": kind, "bytes": size, "sha256": strings.Repeat("a", 64)}
}

// upload reserves, sends every part and asks for processing.
func (c *helpdeskContract) upload(t *testing.T, p person, kind string, data []byte) string {
	t.Helper()
	reserved := c.reserve(t, p, kind, data)
	size := int(reserved["part_bytes"].(float64))
	for index, address := range partAddresses(reserved) {
		c.putPart(t, p, address, data[index*size:min((index+1)*size, len(data))], 204)
	}
	id := reserved["file_id"].(string)
	c.post(t, p, completeRoute, p.proof, 202, id)
	return id
}

// burst repeats a request from several workers until the wanted answer appears.
// Every answer on the way is held to the contract and must be in allowed.
func (c *helpdeskContract) burst(t *testing.T, name string, build func() (*http.Request, error), want int, allowed ...int) {
	t.Helper()
	const workers, most = 8, 2000
	var (
		group     sync.WaitGroup
		mu        sync.Mutex
		sent      int
		found     bool
		problems  []error
		allowance = append(allowed, want)
	)
	for range workers {
		group.Go(func() {
			for {
				mu.Lock()
				if found || sent >= most || len(problems) > 0 {
					mu.Unlock()
					return
				}
				sent++
				mu.Unlock()
				req, err := build()
				var got contractAnswer
				if err == nil {
					got, err = c.exchange(name, req)
				}
				mu.Lock()
				switch {
				case err != nil:
					problems = append(problems, err)
				case !slices.Contains(allowance, got.status):
					problems = append(problems, fmt.Errorf("%s = %d: %.200s", name, got.status, got.body))
				case got.status == want:
					found = true
				}
				mu.Unlock()
			}
		})
	}
	group.Wait()
	if err := errors.Join(problems...); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatalf("%s never answered %d in %d requests", name, want, sent)
	}
}

// coverage fails when an operation went unexercised and, after a run without
// failures, when a documented answer did: a failure already hides answers.
func (c *helpdeskContract) coverage(t *testing.T, answers bool) {
	t.Helper()
	documented := map[string]bool{}
	for name, operation := range c.operations {
		worked := false
		for status := range c.seen[name] {
			worked = worked || status < 300
		}
		if !worked {
			t.Errorf("%s: in the contract and never exercised successfully", name)
		}
		if !answers {
			continue
		}
		for code := range operation.op.Responses.Map() {
			status, err := strconv.Atoi(code)
			if err != nil {
				continue // a default answer
			}
			key := name + " " + code
			documented[key] = true
			_, excused := helpdeskUnprovoked[key]
			switch {
			case c.seen[name][status] && excused:
				t.Errorf("%s: listed as not provoked, and it was: drop it from helpdeskUnprovoked", key)
			case !c.seen[name][status] && !excused:
				t.Errorf("%s: documented and never provoked", key)
			}
		}
	}
	for key := range helpdeskUnprovoked {
		if answers && !documented[key] {
			t.Errorf("%s: listed as not provoked, but the contract no longer declares it", key)
		}
	}
}

// helpdeskContractRun is one run of the contract: the process, its bucket and
// the worker that processes files.
type helpdeskContractRun struct {
	*helpdeskContract
	panel    *helpdeskRig // the administration calls of the integration test
	ownerKey string
}

func TestHelpdeskHTTPContract(t *testing.T) {
	ownerDSN := sharedContractDatabase(t)
	owner, err := pgx.Connect(t.Context(), ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Close(context.Background()) })
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	worker, err := pgxpool.New(t.Context(), login.dsn(t, ownerDSN))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Close)

	bucket := profileBucket(t)
	ownerKey := admindomain.KeyPrefix + adminKeyEntropy(t)
	environment := helpdeskEnvironment(bucket, ownerKey)
	api, _ := startAPIProcess(t, login.dsn(t, ownerDSN), append(environment, "ANPFUEL_HELPDESK_ENABLED=true")...)
	r := &helpdeskContractRun{helpdeskContract: newHelpdeskContract(t, api.base), ownerKey: ownerKey,
		panel: &helpdeskRig{t: t, h: api, worker: worker, bucket: bucket}}

	t.Run("reports belong to their account", r.reports)
	t.Run("account limits", r.limits)
	t.Run("attachments", r.attachments)
	t.Run("computer access", r.computer)
	t.Run("support", r.support)
	t.Run("switched off", func(t *testing.T) {
		off, _ := startAPIProcess(t, login.dsn(t, ownerDSN), append(environment, "ANPFUEL_HELPDESK_ENABLED=false")...)
		r.switchedOff(t, off.base)
	})
	// A run of one subtest cannot cover the contract.
	if !strings.Contains(flag.Lookup("test.run").Value.String(), "/") {
		r.coverage(t, !t.Failed())
	}
}

func adminKeyEntropy(t *testing.T) string {
	t.Helper()
	return syntheticHex(t, 21) + "A" // 43 base64url characters, 32 bytes
}

func helpdeskEnvironment(bucket *config.R2Config, ownerKey string) []string {
	return []string{
		"ANPFUEL_ADMIN_KEY_SHA256=" + admindomain.HashKey(ownerKey), "ANPFUEL_ADMIN_ALLOWED_CIDRS=127.0.0.1/32",
		"ANPFUEL_ADMIN_ORIGIN=" + helpdeskOrigin, "ANPFUEL_TRUSTED_PROXIES=127.0.0.1/32",
		// The allowances by client address are off unless set; production sets this.
		"ANPFUEL_PUBLIC_READS_PER_SECOND=20",
		"ANPFUEL_R2_ENDPOINT=" + bucket.Endpoint, "ANPFUEL_R2_BUCKET=" + bucket.Bucket, "ANPFUEL_R2_REGION=" + bucket.Region,
		"ANPFUEL_R2_ACCESS_KEY_ID=" + bucket.AccessKeyID, "ANPFUEL_R2_SECRET_ACCESS_KEY=" + bucket.SecretAccessKey,
	}
}

func items(answer map[string]any) []map[string]any {
	var out []map[string]any
	for _, item := range answer["items"].([]any) {
		out = append(out, item.(map[string]any))
	}
	return out
}

func messagesOf(report map[string]any) []map[string]any {
	var out []map[string]any
	for _, item := range report["messages"].([]any) {
		out = append(out, item.(map[string]any))
	}
	return out
}

func (r *helpdeskContractRun) reports(t *testing.T) {
	a, b := r.person(t), r.person(t)
	if empty := r.post(t, a, listRoute, a.proof, 200); len(items(empty)) != 0 || empty["open_count"] != 0.0 ||
		empty["open_limit"] != 3.0 || empty["next_cursor"] != nil {
		t.Fatalf("list of a new account %v", empty)
	}

	create := merged(a.proof, newReport(operationID(t), "Mapa em branco"))
	first := r.post(t, a, reportsRoute, create, 201)
	id := reportID(first)
	if reportStatus(first) != "WAITING_SUPPORT" || len(messagesOf(first)) != 1 || messagesOf(first)[0]["author"] != "OWNER" {
		t.Fatalf("new report %v", first)
	}
	if again := r.post(t, a, reportsRoute, create, 201); reportID(again) != id {
		t.Error("a repeated client token made another report")
	}
	r.expect(t, a, reportsRoute, merged(create, map[string]any{"subject": "Outro assunto"}), 409, "helpdesk.conflict")
	// Sent at once, one client token is still one report.
	burstOfOne := r.sameReportAtOnce(t, b)
	if len(burstOfOne) != 1 {
		t.Errorf("one client token sent at once made %d reports", len(burstOfOne))
	}

	for _, route := range []string{readRoute, closeRoute} {
		r.expect(t, b, route, b.proof, 404, "helpdesk.not-found", id)
	}
	r.expect(t, b, messagesRoute, merged(b.proof, reply(operationID(t), "de outra conta")), 404, "helpdesk.not-found", id)
	if got := r.post(t, a, readRoute, a.proof, 200, id); got["report"].(map[string]any)["id"] != id {
		t.Fatalf("read %v", got)
	}

	answer := merged(a.proof, reply(operationID(t), "Continua igual."))
	for range 2 {
		if got := r.post(t, a, messagesRoute, answer, 201, id); len(messagesOf(got)) != 2 {
			t.Fatalf("messages after a repeated reply %v", got["messages"])
		}
	}
	r.expect(t, a, messagesRoute, merged(answer, map[string]any{"body": "Outro texto."}), 409, "helpdesk.conflict", id)

	r.refusals(t, a, listRoute, a.proof)
	r.refusals(t, a, reportsRoute, merged(a.proof, newReport(operationID(t), "Recusado")))
	r.refusals(t, a, readRoute, a.proof, id)
	r.refusals(t, a, messagesRoute, merged(a.proof, reply(operationID(t), "recusada")), id)
	r.refusals(t, a, closeRoute, a.proof, id)
	r.invalid(t, a, reportsRoute, merged(create, map[string]any{"category": "NOT_A_CATEGORY"}))
	r.invalid(t, a, listRoute, merged(a.proof, map[string]any{"limit": 51}))

	// Three reports at a time are open, listed newest activity first.
	others := []string{r.open(t, a, "Segundo chamado"), r.open(t, a, "Terceiro chamado")}
	r.expect(t, a, reportsRoute, merged(a.proof, newReport(operationID(t), "Quarto chamado")), 409, "helpdesk.open-limit")
	page := r.post(t, a, listRoute, merged(a.proof, map[string]any{"limit": 2}), 200)
	cursor, _ := page["next_cursor"].(string)
	if len(items(page)) != 2 || cursor == "" || page["open_count"] != 3.0 ||
		items(page)[0]["id"] != others[1] || items(page)[1]["id"] != others[0] {
		t.Fatalf("first page %v", page)
	}
	rest := r.post(t, a, listRoute, merged(a.proof, map[string]any{"limit": 2, "cursor": cursor}), 200)
	if len(items(rest)) != 1 || rest["next_cursor"] != nil || items(rest)[0]["id"] != id {
		t.Fatalf("second page %v", rest)
	}
	r.post(t, b, listRoute, merged(b.proof, map[string]any{"cursor": cursor}), 400) // bound to its account
	r.post(t, a, listRoute, merged(a.proof, map[string]any{"cursor": "forged"}), 400)

	// Closed is final, and closing again changes nothing.
	closed := r.post(t, a, closeRoute, a.proof, 200, id)
	if reportStatus(closed) != "CLOSED" || closed["closed_at"] == nil {
		t.Fatalf("closed %v", closed)
	}
	if again := r.post(t, a, closeRoute, a.proof, 200, id); again["closed_at"] != closed["closed_at"] {
		t.Error("closing again moved the closing time")
	}
	r.expect(t, a, messagesRoute, merged(a.proof, reply(operationID(t), "Depois de encerrado.")), 409, "helpdesk.conflict", id)
	r.open(t, a, "Vaga liberada")
}

// sameReportAtOnce sends one creation several times together and returns the
// identifiers it was answered with.
func (r *helpdeskContractRun) sameReportAtOnce(t *testing.T, p person) map[string]bool {
	t.Helper()
	raw, err := json.Marshal(merged(p.proof, newReport(operationID(t), "Mesmo envio")))
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	var mu sync.Mutex
	ids := map[string]bool{}
	for range 6 {
		req := r.request(t, r.base, http.MethodPost, reportsRoute, raw,
			map[string]string{"Content-Type": "application/json", "X-Forwarded-For": p.ip})
		group.Go(func() {
			got, err := r.exchange("POST "+reportsRoute, req)
			mu.Lock()
			defer mu.Unlock()
			if err != nil || got.status != 201 {
				t.Errorf("sent at once: %d %v %.200s", got.status, err, got.body)
				return
			}
			ids[reportID(got.json())] = true
		})
	}
	group.Wait()
	return ids
}

func (r *helpdeskContractRun) limits(t *testing.T) {
	// Ten new reports in thirty days, closed ones included.
	a := r.person(t)
	for range 10 {
		r.post(t, a, closeRoute, a.proof, 200, r.open(t, a, "Chamado repetido"))
	}
	r.expect(t, a, reportsRoute, merged(a.proof, newReport(operationID(t), "Um a mais")), 429, "helpdesk.rate-limited")

	// Thirty messages in one hour, the first one included.
	b := r.person(t)
	id := r.open(t, b, "Muitas mensagens")
	for range 29 {
		r.post(t, b, messagesRoute, merged(b.proof, reply(operationID(t), "mais uma")), 201, id)
	}
	r.expect(t, b, messagesRoute, merged(b.proof, reply(operationID(t), "demais")), 429, "helpdesk.rate-limited", id)

	// Twenty reservations in one hour.
	c := r.person(t)
	for range 20 {
		r.post(t, c, filesRoute, merged(c.proof, declare(t, "RECORDING", 1)), 201)
	}
	r.expect(t, c, filesRoute, merged(c.proof, declare(t, "RECORDING", 1)), 429, "helpdesk.rate-limited")

	// Forty mebibytes of one account wait for their bytes at a time.
	d := r.person(t)
	for range 2 {
		r.post(t, d, filesRoute, merged(d.proof, declare(t, "RECORDING", 20<<20)), 201)
	}
	r.expect(t, d, filesRoute, merged(d.proof, declare(t, "PICTURE", 1)), 429, "helpdesk.storage-full")

	// Each kind has its largest size, declared before a byte is sent.
	e := r.person(t)
	r.expect(t, e, filesRoute, merged(e.proof, declare(t, "PICTURE", 3<<20+1)), 413, "helpdesk.too-large")
	r.expect(t, e, filesRoute, merged(e.proof, declare(t, "RECORDING", 20<<20+1)), 413, "helpdesk.too-large")
	r.invalid(t, e, filesRoute, merged(e.proof, declare(t, "DOCUMENT", 10)))
	r.invalid(t, e, filesRoute, merged(e.proof, declare(t, "PICTURE", 0)))
	r.refusals(t, e, filesRoute, merged(e.proof, declare(t, "PICTURE", 10)))
}

func (r *helpdeskContractRun) attachments(t *testing.T) {
	a, b := r.person(t), r.person(t)
	picture, recording := syntheticPicture(t), syntheticRecording(t)

	create := merged(a.proof, declaration(operationID(t), "PICTURE", picture))
	reserved := r.post(t, a, filesRoute, create, 201)
	id := reserved["file_id"].(string)
	address := partAddresses(reserved)[0]
	if reserved["state"] != "RESERVED" || address == "" {
		t.Fatalf("reservation %v", reserved)
	}
	r.address(t, "PUT "+partRoute, address)
	r.expect(t, a, completeRoute, a.proof, 409, "helpdesk.conflict", id) // nothing arrived
	r.expect(t, a, linkRoute, a.proof, 404, "helpdesk.not-found", id)    // not processed
	for _, route := range []string{completeRoute, statusRoute, linkRoute} {
		r.expect(t, b, route, b.proof, 404, "helpdesk.not-found", id)
	}

	r.putPart(t, a, address, picture[1:], 400)
	r.putPart(t, a, tampered(address), picture, 403)
	r.putPart(t, a, address, make([]byte, 1<<20+1), 413)
	for range 2 {
		r.putPart(t, a, address, picture, 204)
	}
	again := r.post(t, a, filesRoute, create, 201)
	if again["file_id"] != id || partAddresses(again)[0] != "" || again["parts"].([]any)[0].(map[string]any)["received"] != true {
		t.Errorf("reserved again after the part arrived %v", again)
	}
	other := merged(a.proof, declaration(create["client_token"].(string), "PICTURE", recording))
	r.expect(t, a, filesRoute, other, 409, "helpdesk.conflict")
	r.expect(t, a, reportsRoute, merged(a.proof, newReport(operationID(t), "Anexo cedo demais", id)), 409, "helpdesk.conflict")
	for range 2 {
		if got := r.post(t, a, completeRoute, a.proof, 202, id); got["state"] != "UPLOADED" {
			t.Fatalf("complete %v", got)
		}
	}
	r.panel.process(t)
	if got := r.post(t, a, statusRoute, a.proof, 200, id); got["state"] != "READY" || got["width"] != 320.0 || got["height"] != 240.0 {
		t.Fatalf("processed picture %v", got)
	}
	r.refusals(t, a, completeRoute, a.proof, id)
	r.refusals(t, a, statusRoute, a.proof, id)
	r.refusals(t, a, linkRoute, a.proof, id)

	link := r.post(t, a, linkRoute, a.proof, 200, id)["url"].(string)
	r.address(t, "GET "+contentRoute, link)
	whole := r.download(t, a, link, "", 200)
	if got := whole.header.Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("a picture is served as %s", got)
	}
	if _, err := jpeg.Decode(bytes.NewReader(whole.body)); err != nil || bytes.Contains(whole.body, []byte("Exif")) {
		t.Errorf("the served picture is not a clean JPEG: %v", err)
	}
	size := len(whole.body)
	piece := r.download(t, a, link, "bytes=2-9", 206)
	if !bytes.Equal(piece.body, whole.body[2:10]) || piece.header.Get("Content-Range") != fmt.Sprintf("bytes 2-9/%d", size) {
		t.Errorf("a range answered %d bytes as %s", len(piece.body), piece.header.Get("Content-Range"))
	}
	if got := r.download(t, a, link, fmt.Sprintf("bytes=%d-", size), 416); got.header.Get("Content-Range") != fmt.Sprintf("bytes */%d", size) {
		t.Errorf("unsatisfiable range %s", got.header.Get("Content-Range"))
	}
	r.download(t, a, tampered(link), "", 403)

	// A processed file is used once, by its account only.
	report := r.post(t, a, reportsRoute, merged(a.proof, newReport(operationID(t), "Com imagem", id)), 201)
	files := messagesOf(report)[0]["files"].([]any)
	if len(files) != 1 || files[0].(map[string]any)["id"] != id {
		t.Fatalf("files of the message %v", files)
	}
	// The small copy of a picture is optional; an address answered for it works.
	if small, ok := files[0].(map[string]any)["thumbnail_url"].(string); ok {
		r.address(t, "GET "+contentRoute, small)
		if got := r.download(t, a, small, "", 200); got.header.Get("Content-Type") != "image/jpeg" {
			t.Errorf("the small copy is served as %s", got.header.Get("Content-Type"))
		}
	}
	r.expect(t, a, messagesRoute, merged(a.proof, reply(operationID(t), "De novo.", id)), 409, "helpdesk.conflict", reportID(report))
	r.expect(t, b, reportsRoute, merged(b.proof, newReport(operationID(t), "Anexo alheio", id)), 404, "helpdesk.not-found")

	video := r.upload(t, a, "RECORDING", recording)
	// Bytes that are not what they were declared to be are never served.
	hostile := r.upload(t, a, "PICTURE", []byte("<html><script>alert(1)</script>"))
	r.panel.process(t)
	if got := r.post(t, a, statusRoute, a.proof, 200, hostile); got["state"] != "REFUSED" {
		t.Errorf("hostile bytes %v", got)
	}
	r.expect(t, a, linkRoute, a.proof, 404, "helpdesk.not-found", hostile)
	r.expect(t, a, messagesRoute, merged(a.proof, reply(operationID(t), "Recusado.", hostile)), 409, "helpdesk.conflict", reportID(report))
	if got := r.post(t, a, statusRoute, a.proof, 200, video); got["state"] != "READY" || got["duration_ms"].(float64) <= 0 {
		t.Fatalf("processed recording %v", got)
	}
	r.post(t, a, messagesRoute, merged(a.proof, reply(operationID(t), "Segue a gravação.", video)), 201, reportID(report))
	movie := r.download(t, a, r.post(t, a, linkRoute, a.proof, 200, video)["url"].(string), "", 200)
	if got := movie.header.Get("Content-Type"); got != "video/mp4" {
		t.Errorf("a recording is served as %s", got)
	}

	r.deletedAccount(t)
	r.busyUploads(t)

	// One address has a bounded number of transfers a second, and is told when
	// to come back.
	get := func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, r.base+link, nil)
		if err == nil {
			req.Header.Set("X-Forwarded-For", a.ip)
			req.Header.Set("Range", "bytes=0-0")
		}
		return req, err
	}
	r.burst(t, "GET "+contentRoute, get, 429, 206, 503)
	put := func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPut, r.base+address, bytes.NewReader(picture))
		if err == nil {
			req.Header.Set("X-Forwarded-For", a.ip)
			req.Header.Set("Content-Type", "application/octet-stream")
		}
		return req, err
	}
	r.burst(t, "PUT "+partRoute, put, 429, 204)
}

// deletedAccount: the addresses given before answer as for nothing at all.
func (r *helpdeskContractRun) deletedAccount(t *testing.T) {
	p := r.person(t)
	picture := syntheticPicture(t)
	id := r.upload(t, p, "PICTURE", picture)
	r.panel.process(t)
	r.open(t, p, "Antes de excluir", id)
	link := r.post(t, p, linkRoute, p.proof, 200, id)["url"].(string)
	waiting := partAddresses(r.reserve(t, p, "PICTURE", picture))[0]
	r.deleteAccount(t, p)
	r.download(t, p, link, "", 404)
	r.putPart(t, p, waiting, picture, 404)
}

func (r *helpdeskContractRun) deleteAccount(t *testing.T, p person) {
	t.Helper()
	raw, err := json.Marshal(p.proof)
	if err != nil {
		t.Fatal(err)
	}
	response, err := r.client.Do(r.request(t, r.base, http.MethodPost, "/v1/accounts/deletion", raw,
		map[string]string{"Content-Type": "application/json", "X-Forwarded-For": p.ip}))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatalf("account deletion = %d", response.StatusCode)
	}
}

// busyUploads: an account that already sends two parts is told to wait.
func (r *helpdeskContractRun) busyUploads(t *testing.T) {
	p := r.person(t)
	addresses := partAddresses(r.post(t, p, filesRoute, merged(p.proof, declare(t, "RECORDING", 8<<20)), 201))
	const sent, held = 6, 2
	release, answers := make(chan struct{}), make(chan contractAnswer, sent)
	for _, address := range addresses[:sent] {
		body, writer := io.Pipe()
		req := r.request(t, r.base, http.MethodPut, address, nil,
			map[string]string{"Content-Type": "application/octet-stream", "X-Forwarded-For": p.ip})
		req.Body, req.ContentLength, req.GetBody = body, 1<<20, nil
		go func() {
			// The last byte waits, so that the part is still arriving.
			_, _ = writer.Write(make([]byte, 1<<20-1))
			<-release
			_, _ = writer.Write([]byte{0})
			_ = writer.Close()
		}()
		go func() {
			got, err := r.exchange("PUT "+partRoute, req)
			if err != nil {
				t.Error(err)
			}
			answers <- got
		}()
	}
	next := func() contractAnswer {
		select {
		case got := <-answers:
			return got
		case <-time.After(20 * time.Second):
			close(release)
			t.Fatal("no answer to a part")
			return contractAnswer{}
		}
	}
	for range sent - held {
		got := next()
		if after, _ := strconv.Atoi(got.header.Get("Retry-After")); got.status != 503 || after < 1 {
			t.Errorf("a part over the share = %d, Retry-After %q", got.status, got.header.Get("Retry-After"))
		}
	}
	close(release)
	for range held {
		if got := next(); got.status != 204 {
			t.Errorf("a slow part = %d %.200s", got.status, got.body)
		}
	}
}

func (r *helpdeskContractRun) computer(t *testing.T) {
	a := r.person(t)
	id := r.open(t, a, "Pelo computador")

	made := r.post(t, a, codesRoute, a.proof, 201)
	code := made["code"].(string)
	// The computer is another machine, on another address.
	screen := person{ip: freshAddress(t)}
	opened := r.post(t, screen, sessionsRoute, map[string]any{"code": code}, 201)
	token := map[string]any{"helpdesk_token": opened["helpdesk_token"]}
	r.expect(t, screen, sessionsRoute, map[string]any{"code": code}, 401, "helpdesk.auth-required") // used once
	r.expect(t, screen, sessionsRoute, map[string]any{"code": "AAAAAAAA"}, 401, "helpdesk.auth-required")
	r.invalid(t, screen, sessionsRoute, map[string]any{"code": code, "unexpected": true})
	r.invalid(t, screen, sessionsRoute, map[string]any{})
	r.post(t, screen, sessionsRoute, map[string]any{"code": code, "padding": strings.Repeat("a", oversized)}, 413)

	// The computer session does everything on the reports of its account.
	if list := r.post(t, screen, listRoute, token, 200); len(items(list)) != 1 || items(list)[0]["id"] != id {
		t.Fatalf("list on the computer %v", list)
	}
	r.post(t, screen, readRoute, token, 200, id)
	r.post(t, screen, messagesRoute, merged(token, reply(operationID(t), "Do computador.")), 201, id)
	second := reportID(r.post(t, screen, reportsRoute, merged(token, newReport(operationID(t), "Aberto no computador")), 201))
	picture := syntheticPicture(t)
	reserved := r.post(t, screen, filesRoute, merged(token, declaration(operationID(t), "PICTURE", picture)), 201)
	file := reserved["file_id"].(string)
	r.putPart(t, screen, partAddresses(reserved)[0], picture, 204)
	r.post(t, screen, completeRoute, token, 202, file)
	r.panel.process(t)
	r.post(t, screen, statusRoute, token, 200, file)
	r.download(t, screen, r.post(t, screen, linkRoute, token, 200, file)["url"].(string), "", 200)
	r.post(t, screen, closeRoute, token, 200, second)

	// It is nothing else: it makes no code and opens no other account data.
	r.invalid(t, screen, codesRoute, token)
	r.post(t, a, codesRoute, map[string]any{"family_id": a.proof["family_id"], "access_token": "wrong"}, 401)
	r.invalid(t, a, codesRoute, merged(a.proof, map[string]any{"unexpected": true}))
	r.post(t, a, codesRoute, merged(a.proof, map[string]any{"padding": strings.Repeat("a", oversized)}), 413)
	borrowed, _ := json.Marshal(map[string]any{"family_id": a.proof["family_id"], "access_token": token["helpdesk_token"]})
	r.panel.h.call(r.panel.h.req(http.MethodPost, "/v1/notifications/list", borrowed), 401)

	for range 2 {
		r.post(t, screen, endRoute, token, 204)
	}
	r.expect(t, screen, listRoute, token, 401, "helpdesk.auth-required")
	r.invalid(t, screen, endRoute, map[string]any{})
	r.invalid(t, screen, endRoute, merged(token, map[string]any{"unexpected": true}))
	r.post(t, screen, endRoute, merged(token, map[string]any{"padding": strings.Repeat("a", oversized)}), 413)

	// Guessing codes from one address is refused for a while.
	guesser := freshAddress(t)
	guess := func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPost, r.base+sessionsRoute, strings.NewReader(`{"code":"BBBBBBBB"}`))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Forwarded-For", guesser)
		}
		return req, err
	}
	r.burst(t, "POST "+sessionsRoute, guess, 429, 401)
}

// admin calls a support operation as the given person; a mutation carries the
// idempotency key.
func (r *helpdeskContractRun) admin(t *testing.T, who panelUser, method, route, path, key string, body map[string]any, want int) contractAnswer {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			t.Fatal(err)
		}
		if want < 300 {
			if err := r.accepts(t, method+" "+route, body); err != nil {
				t.Errorf("%s %s: the server is asked to accept a body the contract refuses: %v", method, route, err)
			}
		}
	}
	header := map[string]string{"Origin": helpdeskOrigin, "Content-Type": "application/json", "Idempotency-Key": key}
	if who.cookie != "" {
		header["Cookie"], header["X-Admin-CSRF"] = "__Host-abv_admin="+who.cookie, who.csrf
	}
	return r.send(t, method+" "+route, r.request(t, r.base, method, path, raw, header), want)
}

// colleague invites a person with exactly these permissions and signs them in.
// The person and the role leave again when the test ends.
func (r *helpdeskContractRun) colleague(t *testing.T, owner panelUser, permissions ...string) panelUser {
	t.Helper()
	name := "Contrato " + syntheticHex(t, 8)
	reason := map[string]any{"reason": "synthetic contract run"}
	rig := r.panel
	_, role := rig.plain(t, owner, http.MethodPost, "/v1/admin/team/roles",
		merged(reason, map[string]any{"name": name, "permissions": permissions}), 201)
	_, invited := rig.plain(t, owner, http.MethodPost, "/v1/admin/team/members",
		merged(reason, map[string]any{"name": name, "role_ids": []any{role["id"]}}), 201)
	t.Cleanup(func() {
		rig.plain(t, owner, http.MethodPost, "/v1/admin/team/members/"+invited["member_id"].(string)+"/remove", reason, 204)
		rig.plain(t, owner, http.MethodPost, "/v1/admin/team/roles/"+role["id"].(string)+"/archive", reason, 204)
	})
	_, accepted := rig.plain(t, panelUser{}, http.MethodPost, "/v1/admin/team/accept", map[string]any{"invitation": invited["invitation"]}, 201)
	return rig.signIn(t, accepted["key"].(string))
}

// queued pages through the waiting reports and returns the wanted ones in the
// order of the queue, which other reports of the database share.
func (r *helpdeskContractRun) queued(t *testing.T, owner panelUser, wanted ...string) []map[string]any {
	t.Helper()
	var found []map[string]any
	path := queueRoute + "?limit=100"
	for range 100 {
		page := r.admin(t, owner, "GET", queueRoute, path, operationID(t), nil, 200).json()
		for _, item := range items(page) {
			if slices.Contains(wanted, item["id"].(string)) {
				found = append(found, item)
			}
		}
		if len(found) == len(wanted) || page["next_cursor"] == "" {
			break
		}
		path = queueRoute + "?limit=100&cursor=" + url.QueryEscape(page["next_cursor"].(string))
	}
	return found
}

func (r *helpdeskContractRun) support(t *testing.T) {
	a, b := r.person(t), r.person(t)
	picture := r.upload(t, a, "PICTURE", syntheticPicture(t))
	r.panel.process(t)
	older := r.open(t, a, "Mais antigo", picture)
	newer := r.open(t, b, "Mais novo")
	// A second message of the owner keeps the place in the queue.
	r.post(t, a, messagesRoute, merged(a.proof, reply(operationID(t), "Alguém viu?")), 201, older)

	nobody := panelUser{}
	owner := r.panel.signIn(t, r.ownerKey)
	reader := r.colleague(t, owner, "helpdesk.read")
	stranger := r.colleague(t, owner, "moderation.read")

	found := r.queued(t, owner, older, newer)
	if len(found) != 2 || found[0]["id"] != older || found[1]["id"] != newer {
		t.Fatalf("the report that waits longest comes first: %v", found)
	}
	// Support sees a public name, never the account, an e-mail or a key.
	shown := r.admin(t, owner, "GET", supportRoute, filled(supportRoute, older), operationID(t), nil, 200)
	if bytes.Contains(shown.body, []byte(a.id)) || bytes.Contains(shown.body, []byte("@")) {
		t.Errorf("support sees more than the public name: %s", shown.body)
	}
	allowed := shown.json()["allowed"].([]any)
	for _, action := range []string{"reply", "resolve", "close"} {
		if !slices.Contains(allowed, any(action)) {
			t.Errorf("the owner of the administration may not %s an open report: %v", action, allowed)
		}
	}
	if len(messagesOf(shown.json())) != 2 {
		t.Errorf("messages support sees: %s", shown.body)
	}
	// Addresses that work without the panel session are for owners only.
	if bytes.Contains(shown.body, []byte("thumbnail_url")) {
		t.Errorf("support is answered an address of the owner: %s", shown.body)
	}
	if got := r.admin(t, reader, "GET", supportRoute, filled(supportRoute, older), operationID(t), nil, 200).json(); len(got["allowed"].([]any)) != 0 {
		t.Errorf("a reader may %v", got["allowed"])
	}

	page := r.admin(t, owner, "GET", queueRoute, queueRoute+"?limit=1", operationID(t), nil, 200).json()
	cursor, _ := page["next_cursor"].(string)
	if len(items(page)) != 1 || cursor == "" {
		t.Fatalf("page of one %v", page)
	}
	for _, path := range []string{"?status=NOT_A_STATE", "?limit=0", "?cursor=forged",
		"?status=WAITING_USER&cursor=" + url.QueryEscape(cursor)} {
		r.admin(t, owner, "GET", queueRoute, queueRoute+path, operationID(t), nil, 400)
	}
	r.admin(t, nobody, "GET", queueRoute, queueRoute, operationID(t), nil, 401)
	r.admin(t, stranger, "GET", queueRoute, queueRoute, operationID(t), nil, 403)
	r.admin(t, nobody, "GET", supportRoute, filled(supportRoute, older), operationID(t), nil, 401)
	r.admin(t, stranger, "GET", supportRoute, filled(supportRoute, older), operationID(t), nil, 403)
	r.admin(t, owner, "GET", supportRoute, filled(supportRoute, operationID(t)), operationID(t), nil, 404)

	why := map[string]any{"reason": "atendimento do chamado"}
	short := map[string]any{"reason": "curta"}
	answerBody := merged(why, map[string]any{"body": "Resposta sintética.", "resolve": false})
	huge := map[string]any{"body": strings.Repeat("a", 17<<10)}
	unknown := operationID(t)
	// What every support command shares.
	refused := func(route, target string, valid map[string]any) {
		path := filled(route, target)
		r.admin(t, owner, "POST", route, path, operationID(t), merged(valid, short), 400)
		r.admin(t, nobody, "POST", route, path, operationID(t), valid, 401)
		r.admin(t, stranger, "POST", route, path, operationID(t), valid, 403)
		r.admin(t, owner, "POST", route, path, operationID(t), merged(valid, huge), 413)
		r.admin(t, owner, "POST", route, filled(route, unknown), operationID(t), valid, 404)
	}
	for _, command := range []struct {
		route string
		body  map[string]any
	}{{answerRoute, answerBody}, {resolveRoute, why}, {shutRoute, why}} {
		refused(command.route, older, command.body)
		r.admin(t, reader, "POST", command.route, filled(command.route, older), operationID(t), command.body, 403)
	}

	decided := func(route string, body map[string]any, key, status string) {
		got := r.admin(t, owner, "POST", route, filled(route, older), key, body, 200).json()
		if got["status"] != status || got["id"] != older {
			t.Fatalf("%s: %v, want %s", route, got, status)
		}
	}
	// One key is one change, however often it arrives, and the owner is told.
	key := operationID(t)
	decided(answerRoute, answerBody, key, "WAITING_USER")
	decided(answerRoute, answerBody, key, "WAITING_USER")
	r.admin(t, owner, "POST", answerRoute, filled(answerRoute, older), key, merged(answerBody, map[string]any{"body": "Outra."}), 409)
	listed := items(r.post(t, a, listRoute, a.proof, 200))[0]
	if listed["unread"] != true || listed["status"] != "WAITING_USER" {
		t.Fatalf("after the answer %v", listed)
	}
	read := r.post(t, a, readRoute, a.proof, 200, older)
	messages := messagesOf(read)
	if len(messages) != 3 || messages[2]["author"] != "SUPPORT" || read["report"].(map[string]any)["unread"] != false {
		t.Fatalf("the owner reads the answer once: %v", read)
	}
	raw, _ := json.Marshal(a.proof)
	var told []any
	for _, notice := range items(r.panel.h.call(r.panel.h.req(http.MethodPost, "/v1/notifications/list", raw), 200)) {
		if notice["kind"] == "helpdesk.reply" {
			told = append(told, notice["payload"].(map[string]any)["report_id"])
		}
	}
	if len(told) != 1 || told[0] != older {
		t.Errorf("one answer, sent twice, is told once about its report: %v", told)
	}

	decided(resolveRoute, why, operationID(t), "RESOLVED")
	r.admin(t, owner, "POST", resolveRoute, filled(resolveRoute, older), operationID(t), why, 409)
	if got := r.post(t, a, messagesRoute, merged(a.proof, reply(operationID(t), "Voltou a falhar.")), 201, older); reportStatus(got) != "WAITING_SUPPORT" {
		t.Fatalf("a reply reopens a resolved report: %v", got)
	}
	decided(answerRoute, merged(answerBody, map[string]any{"resolve": true}), operationID(t), "RESOLVED")
	decided(shutRoute, why, operationID(t), "CLOSED")
	for _, route := range []string{shutRoute, resolveRoute} {
		r.admin(t, owner, "POST", route, filled(route, older), operationID(t), why, 409)
	}
	r.admin(t, owner, "POST", answerRoute, filled(answerRoute, older), operationID(t), answerBody, 409)

	refused(openRoute, picture, why)
	openKey := operationID(t)
	link := r.admin(t, owner, "POST", openRoute, filled(openRoute, picture), openKey, why, 200).json()["url"].(string)
	r.address(t, "GET "+bytesRoute, link)
	r.admin(t, owner, "POST", openRoute, filled(openRoute, picture), openKey, why, 409) // no second address
	r.admin(t, reader, "POST", openRoute, filled(openRoute, picture), operationID(t), why, 200)

	content := func(who panelUser, path, byteRange string, want int) contractAnswer {
		header := map[string]string{}
		if who.cookie != "" {
			header["Cookie"] = "__Host-abv_admin=" + who.cookie
		}
		if byteRange != "" {
			header["Range"] = byteRange
		}
		return r.send(t, "GET "+bytesRoute, r.request(t, r.base, http.MethodGet, path, nil, header), want)
	}
	whole := content(owner, link, "", 200)
	if _, err := jpeg.Decode(bytes.NewReader(whole.body)); err != nil || whole.header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("support downloads %s: %v", whole.header.Get("Content-Type"), err)
	}
	if piece := content(owner, link, "bytes=0-3", 206); !bytes.Equal(piece.body, whole.body[:4]) {
		t.Error("a range of the support download is other bytes")
	}
	content(owner, link, fmt.Sprintf("bytes=%d-", len(whole.body)), 416)
	content(nobody, link, "", 401)
	content(reader, link, "", 403) // opened by another person
	content(stranger, link, "", 403)
	content(owner, tampered(link), "", 403)

	// The files of a deleted account are gone for support too.
	c := r.person(t)
	gone := r.upload(t, c, "PICTURE", syntheticPicture(t))
	r.panel.process(t)
	r.open(t, c, "Vai excluir a conta", gone)
	opened := r.admin(t, owner, "POST", openRoute, filled(openRoute, gone), operationID(t), why, 200).json()["url"].(string)
	r.deleteAccount(t, c)
	content(owner, opened, "", 404)

	// Leave the queue as this run found it.
	r.post(t, b, closeRoute, b.proof, 200, newer)
}

// switchedOff: with the module off, every operation of the contract answers
// that it is unavailable, including ones added later.
func (r *helpdeskContractRun) switchedOff(t *testing.T, base string) {
	owner := r.panel.signIn(t, r.ownerKey)
	for name, operation := range r.operations {
		var body []byte
		header := map[string]string{"X-Forwarded-For": freshAddress(t)}
		if strings.HasPrefix(operation.path, "/v1/admin/") {
			header = map[string]string{"Origin": helpdeskOrigin, "Cookie": "__Host-abv_admin=" + owner.cookie,
				"X-Admin-CSRF": owner.csrf, "Idempotency-Key": operationID(t)}
		}
		if operation.op.RequestBody != nil {
			body = []byte("{}")
			for media := range operation.op.RequestBody.Value.Content {
				header["Content-Type"] = media
			}
		}
		req := r.request(t, base, operation.method, samplePath(t, operation.path, operation.item, operation.op), body, header)
		got, err := r.exchange(name, req)
		if err != nil {
			t.Error(err)
		}
		if got.status != 503 || errorCode(got.json()) != "helpdesk.unavailable" {
			t.Errorf("%s with the module off = %d %.200s", name, got.status, got.body)
		}
	}
}
