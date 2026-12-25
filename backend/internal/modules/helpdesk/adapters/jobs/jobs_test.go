package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	platform "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

type processed struct {
	ids     []string
	bounded bool
}

func (p *processed) Process(ctx context.Context, fileID string) error {
	p.ids = append(p.ids, fileID)
	_, p.bounded = ctx.Deadline()
	return nil
}

func TestOnlyAWellFormedJobReachesProcessing(t *testing.T) {
	const id = "5b0f4c1e-6a0c-4f0e-9a3e-1f2d3c4b5a60"
	for _, payload := range []string{``, `{}`, `{"version":1}`, `{"version":2,"file_id":"` + id + `"}`, `{"version":1,"file_id":"../x"}`} {
		seen := &processed{}
		err := Process{Processor: seen}.Handle(t.Context(), platform.Job{Payload: []byte(payload)})
		if !errors.Is(err, application.ErrInvalid) || len(seen.ids) != 0 {
			t.Errorf("%q: %v, %v", payload, err, seen.ids)
		}
	}
	seen := &processed{}
	if err := (Process{Processor: seen}).Handle(t.Context(), platform.Job{Payload: []byte(`{"version":1,"file_id":"` + id + `"}`)}); err != nil {
		t.Fatal(err)
	}
	if len(seen.ids) != 1 || seen.ids[0] != id || !seen.bounded {
		t.Errorf("processed %+v", seen)
	}
}

func TestAFailedFileWaitsLongerEachTime(t *testing.T) {
	var last time.Duration
	for attempt := range int32(4) {
		next := Process{}.RetryDelay(attempt + 1)
		if next <= last {
			t.Errorf("attempt %d waits %v after %v", attempt+1, next, last)
		}
		last = next
	}
	if again := (Process{}).RetryDelay(100); again != last {
		t.Errorf("past the last step: %v", again)
	}
	if first := (Process{}).RetryDelay(0); first <= 0 {
		t.Errorf("no attempt yet: %v", first)
	}
}
