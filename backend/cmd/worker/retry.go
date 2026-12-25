package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
	officialadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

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
// repeat within a day: a life takes hours to end. After the last one only a
// release that brings a new reader queues it again. ended says that the import of
// this content had already finished, so nothing was queued.
func enqueueOfficialImport(db *pgxpool.Pool) func(context.Context, officialjobs.ImportPayload, string) (ended bool, err error) {
	importer := officialadapters.NewImporter(db)
	return func(ctx context.Context, payload officialjobs.ImportPayload, dedupe string) (bool, error) {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return false, err
		}
		status, err := enqueueImportLife(ctx, db, encoded, dedupe)
		if err != nil || status != "dead" && status != "done" {
			return false, err
		}
		again, err := officialjobs.ReadAgain(ctx, importer, payload, dedupe)
		if err != nil {
			return false, err
		}
		if again != "" {
			status, err = enqueueImportLife(ctx, db, encoded, again)
		}
		return status == "done", err
	}
}

// enqueueImportLife returns the state of the job that is there, or was added.
func enqueueImportLife(ctx context.Context, db platform.DBTX, payload []byte, dedupe string) (status string, err error) {
	key := dedupe
	for life := 1; ; life++ {
		queued, err := jobs.Enqueue(ctx, db, "anp-import", payload, key, officialImportAttempts, time.Time{})
		if err != nil || queued.Status != "dead" || life == officialImportLives {
			return queued.Status, err
		}
		key = fmt.Sprintf("%s:life-%d", dedupe, life+1)
	}
}
