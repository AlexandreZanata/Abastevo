package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// VerifySweep auto-verifies one bounded batch of pending suggestions, the ones
// that waited longest since their last look. One that fails stops no other:
// exact official matches approve and link; everything else stays
// pending for authorized review (never auto-rejection). Pins record as
// unknown-quality revisions with the decision; projection stays
// official-only.
type VerifySweep struct {
	Store       application.VerifyStore
	Official    func(ctx context.Context, cnpj string) (application.OfficialStation, error)
	Resolve     func(ctx context.Context, cnpj string, official application.OfficialStation) (stationID string, err error)
	NewID       func() (string, error)
	Batch       int
	AccountLive func(ctx context.Context, accountID string) (bool, error)
}

// Kind implements jobs.Handler.
func (VerifySweep) Kind() string { return "suggestion-verify" }

// Version implements jobs.Handler.
func (VerifySweep) Version() int { return 1 }

// Handle implements jobs.Handler.
func (v VerifySweep) Handle(ctx context.Context, job jobs.Job) error {
	var envelope struct {
		Version int `json:"version"`
		Batch   int `json:"batch"`
	}
	if err := json.Unmarshal(job.Payload, &envelope); err != nil {
		return fmt.Errorf("verify: bad payload: %w", err)
	}
	if envelope.Version != 1 {
		return fmt.Errorf("verify: unsupported payload version %d", envelope.Version)
	}
	batch := v.Batch
	if envelope.Batch > 0 {
		batch = envelope.Batch
	}
	if batch <= 0 {
		batch = 25
	}
	pending, err := v.Store.TakePending(ctx, batch)
	if err != nil {
		return err
	}
	ports := application.VerifyPorts{
		Store: v.Store, Official: v.Official, Resolve: v.Resolve, NewID: v.NewID,
		AccountLive: v.AccountLive,
	}
	if ports.NewID == nil {
		return errors.New("verify: id generator required")
	}
	var failed error
	for _, row := range pending {
		_, err := application.AutoVerify(ctx, ports, row.ID)
		if ctx.Err() != nil {
			return err
		}
		// Who suggested it or a reviewer closed it meanwhile.
		if err != nil && !errors.Is(err, application.ErrVerifyClosed) {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}
