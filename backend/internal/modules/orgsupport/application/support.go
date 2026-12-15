// Package application defines the company and platform support boundaries.
package application

import (
	"context"
	"errors"
	"time"

	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsupport/domain"
)

var ErrUnavailable = errors.New("support: unavailable")

func Policy(write bool) access.Policy {
	p := access.Policy{Permission: "back.support.approve", Capability: "organizations", Effect: access.Read}
	if write {
		p.Fresh = true
		p.Effect = access.ConfigurationWrite
	}
	return p
}

type Input struct {
	RequestID string     `json:"request_id"`
	Decision  d.Decision `json:"decision"`
	BatchID   string     `json:"batch_id,omitempty"`
}
type Session struct {
	RequestID string    `json:"request_id"`
	Revision  int64     `json:"revision"`
	State     d.State   `json:"state"`
	ExpiresAt time.Time `json:"expires_at"`
	BatchID   string    `json:"batch_id,omitempty"`
	Views     int64     `json:"views"`
}
type Batch struct {
	ID          string    `json:"batch_id"`
	Total       int64     `json:"total"`
	Unmatched   int64     `json:"unmatched"`
	ConfirmedAt time.Time `json:"confirmed_at"`
}
type Service interface {
	List(context.Context, kernel.OrgScope, org.CompanyActor, string) ([]Session, []Batch, error)
	Decide(context.Context, kernel.OrgScope, org.CompanyActor, string, string, int64, Input) (bool, error)
}

const RequestAction = "admin.support.request"
const ViewAction = "admin.support.view"
const Reason = "CARD_IMPORT_EXCEPTIONS"

type OperatorInput struct {
	Schema    int    `json:"schema_version"`
	Revision  int64  `json:"revision"`
	RequestID string `json:"request_id,omitempty"`
	Category  string `json:"category"`
	Minutes   int    `json:"duration_minutes"`
	Reason    string `json:"reason"`
}
type Operator interface {
	Inspect(context.Context, kernel.OrgScope, admin.Mutation, OperatorInput) (admin.MutationResult, error)
}
