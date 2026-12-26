package config

import (
	"strings"
	"unicode"
)

// The active defence (docs/security/active-defense.md). Every variable has the
// same value on both servers. The keys of the AI providers are not here: the
// worker alone reads them.
const (
	keyDefenseMode        = "ANPFUEL_DEFENSE_MODE"
	keyDefensePolicy      = "ANPFUEL_DEFENSE_POLICY"
	keyDefenseExempt      = "ANPFUEL_DEFENSE_EXEMPT"
	keyDefenseAIProviders = "ANPFUEL_DEFENSE_AI_PROVIDERS"
	keyMonitoringWebhook  = "ANPFUEL_MONITORING_WEBHOOK"
)

// Defense is the configuration of the active defence, still unparsed: a wrong
// mode or policy leaves the defence off and never stops the service
// (B-BR-DEF-10).
type Defense struct {
	// Mode is the highest mode allowed: off, observe, suggest or act.
	Mode        string
	Policy      string
	Exempt      []string
	AIProviders string
	// Webhook is the alert route of the monitoring; only the worker has it.
	Webhook string
	// Problem says what was wrong with the mode. It holds no value.
	Problem string
}

func loadDefense(getenv func(string) (string, bool)) Defense {
	read := func(key string) string {
		value, _ := getenv(key)
		return strings.TrimSpace(value)
	}
	d := Defense{Mode: read(keyDefenseMode), Policy: read(keyDefensePolicy), Exempt: strings.FieldsFunc(read(keyDefenseExempt), func(r rune) bool { return r == ',' || unicode.IsSpace(r) }),
		AIProviders: read(keyDefenseAIProviders), Webhook: read(keyMonitoringWebhook)}
	switch d.Mode {
	case "":
		d.Mode = "off"
	case "off", "observe", "suggest", "act":
	default:
		d.Mode, d.Problem = "off", keyDefenseMode+" must be off, observe, suggest or act"
	}
	return d
}
