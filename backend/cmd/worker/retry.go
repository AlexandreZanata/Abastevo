package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// verifyEvidenceWaits spreads the five attempts of a photo over an hour. The
// storage is one pod, and the session is gone 22 hours after the upload. After
// a failed upload the evidence sweep first has to prove that no copy exists.
var verifyEvidenceWaits = []time.Duration{time.Minute, 4 * time.Minute, 15 * time.Minute, 40 * time.Minute}

// officialImportWaits cover almost seven hours without the ANP source.
var officialImportWaits = []time.Duration{
	time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 3 * time.Hour,
}

const (
	officialImportAttempts = 8
	// officialImportLives bounds how often a file that cannot be imported
	// becomes a new dead job, and a new alert, while discovery still finds it.
	officialImportLives = 3
)

// spacedHandler gives a handler its own waits between attempts. The last wait
// repeats when a job has more attempts than waits.
type spacedHandler struct {
	jobs.Handler
	waits []time.Duration
}

func spaced(handler jobs.Handler, waits []time.Duration) jobs.Handler {
	return spacedHandler{Handler: handler, waits: waits}
}

func (s spacedHandler) RetryDelay(attempts int32) time.Duration {
	return s.waits[min(max(int(attempts)-1, 0), len(s.waits)-1)]
}

// enqueueOfficialImport queues one import per file content. A dead import
// would keep its key forever and the week would never arrive, so a later
// discovery of the same content queues it again under a new key. It cannot
// repeat within a day: a life takes hours to end.
func enqueueOfficialImport(db platform.DBTX) func(context.Context, officialjobs.ImportPayload, string) error {
	return func(ctx context.Context, payload officialjobs.ImportPayload, dedupe string) error {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		key := dedupe
		for life := 1; ; life++ {
			queued, err := jobs.Enqueue(ctx, db, "anp-import", encoded, key, officialImportAttempts, time.Time{})
			if err != nil || queued.Status != "dead" || life == officialImportLives {
				return err
			}
			key = fmt.Sprintf("%s:life-%d", dedupe, life+1)
		}
	}
}
