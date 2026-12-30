package main

import (
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry/alerts"
)

const (
	// evalBudget ends one evaluation before the next one starts.
	evalBudget = 2 * time.Minute
	// sendBudget is what a route that never answers may take of it. The rest
	// is for the checks.
	sendBudget = 80 * time.Second
)

// sendLimit bounds one send, so that a notice of every rule and the one of
// eval_failed fit in sendBudget.
func sendLimit(rules int) time.Duration {
	return min(10*time.Second, sendBudget/time.Duration(rules+1))
}

// alertRoute tells every notice to the log and, when there is one, to the webhook.
func alertRoute(log alerts.Notifier, webhook string, rules int) alerts.Notifier {
	if webhook == "" {
		return log
	}
	return multiNotifier{Notifier: log, extra: alerts.WebhookNotifier{URL: webhook, Timeout: sendLimit(rules)}}
}

// saveLedger keeps the notices of this run for the next one. A run whose
// notices all failed has nothing to keep, and it leaves the file alone: the
// host check reads its age, and that is how a broken route is noticed.
func saveLedger(ledger *alerts.Ledger, path string, delivered []alerts.Alert, evalErr error) error {
	var undelivered *alerts.DeliveryError
	if len(delivered) == 0 && errors.As(evalErr, &undelivered) {
		return nil
	}
	return ledger.Save(path)
}
