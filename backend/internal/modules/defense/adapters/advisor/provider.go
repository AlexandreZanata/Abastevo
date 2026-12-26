// Package advisor asks an AI provider what an incident probably is
// (B-BR-DEF-12, -13). The provider is replaceable: its address, model, format,
// prices and ceilings are configuration.
package advisor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"time"
)

// Formats of a request. Each names a public API shape, not a company.
const (
	FormatDecisions = "decisions" // chooses among given options and writes nothing
	FormatOpenAI    = "openai"    // chat completions with a JSON schema
	FormatAnthropic = "anthropic" // messages with a JSON schema
)

const (
	maxProviders     = 4
	defaultTimeout   = 20 * time.Second
	maxTimeout       = 60 * time.Second
	defaultMaxOutput = 1500
	hardMaxOutput    = 8000
	// A ceiling above these is a mistake in the configuration.
	hardDailyUSD   = 5
	hardMonthlyUSD = 50
	hardDailyCalls = 500
)

// Provider is one configured service. Key stays out of every text form.
type Provider struct {
	Name            string
	Format          string
	URL             string
	Model           string
	Timeout         time.Duration
	InputUSD        float64 // price of a million input tokens
	OutputUSD       float64
	MaxOutputTokens int
	DailyUSD        float64
	MonthlyUSD      float64
	DailyCalls      int
	key             string
}

// String hides the key from every log and error.
func (p Provider) String() string { return "advisor " + p.Name }

// GoString hides the key from %#v too.
func (p Provider) GoString() string { return p.String() }

type providerJSON struct {
	Name            string  `json:"name"`
	Format          string  `json:"format"`
	URL             string  `json:"url"`
	Model           string  `json:"model"`
	KeyEnv          string  `json:"key_env"`
	TimeoutSeconds  int     `json:"timeout_seconds"`
	InputUSD        float64 `json:"input_usd_per_million"`
	OutputUSD       float64 `json:"output_usd_per_million"`
	MaxOutputTokens int     `json:"max_output_tokens"`
	DailyUSD        float64 `json:"daily_usd"`
	MonthlyUSD      float64 `json:"monthly_usd"`
	DailyCalls      int     `json:"daily_calls"`
}

var (
	validName   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	validModel  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,99}$`)
	validKeyEnv = regexp.MustCompile(`^ANPFUEL_DEFENSE_AI_KEY(_[A-Z0-9]{1,24})?$`)
)

// ParseProviders reads the list in the order of use. An entry whose key is
// missing is an error, so a typing mistake is seen and not skipped. getenv
// reads only the variables reserved for these keys.
func ParseProviders(raw string, getenv func(string) (string, bool)) ([]Provider, error) {
	if raw == "" {
		return nil, nil
	}
	var entries []providerJSON
	if err := strict([]byte(raw), &entries); err != nil {
		return nil, errors.New("advisor: the provider list is not the expected JSON")
	}
	if len(entries) > maxProviders {
		return nil, fmt.Errorf("advisor: at most %d providers", maxProviders)
	}
	names := map[string]bool{}
	var out []Provider
	for i, entry := range entries {
		p, err := entry.provider(getenv)
		if err != nil {
			return nil, fmt.Errorf("advisor: provider %d: %w", i+1, err)
		}
		if names[p.Name] {
			return nil, fmt.Errorf("advisor: provider %d repeats a name", i+1)
		}
		names[p.Name] = true
		out = append(out, p)
	}
	return out, nil
}

func (e providerJSON) provider(getenv func(string) (string, bool)) (Provider, error) {
	p := Provider{
		Name: e.Name, Format: e.Format, URL: e.URL, Model: e.Model, Timeout: time.Duration(e.TimeoutSeconds) * time.Second,
		InputUSD: e.InputUSD, OutputUSD: e.OutputUSD, MaxOutputTokens: e.MaxOutputTokens, DailyUSD: e.DailyUSD, MonthlyUSD: e.MonthlyUSD,
		DailyCalls: e.DailyCalls,
	}
	if p.Timeout == 0 {
		p.Timeout = defaultTimeout
	}
	if p.MaxOutputTokens == 0 {
		p.MaxOutputTokens = defaultMaxOutput
	}
	switch {
	case !validName.MatchString(p.Name):
		return p, errors.New("name must be lower case letters, digits and hyphens")
	case p.Format != FormatDecisions && p.Format != FormatOpenAI && p.Format != FormatAnthropic:
		return p, errors.New("format must be decisions, openai or anthropic")
	case !validModel.MatchString(p.Model):
		return p, errors.New("model is not a model name")
	case p.Timeout < time.Second || p.Timeout > maxTimeout:
		return p, errors.New("timeout_seconds must be 1 to 60")
	case p.MaxOutputTokens < 16 || p.MaxOutputTokens > hardMaxOutput:
		return p, fmt.Errorf("max_output_tokens must be 16 to %d", hardMaxOutput)
	// A free model still needs a price here: the ceiling counts with it.
	case !(p.InputUSD > 0) || p.InputUSD > 100 || !(p.OutputUSD >= 0) || p.OutputUSD > 500 || p.Format != FormatDecisions && p.OutputUSD == 0:
		return p, errors.New("prices of a million tokens are missing or absurd")
	case !(p.DailyUSD > 0) || p.DailyUSD > hardDailyUSD || !(p.MonthlyUSD >= p.DailyUSD) || p.MonthlyUSD > hardMonthlyUSD:
		return p, fmt.Errorf("daily_usd and monthly_usd must be positive, at most %d and %d", hardDailyUSD, hardMonthlyUSD)
	case p.DailyCalls < 1 || p.DailyCalls > hardDailyCalls:
		return p, fmt.Errorf("daily_calls must be 1 to %d", hardDailyCalls)
	case !validKeyEnv.MatchString(e.KeyEnv):
		return p, errors.New("key_env must be ANPFUEL_DEFENSE_AI_KEY or ANPFUEL_DEFENSE_AI_KEY_<NAME>")
	}
	if err := validURL(p.URL); err != nil {
		return p, err
	}
	key, _ := getenv(e.KeyEnv)
	if len(key) < 8 || len(key) > 512 || !printable(key) {
		return p, fmt.Errorf("the variable %s has no usable key", e.KeyEnv)
	}
	p.key = key
	return p, nil
}

// validURL accepts TLS only. Plain HTTP exists for a provider on this same
// machine, which is also how the tests run.
func validURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("url must be a plain https address")
	}
	if u.Scheme == "https" {
		return nil
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); u.Scheme == "http" && (err == nil && ip.IsLoopback()) {
		return nil
	}
	return errors.New("url must be a plain https address")
}

func printable(s string) bool {
	for _, c := range []byte(s) {
		if c <= ' ' || c > '~' {
			return false
		}
	}
	return true
}

// strict decodes exactly one JSON value without unknown fields.
func strict(raw []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing data")
	}
	return nil
}

func isTimeout(err error) bool {
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}
