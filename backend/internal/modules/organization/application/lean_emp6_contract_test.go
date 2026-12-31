package application_test

import (
	"context"
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// createdCompanies keeps the declaration of each company that reached the repository.
type createdCompanies struct {
	app.OnboardingRepository
	modes []string
}

func (r *createdCompanies) CreateOrganization(_ context.Context, _ app.CreationActor, plan app.Genesis,
	command d.Creation) (app.CreationResult, bool, error) {
	r.modes = append(r.modes, command.Terms().Mode())
	return app.CreationResult{OrgID: plan.Scope.OrgID()}, false, nil
}

// The model is contracts/lean/Abastevo/Rules/Emp6Pilot.lean.
func TestLeanEmp6PilotCreation(t *testing.T) {
	type in struct {
		Enabled, Public, Accepted bool
		Version, Digest           string
	}
	versions := map[string]string{"SYNTHETIC": d.SyntheticTermsVersion, "PILOT": d.PilotTermsVersion,
		"UNKNOWN": "another-version"}
	digests := map[string]string{"SYNTHETIC": d.SyntheticTermsDigest, "PILOT": d.PilotTermsDigest, "UNKNOWN": ""}
	actor := app.CreationActor{AccountID: "7b0e2a54-0000-4000-8000-000000000001",
		SessionID: "7b0e2a54-0000-4000-8000-000000000002"}
	leancontract.Replay(t, "emp6/pilot-creation", func(c in) string {
		repository := &createdCompanies{}
		command, err := d.NewCreation(d.CreationInput{OperationID: "7b0e2a54-0000-4000-8000-000000000003",
			UnitName: "Main",
			Profile:  d.Profile{Name: "Synthetic company", TimeZone: "UTC", Kinds: []d.Kind{d.Other}},
			Terms:    d.TermsAcceptance{Version: versions[c.Version], Digest: digests[c.Digest], Accepted: c.Accepted}})
		if err == nil {
			service := app.Onboarding{Enabled: c.Enabled, PilotOnly: c.Public, Repository: repository,
				NewID: jobs.NewUUIDv4}
			_, _, err = service.Create(t.Context(), actor, command)
		}
		if (err == nil) != (len(repository.modes) == 1) {
			t.Errorf("%+v: %v but created %v", c, err, repository.modes)
		}
		switch {
		case err == nil:
			return repository.modes[0]
		case errors.Is(err, d.ErrTerms):
			return "TERMS"
		case errors.Is(err, app.ErrSurfaceDisabled):
			return "DISABLED"
		}
		return err.Error()
	})
}
