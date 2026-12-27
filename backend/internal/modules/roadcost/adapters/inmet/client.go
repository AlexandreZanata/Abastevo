// Package inmet reads the active weather alerts of the Brazilian national
// meteorology institute.
package inmet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
)

// DefaultURL is the public endpoint behind INMET's own alert page.
const DefaultURL = "https://apiprevmet3.inmet.gov.br/avisos/ativos"

const (
	maxBody   = 16 << 20
	maxAlerts = 2_000
)

// ErrSource means INMET answered something other than the known profile.
var ErrSource = errors.New("INMET alerts not readable")

// brasilia is the zone of the published local times (no summer time today).
var brasilia = time.FixedZone("BRT", -3*60*60)

// Client implements application.AlertSource.
type Client struct {
	URL  string
	HTTP *http.Client
}

// New builds the production client; it follows no redirect.
func New() Client {
	return Client{URL: DefaultURL, HTTP: &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type wireAlert struct {
	ID           int64           `json:"id"`
	Description  string          `json:"descricao"`
	Severity     string          `json:"severidade"`
	Start        string          `json:"inicio"`
	End          string          `json:"fim"`
	Risks        json.RawMessage `json:"riscos"`
	Instructions json.RawMessage `json:"instrucoes"`
	Codes        string          `json:"geocodes"`
	Closed       bool            `json:"encerrado"`
}

// Active fetches the alerts of today and of the next days.
func (c Client) Active(ctx context.Context) (application.Reading, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return application.Reading{}, fmt.Errorf("INMET request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; weather-alert-reader/1.0)")
	response, err := c.HTTP.Do(request)
	if err != nil {
		return application.Reading{}, fmt.Errorf("INMET request: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return application.Reading{}, fmt.Errorf("%w: status %d", ErrSource, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil {
		return application.Reading{}, fmt.Errorf("INMET body: %w", err)
	}
	if len(body) > maxBody {
		return application.Reading{}, fmt.Errorf("%w: body too large", ErrSource)
	}
	return Parse(body)
}

// Parse reads the published document. An alert that does not follow the
// profile is left out and counted; a closed one is normal and is not counted.
// A document without the two lists, or in which more alerts are unreadable than
// readable, is refused: INMET changed its profile (B-BR-ROAD-09).
func Parse(body []byte) (application.Reading, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(body, &document); err != nil {
		return application.Reading{}, fmt.Errorf("%w: %w", ErrSource, err)
	}
	var published []json.RawMessage
	for _, key := range []string{"hoje", "futuro"} {
		raw, ok := document[key]
		if !ok {
			return application.Reading{}, fmt.Errorf("%w: lists missing", ErrSource)
		}
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			return application.Reading{}, fmt.Errorf("%w: %w", ErrSource, err)
		}
		published = append(published, list...)
	}
	alerts := make([]application.Alert, 0, len(published))
	seen := map[int64]bool{}
	readable, unreadable := 0, 0
	for _, raw := range published {
		var wire wireAlert
		err := json.Unmarshal(raw, &wire)
		if err == nil && wire.Closed {
			continue
		}
		alert, ok := wire.alert()
		if err != nil || !ok {
			unreadable++
			continue
		}
		readable++
		if seen[wire.ID] || len(alerts) >= maxAlerts {
			continue
		}
		seen[wire.ID] = true
		alerts = append(alerts, alert)
	}
	if unreadable > readable {
		return application.Reading{}, fmt.Errorf("%w: %d of %d alerts unreadable", ErrSource, unreadable, unreadable+readable)
	}
	return application.Reading{Alerts: alerts, Unreadable: unreadable}, nil
}

func (w wireAlert) alert() (application.Alert, bool) {
	severity, ok := map[string]string{
		"Perigo Potencial": "POTENTIAL_DANGER",
		"Perigo":           "DANGER",
		"Grande Perigo":    "GREAT_DANGER",
	}[strings.TrimSpace(w.Severity)]
	start, startErr := time.ParseInLocation("2006-01-02 15:04", w.Start, brasilia)
	end, endErr := time.ParseInLocation("2006-01-02 15:04", w.End, brasilia)
	event := strings.TrimSpace(w.Description)
	if !ok || startErr != nil || endErr != nil || !end.After(start) || event == "" || len(event) > 200 || w.ID <= 0 {
		return application.Alert{}, false
	}
	alert := application.Alert{
		ID: strconv.FormatInt(w.ID, 10), Event: event, Severity: severity, StartsAt: start, EndsAt: end,
		Risks: texts(w.Risks), Instructions: texts(w.Instructions),
		SourceURL: "https://avisos.inmet.gov.br/" + strconv.FormatInt(w.ID, 10),
	}
	for _, code := range strings.Split(w.Codes, ",") {
		if code = strings.TrimSpace(code); len(code) == 7 && strings.Trim(code, "0123456789") == "" {
			alert.Municipalities = append(alert.Municipalities, code)
		}
	}
	return alert, len(alert.Municipalities) > 0
}

// texts reads a JSON list or the same list printed by Python inside a string.
func texts(raw json.RawMessage) []string {
	var list []string
	if json.Unmarshal(raw, &list) != nil {
		var printed string
		if json.Unmarshal(raw, &printed) != nil {
			return []string{}
		}
		list = pythonList(printed)
	}
	clean := make([]string, 0, len(list))
	for _, text := range list {
		if text = strings.TrimSpace(text); text != "" && len(text) <= 2_000 && len(clean) < 20 {
			clean = append(clean, text)
		}
	}
	return clean
}

func pythonList(printed string) []string {
	var list []string
	var item strings.Builder
	var quote rune
	escaped := false
	for _, char := range printed {
		switch {
		case quote == 0:
			if char == '\'' || char == '"' {
				quote = char
				item.Reset()
			}
		case escaped:
			if char != 'n' && char != 't' {
				item.WriteRune(char)
			} else {
				item.WriteRune(' ')
			}
			escaped = false
		case char == '\\':
			escaped = true
		case char == quote:
			list = append(list, item.String())
			quote = 0
		default:
			item.WriteRune(char)
		}
	}
	return list
}
