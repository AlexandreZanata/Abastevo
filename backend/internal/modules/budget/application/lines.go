// Package application owns administrative budget lines. The authorization
// target is always the organization, including lines filtered by dimension.
package application

import (
	"context"
	"errors"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/budget/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
)

var ErrUnavailable = errors.New("budget: unavailable")
var ErrExceeded = errors.New("budget: insufficient capacity")

func Policy(create bool) access.Policy {
	p := access.Policy{Permission: "budg.budget.manage", Capability: "organizations", Effect: access.Read}
	if create {
		p.Effect, p.Fresh = access.ConfigurationWrite, true
	}
	return p
}

type Input struct {
	PeriodStart string          `json:"period_start"`
	PeriodEnd   string          `json:"period_end"`
	Dimension   d.DimensionKind `json:"dimension"`
	TargetID    string          `json:"target_id,omitempty"`
	Category    string          `json:"category,omitempty"`
	Limit       string          `json:"limit_centavos"`
}

func (v Input) Validate(scope kernel.OrgScope, id string) (d.Line, error) {
	ref, err := d.NewLineRef(scope, id)
	if err != nil {
		return d.Line{}, err
	}
	var target *d.Target
	if v.TargetID != "" {
		t, err := d.NewTarget(scope, v.Dimension, v.TargetID)
		if err != nil {
			return d.Line{}, err
		}
		target = &t
	}
	var filter *string
	switch v.Category {
	case "":
	case "FUEL", "TOLL", "PARKING", "MAINTENANCE", "LEASE", "INSURANCE", "FINE", "OTHER":
		filter = &v.Category
	default:
		return d.Line{}, d.ErrInvalid
	}
	dim, err := d.NewDimension(scope, v.Dimension, target, filter)
	if err != nil {
		return d.Line{}, err
	}
	return d.NewLine(scope, d.LineInput{Reference: ref, Start: v.PeriodStart, End: v.PeriodEnd, Dimension: dim, Limit: &v.Limit})
}

type Line struct {
	Input
	ID            string `json:"line_id"`
	Consumed      string `json:"consumed_centavos"`
	Pending       string `json:"pending_centavos"`
	Held          string `json:"held_centavos"`
	Available     string `json:"available_centavos"`
	OverCommitted bool   `json:"over_committed"`
	// Exceptions counts the approvals that passed this line (B-BR-EMP-793).
	Exceptions int64 `json:"exception_count"`
}

type Service interface {
	Create(context.Context, kernel.OrgScope, org.CompanyActor, string, string, Input) (bool, error)
	List(context.Context, kernel.OrgScope, org.CompanyActor, string, string, int) ([]Line, string, error)
}
