package application

import (
	"context"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
)

// TransferCreateInput moves one asset to a unit and to a cost centre, or to
// none (B-BR-EMP-675). It states the whole destination, so what stays is
// repeated. Expected is the last standing transfer the person saw, or empty.
type TransferCreateInput struct {
	private
	OperationID, AssetID, UnitID, CostCentreID string
	// EffectiveAt nil means the server instant of the command.
	EffectiveAt      *time.Time
	Reason, Expected string
}
type TransferCreate struct {
	private
	value TransferCreateInput
}

func optionalID(id string) bool { return id == "" || canonicalID(id) }

// NewTransferCreate validates the shape; the instant against the asset's own
// history and the destination states are the repository's checks.
func NewTransferCreate(v TransferCreateInput) (TransferCreate, error) {
	if !canonicalID(v.OperationID) || !canonicalID(v.AssetID) || !canonicalID(v.UnitID) || !optionalID(v.CostCentreID) || !optionalID(v.Expected) || !exactInstant(v.EffectiveAt) || !fleet.ValidReason(v.Reason) {
		return TransferCreate{}, fleet.ErrInvalid
	}
	v.EffectiveAt = copyInstant(v.EffectiveAt)
	return TransferCreate{value: v}, nil
}
func (c TransferCreate) Snapshot() (TransferCreateInput, error) {
	copy, err := NewTransferCreate(c.value)
	if err != nil {
		return TransferCreateInput{}, err
	}
	return copy.value, nil
}
func (c TransferCreate) Digest(scope kernel.OrgScope) string {
	in, err := c.Snapshot()
	if err != nil || scope.Validate() != nil {
		return ""
	}
	return digest(1, "fleet.asset.transfer.create", scope.OrgID().String(), in.OperationID, in.AssetID, in.UnitID, in.CostCentreID, instantText(in.EffectiveAt), in.Reason, in.Expected)
}

// TransferCancelInput withdraws the last transfer before its instant.
type TransferCancelInput struct {
	private
	OperationID, AssetID, TransferID, Reason string
}
type TransferCancel struct {
	private
	value TransferCancelInput
}

func NewTransferCancel(v TransferCancelInput) (TransferCancel, error) {
	if !canonicalID(v.OperationID) || !canonicalID(v.AssetID) || !canonicalID(v.TransferID) || v.OperationID == v.TransferID || !validOptionalReason(v.Reason) {
		return TransferCancel{}, fleet.ErrInvalid
	}
	return TransferCancel{value: v}, nil
}
func (c TransferCancel) Snapshot() (TransferCancelInput, error) {
	copy, err := NewTransferCancel(c.value)
	if err != nil {
		return TransferCancelInput{}, err
	}
	return copy.value, nil
}
func (c TransferCancel) Digest(scope kernel.OrgScope) string {
	in, err := c.Snapshot()
	if err != nil || scope.Validate() != nil {
		return ""
	}
	return digest(1, "fleet.asset.transfer.cancel", scope.OrgID().String(), in.OperationID, in.AssetID, in.TransferID, in.Reason)
}

type TransferState string

const (
	TransferScheduled TransferState = "SCHEDULED"
	TransferApplied   TransferState = "APPLIED"
	TransferCancelled TransferState = "CANCELLED"
)

// TransferView is one stored transfer with its state at the page instant.
type TransferView struct {
	private
	ID, UnitID, CostCentreID string
	Sequence                 int64
	EffectiveAt, RecordedAt  time.Time
	Reason                   string
	CancelledAt              *time.Time
	CancelReason             string
}

// StateAt reads the state from the instants alone: a scheduled transfer
// applies when its instant arrives, with no job having to run.
func (v TransferView) StateAt(at time.Time) TransferState {
	switch {
	case v.CancelledAt != nil:
		return TransferCancelled
	case v.EffectiveAt.After(at):
		return TransferScheduled
	}
	return TransferApplied
}

type TransferResult struct {
	private
	AssetID, TransferID string
	EffectiveAt         time.Time
}

// TransferFilter pages from the newest transfer; Before is the sequence of
// the last one returned, or zero for the first page.
type TransferFilter struct {
	private
	Before int64
	Limit  int
}

func (f TransferFilter) Validate() error {
	if f.Before < 0 || f.Limit < 1 || f.Limit > 100 {
		return fleet.ErrInvalid
	}
	return nil
}

type TransferPage struct {
	private
	Transfers []TransferView
	At        time.Time
	Next      int64
}

type TransferRepository interface {
	TransferAsset(context.Context, kernel.OrgScope, FleetActor, string, TransferCreate) (TransferResult, bool, error)
	CancelAssetTransfer(context.Context, kernel.OrgScope, FleetActor, string, TransferCancel) (TransferResult, bool, error)
	ListAssetTransfers(context.Context, kernel.OrgScope, FleetActor, string, string, TransferFilter) (TransferPage, error)
}

// TransferService runs UC-FLEET-04 under fresh fleet.asset.manage covering
// the unit the asset is in now; the destination only has to exist and be
// active. The list needs fleet.asset.read.
type TransferService struct {
	Enabled    bool
	Repository TransferRepository
}

func (s TransferService) write(ctx context.Context, scope kernel.OrgScope, actor FleetActor, decision access.Decision, asset, transfer string, call func(string) (TransferResult, bool, error)) (TransferResult, bool, error) {
	var v TransferResult
	replayed := false
	err := guardedCall(ctx, s.Enabled, s.Repository, scope, actor, decision, asset, Policy(true), func() error {
		var err error
		v, replayed, err = call(decision.Subject().MembershipID())
		return err
	})
	if err != nil {
		return TransferResult{}, false, err
	}
	if v.AssetID != asset || v.TransferID != transfer || !validInstant(v.EffectiveAt) {
		return TransferResult{}, false, ErrUnavailable
	}
	return v, replayed, nil
}

func (s TransferService) Create(ctx context.Context, scope kernel.OrgScope, actor FleetActor, decision access.Decision, command TransferCreate) (TransferResult, bool, error) {
	in, err := command.Snapshot()
	if err != nil {
		return TransferResult{}, false, err
	}
	return s.write(ctx, scope, actor, decision, in.AssetID, in.OperationID, func(member string) (TransferResult, bool, error) {
		return s.Repository.TransferAsset(ctx, scope, actor, member, command)
	})
}

func (s TransferService) Cancel(ctx context.Context, scope kernel.OrgScope, actor FleetActor, decision access.Decision, command TransferCancel) (TransferResult, bool, error) {
	in, err := command.Snapshot()
	if err != nil {
		return TransferResult{}, false, err
	}
	return s.write(ctx, scope, actor, decision, in.AssetID, in.TransferID, func(member string) (TransferResult, bool, error) {
		return s.Repository.CancelAssetTransfer(ctx, scope, actor, member, command)
	})
}

func (s TransferService) List(ctx context.Context, scope kernel.OrgScope, actor FleetActor, decision access.Decision, asset string, filter TransferFilter) (TransferPage, error) {
	if !canonicalID(asset) {
		return TransferPage{}, fleet.ErrInvalid
	}
	if err := filter.Validate(); err != nil {
		return TransferPage{}, err
	}
	var page TransferPage
	err := guardedCall(ctx, s.Enabled, s.Repository, scope, actor, decision, asset, Policy(false), func() error {
		var err error
		page, err = s.Repository.ListAssetTransfers(ctx, scope, actor, decision.Subject().MembershipID(), asset, filter)
		return err
	})
	if err != nil {
		return TransferPage{}, err
	}
	if !validTransferPage(page, filter) {
		return TransferPage{}, ErrUnavailable
	}
	return page, nil
}

func validTransferPage(page TransferPage, filter TransferFilter) bool {
	if !validInstant(page.At) || len(page.Transfers) > filter.Limit || page.Next != 0 && len(page.Transfers) != filter.Limit {
		return false
	}
	last := filter.Before
	for _, v := range page.Transfers {
		if !canonicalID(v.ID) || !canonicalID(v.UnitID) || !optionalID(v.CostCentreID) || v.Sequence < 1 || last != 0 && v.Sequence >= last ||
			!validInstant(v.EffectiveAt) || !validInstant(v.RecordedAt) || !fleet.ValidReason(v.Reason) || !validOptionalReason(v.CancelReason) || v.CancelledAt == nil && v.CancelReason != "" {
			return false
		}
		last = v.Sequence
	}
	return page.Next == 0 || page.Next == last
}
