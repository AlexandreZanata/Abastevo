package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/platform"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// importKind names the import of one survey week.
const importKind = "anp-import"

// enqueueLives queues a job once. One that ended dead keeps its key for ever, so
// it is queued again under a new one, a few times.
func enqueueLives(ctx context.Context, db platform.DBTX, kind string, payload []byte, dedupe string, lives int, at time.Time) (jobs.EnqueueResult, error) {
	key := dedupe
	for life := 1; ; life++ {
		queued, err := jobs.Enqueue(ctx, db, kind, payload, key, HistoryTries, at)
		if err != nil || queued.Status != "dead" || life == lives {
			return queued, err
		}
		key = fmt.Sprintf("%s:life-%d", dedupe, life+1)
	}
}

// ReadAgain gives the key under which discovery queues a content whose import
// ended without prices, when only an older reader refused it (B-BR-SOURCE-11).
// Otherwise the key is empty.
func ReadAgain(ctx context.Context, importer *adapters.Importer, payload ImportPayload, dedupe string) (string, error) {
	start, startErr := time.Parse(time.DateOnly, payload.SurveyStart)
	end, endErr := time.Parse(time.DateOnly, payload.SurveyEnd)
	if startErr != nil || endErr != nil || payload.Checksum == "" {
		return "", nil // The import itself refuses such a payload.
	}
	key := odomain.ImportKey{SourceURL: payload.SourceURL, SourceChecksum: payload.Checksum, ParserVersion: ParserVersion}
	if refused, err := importer.RefusedBefore(ctx, key, start, end); err != nil || !refused {
		return "", err
	}
	return dedupe + ":" + ParserVersion, nil
}

// QueueHeldWeek asks for one more reading of a held week. The cause names what
// changed since the refusal, and is part of the key: the same cause queues it once.
// The import that held the week reads it again.
func QueueHeldWeek(ctx context.Context, db platform.DBTX, week adapters.HeldWeek, cause string) (jobs.EnqueueResult, error) {
	content := ":" + week.SourceURL + ":" + week.Checksum + ":" + cause
	if week.Past {
		payload, err := json.Marshal(HistoryImportPayload{Version: 1, SourceURL: week.SourceURL})
		if err != nil {
			return jobs.EnqueueResult{}, err
		}
		return enqueueLives(ctx, db, HistoryImportKind, payload, HistoryImportKind+content, historyLives, time.Time{})
	}
	payload, err := json.Marshal(ImportPayload{
		Version: 1, SourceURL: week.SourceURL, Checksum: week.Checksum,
		SurveyStart: week.Start.Format(time.DateOnly), SurveyEnd: week.End.Format(time.DateOnly),
	})
	if err != nil {
		return jobs.EnqueueResult{}, err
	}
	return enqueueLives(ctx, db, importKind, payload, importKind+content, historyLives, time.Time{})
}

// requeueHeld asks for the later weeks that were held in the comparison with an
// older one. After a real price shock every week is held until the first one is
// published, and then they have to be compared with it (B-BR-SOURCE-12).
func (im Import) requeueHeld(ctx context.Context, published time.Time) error {
	if im.DB == nil {
		return nil
	}
	weeks, err := im.Import.HeldWeeks(ctx, published.AddDate(0, 0, 1))
	if err != nil {
		return err
	}
	for _, week := range weeks {
		if week.NewBase == "" {
			continue
		}
		if _, err := QueueHeldWeek(ctx, im.DB, week, "base-"+week.NewBase); err != nil {
			return err
		}
	}
	return nil
}
