package fcm

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type staticToken string

func (s staticToken) AccessToken(context.Context) (string, error) {
	if s == "" {
		return "", errors.New("no token")
	}
	return string(s), nil
}

func client(server *httptest.Server, token string) *Client {
	return &Client{Project: "abastevo-push", Tokens: staticToken(token), HTTP: server.Client(), Endpoint: server.URL + "/v1/projects/%s/messages:send"}
}

var notice = TopicMessage{
	Topic: "anp_week", Data: map[string]string{"kind": "anp_week", "v": "1", "survey_end": "2026-12-13"},
	TTL: 72 * time.Hour, CollapseKey: "anp_week", HighPriority: true,
}

func TestSendToTopicPostsADataOnlyAndroidMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/projects/abastevo-push/messages:send" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer synthetic-token" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		var body struct {
			Message map[string]json.RawMessage `json:"message"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if _, ok := body.Message["notification"]; ok {
			t.Error("a notification block would make Android post a fixed text")
		}
		if string(body.Message["topic"]) != `"anp_week"` {
			t.Errorf("topic = %s", body.Message["topic"])
		}
		if got := string(body.Message["android"]); got != `{"collapse_key":"anp_week","priority":"HIGH","ttl":"259200s"}` {
			t.Errorf("android = %s", got)
		}
		if got := string(body.Message["data"]); got != `{"kind":"anp_week","survey_end":"2026-12-13","v":"1"}` {
			t.Errorf("data = %s", got)
		}
		_, _ = w.Write([]byte(`{"name":"projects/abastevo-push/messages/1"}`))
	}))
	defer server.Close()
	if err := client(server, "synthetic-token").SendToTopic(context.Background(), notice); err != nil {
		t.Fatal(err)
	}
}

func TestSendToTopicSortsFailuresIntoRetryOrNot(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusBadRequest: ErrRejected, http.StatusForbidden: ErrRejected, http.StatusNotFound: ErrRejected,
		http.StatusTooManyRequests: ErrUnavailable, http.StatusInternalServerError: ErrUnavailable, http.StatusServiceUnavailable: ErrUnavailable,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		if err := client(server, "synthetic-token").SendToTopic(context.Background(), notice); !errors.Is(err, want) {
			t.Errorf("%d: err = %v, want %v", status, err, want)
		}
		server.Close()
	}
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("sent without a token") }))
	defer server.Close()
	if err := client(server, "").SendToTopic(context.Background(), notice); !errors.Is(err, ErrUnavailable) {
		t.Errorf("token failure: %v", err)
	}
}

func TestSendToTopicRefusesInvalidMessagesBeforeSending(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("invalid message was sent") }))
	defer server.Close()
	bad := []func(*TopicMessage){
		func(m *TopicMessage) { m.Topic = "has space" },
		func(m *TopicMessage) { m.Topic = "" },
		func(m *TopicMessage) { m.Data = nil },
		func(m *TopicMessage) { m.Data = map[string]string{"google.sent_time": "1"} },
		func(m *TopicMessage) { m.Data = map[string]string{"from": "x"} },
		func(m *TopicMessage) { m.Data = map[string]string{"k": strings.Repeat("x", 4001)} },
		func(m *TopicMessage) { m.TTL = 0 },
		func(m *TopicMessage) { m.TTL = 29 * 24 * time.Hour },
	}
	for i, mutate := range bad {
		m := notice
		m.Data = map[string]string{"kind": "anp_week"}
		mutate(&m)
		if err := client(server, "synthetic-token").SendToTopic(context.Background(), m); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d: err = %v", i, err)
		}
	}
}

func syntheticKey(t *testing.T, project string) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	raw, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": project,
		"client_email":   "push@synthetic-project.iam.gserviceaccount.com",
		"private_key_id": "synthetic-key-id",
		"private_key":    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	return raw
}

func TestNewClientSendsToTheKeysProject(t *testing.T) {
	c, err := NewClient(syntheticKey(t, "abastevo-push"), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if c.Project != "abastevo-push" || c.Endpoint != endpointFormat || c.Tokens == nil || c.HTTP == nil {
		t.Fatalf("client = %+v", c)
	}
	if c.HTTP.CheckRedirect == nil || c.HTTP.Timeout <= 0 {
		t.Error("the sender must refuse redirects and bound each call")
	}
}

func TestNewClientRefusesKeysItCannotSendWith(t *testing.T) {
	for name, key := range map[string][]byte{
		"no project":  syntheticKey(t, ""),
		"bad project": syntheticKey(t, "Not A Project"),
		"not json":    []byte("not json"),
		"empty":       nil,
	} {
		if _, err := NewClient(key, 5*time.Second); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSendToTopicLeavesOptionalAndroidFieldsOut(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Message map[string]json.RawMessage `json:"message"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if got := string(body.Message["android"]); got != `{"ttl":"90s"}` {
			t.Errorf("android = %s", got)
		}
	}))
	defer server.Close()
	m := TopicMessage{Topic: "anp_week", Data: map[string]string{"kind": "anp_week"}, TTL: 90*time.Second + 400*time.Millisecond}
	if err := client(server, "synthetic-token").SendToTopic(context.Background(), m); err != nil {
		t.Fatal(err)
	}
}

func TestSendToTopicTreatsATransportFailureAsRetryable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	c := client(server, "synthetic-token")
	server.Close()
	if err := c.SendToTopic(context.Background(), notice); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}
