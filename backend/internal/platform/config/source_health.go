package config

// The daily check of the sources (docs/operations/source-health.md). The worker
// writes the checks, and the alert evaluator tells about them: each has a switch of
// its own, so the checks can be read for a while before anybody is called.
const (
	keySourceHealthEnabled = "ANPFUEL_SOURCE_HEALTH_ENABLED"
	keySourceAlertsEnabled = "ANPFUEL_SOURCE_ALERTS_ENABLED"
)
