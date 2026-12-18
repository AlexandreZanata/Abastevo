// Package fcm sends data messages through the Firebase Cloud Messaging HTTP
// v1 API with a service account key (ADR-029). It knows nothing about who a
// message is for beyond the target the caller names.
package fcm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/googleauth"
)

// Scope is the OAuth scope FCM HTTP v1 requires.
const Scope = "https://www.googleapis.com/auth/firebase.messaging"

const (
	endpointFormat = "https://fcm.googleapis.com/v1/projects/%s/messages:send"
	maxDataBytes   = 4000
	maxTTL         = 28 * 24 * time.Hour
)

var (
	// ErrInvalid reports a message this client refuses to send.
	ErrInvalid = errors.New("fcm: invalid message")
	// ErrRejected reports a message FCM refused; retrying will not help.
	ErrRejected = errors.New("fcm: message rejected")
	// ErrUnavailable reports a failure worth retrying later.
	ErrUnavailable = errors.New("fcm: unavailable")

	topicPattern = regexp.MustCompile(`^[a-zA-Z0-9_.~%-]{1,900}$`)
)

// TokenSource yields OAuth bearer tokens for Scope.
type TokenSource interface {
	AccessToken(ctx context.Context) (string, error)
}

// Client sends to one Firebase project.
type Client struct {
	Project string
	Tokens  TokenSource
	HTTP    *http.Client
	// Endpoint overrides the FCM URL in tests; it keeps one %s for the project.
	Endpoint string
}

// NewClient builds a client from a service account JSON key; the project is
// the key's project_id.
func NewClient(keyJSON []byte, timeout time.Duration) (*Client, error) {
	account, err := googleauth.New(keyJSON, Scope, nil, timeout)
	if err != nil {
		return nil, err
	}
	if account.ProjectID() == "" {
		return nil, googleauth.ErrInvalidKey
	}
	return &Client{Project: account.ProjectID(), Tokens: account, HTTP: account.HTTPClient(), Endpoint: endpointFormat}, nil
}

// TopicMessage is a data-only message for every device on a topic.
type TopicMessage struct {
	Topic        string
	Data         map[string]string
	TTL          time.Duration
	CollapseKey  string
	HighPriority bool
}

func (m TopicMessage) validate() error {
	if !topicPattern.MatchString(m.Topic) || len(m.Data) == 0 || m.TTL <= 0 || m.TTL > maxTTL || len(m.CollapseKey) > 100 {
		return ErrInvalid
	}
	size := 0
	for key, value := range m.Data {
		lower := strings.ToLower(key)
		if key == "" || lower == "from" || lower == "message_type" || lower == "collapse_key" ||
			strings.HasPrefix(lower, "google") || strings.HasPrefix(lower, "gcm") {
			return ErrInvalid
		}
		size += len(key) + len(value)
	}
	if size > maxDataBytes {
		return ErrInvalid
	}
	return nil
}

// SendToTopic sends m once. 429 and 5xx answers and transport errors are
// ErrUnavailable; other non-2xx answers are ErrRejected.
func (c *Client) SendToTopic(ctx context.Context, m TopicMessage) error {
	if err := m.validate(); err != nil {
		return err
	}
	android := map[string]any{"ttl": fmt.Sprintf("%ds", int64(m.TTL/time.Second))}
	if m.HighPriority {
		android["priority"] = "HIGH"
	}
	if m.CollapseKey != "" {
		android["collapse_key"] = m.CollapseKey
	}
	body, err := json.Marshal(map[string]any{"message": map[string]any{"topic": m.Topic, "data": m.Data, "android": android}})
	if err != nil {
		return ErrInvalid
	}
	token, err := c.Tokens.AccessToken(ctx)
	if err != nil {
		return ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf(c.Endpoint, c.Project), bytes.NewReader(body))
	if err != nil {
		return ErrInvalid
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 16<<10))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		return ErrUnavailable
	default:
		return ErrRejected
	}
}
