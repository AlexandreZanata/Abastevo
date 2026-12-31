package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
)

type CaseQuery struct {
	AlertID, After string
	Before         int64
	Closed         bool
}

func (q CaseQuery) Validate() error {
	if q.AlertID != "" {
		if !canonicalID(q.AlertID) || q.Closed || q.After != "" || q.Before < 0 {
			return ErrMalformed
		}
	} else if q.Before != 0 || (q.After != "" && !canonicalID(q.After)) {
		return ErrMalformed
	}
	return nil
}

type CaseCommand struct {
	OperationID, AlertID string
	Command              domain.CaseAction
}

func (c CaseCommand) Validate() error {
	if !canonicalID(c.OperationID) || !canonicalID(c.AlertID) || c.Command.Revision < 1 {
		return ErrMalformed
	}
	return nil
}

func (c CaseCommand) Hash() string {
	raw, _ := json.Marshal([]any{"tracking.alert.decision.v1", c.AlertID, c.Command})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type CaseEntry struct {
	private
	AlertID, TripID, Kind, Actor, Action, Note string
	State                                      domain.AlertCase
	RecordedAt                                 time.Time
}
type CaseView struct {
	Current    domain.AlertCase
	Entries    []CaseEntry
	NextID     string
	NextBefore int64
	Replayed   bool
}
type CaseRepository interface {
	ReadCases(context.Context, kernel.OrgScope, GeofenceActor, access.Decision, CaseQuery) (CaseView, error)
	ChangeCase(context.Context, kernel.OrgScope, GeofenceActor, access.Decision, CaseCommand) (CaseView, error)
}
