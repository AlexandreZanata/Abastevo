package application

import (
	"context"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
)

// TenureChangeInput states how one asset is held from an instant on
// (UC-FLEET-03). Expected is the last tenure the person saw, or empty.
type TenureChangeInput struct {
	private
	OperationID, AssetID, Expected string
	Tenure                         fleet.Tenure
	// StartsAt nil means the server instant of the command.
	StartsAt *time.Time
}
type TenureChange struct {
	private
	value TenureChangeInput
}

// NewTenureChange validates the shape; the start against the asset's own
// history and the state of the counterpart are the repository's checks.
func NewTenureChange(v TenureChangeInput) (TenureChange, error) {
	tenure, err := fleet.NewTenure(v.Tenure)
	if err != nil || !canonicalID(v.OperationID) || !canonicalID(v.AssetID) || !optionalID(v.Expected) || !optionalID(tenure.SupplierID) || !exactInstant(v.StartsAt) || v.StartsAt != nil && !tenure.EndsAfter(*v.StartsAt) {
		return TenureChange{}, fleet.ErrInvalid
	}
	v.Tenure, v.StartsAt = tenure, copyInstant(v.StartsAt)
	return TenureChange{value: v}, nil
}
func (c TenureChange) Snapshot() (TenureChangeInput, error) {
	copy, err := NewTenureChange(c.value)
	if err != nil {
		return TenureChangeInput{}, err
	}
	return copy.value, nil
}
func (c TenureChange) Digest(scope kernel.OrgScope) string {
	in, err := c.Snapshot()
	if err != nil || scope.Validate() != nil {
		return ""
	}
	return digest(1, "fleet.asset.tenure.change", scope.OrgID().String(), in.OperationID, in.AssetID, string(in.Tenure.Kind), in.Tenure.SupplierID, in.Tenure.ContractReference, in.Tenure.ExpectedEnd, instantText(in.StartsAt), in.Expected)
}

// TenureView is one period; EndsAt is the start of the next one, or nil.
type TenureView struct {
	private
	ID           string
	Sequence     int64
	Tenure       fleet.Tenure
	SupplierName string
	StartsAt     time.Time
	EndsAt       *time.Time
	RecordedAt   time.Time
}

type TenureResult struct {
	private
	AssetID, TenureID string
	StartsAt          time.Time
}

type TenurePage struct {
	private
	Tenures []TenureView
	At      time.Time
	Next    int64
}

type TenureRepository interface {
	ChangeAssetTenure(context.Context, kernel.OrgScope, FleetActor, string, TenureChange) (TenureResult, bool, error)
	ListAssetTenures(context.Context, kernel.OrgScope, FleetActor, string, string, TransferFilter) (TenurePage, error)
}

// TenureService runs UC-FLEET-03 under fresh fleet.asset.manage covering the
// asset; the history needs fleet.asset.read.
type TenureService struct {
	Enabled    bool
	Repository TenureRepository
}

func (s TenureService) Change(ctx context.Context, scope kernel.OrgScope, actor FleetActor, decision access.Decision, command TenureChange) (TenureResult, bool, error) {
	in, err := command.Snapshot()
	if err != nil {
		return TenureResult{}, false, err
	}
	var v TenureResult
	replayed := false
	err = guardedCall(ctx, s.Enabled, s.Repository, scope, actor, decision, in.AssetID, Policy(true), func() error {
		var err error
		v, replayed, err = s.Repository.ChangeAssetTenure(ctx, scope, actor, decision.Subject().MembershipID(), command)
		return err
	})
	if err != nil {
		return TenureResult{}, false, err
	}
	if v.AssetID != in.AssetID || v.TenureID != in.OperationID || !validInstant(v.StartsAt) {
		return TenureResult{}, false, ErrUnavailable
	}
	return v, replayed, nil
}

func (s TenureService) List(ctx context.Context, scope kernel.OrgScope, actor FleetActor, decision access.Decision, asset string, filter TransferFilter) (TenurePage, error) {
	if !canonicalID(asset) {
		return TenurePage{}, fleet.ErrInvalid
	}
	if err := filter.Validate(); err != nil {
		return TenurePage{}, err
	}
	var page TenurePage
	err := guardedCall(ctx, s.Enabled, s.Repository, scope, actor, decision, asset, Policy(false), func() error {
		var err error
		page, err = s.Repository.ListAssetTenures(ctx, scope, actor, decision.Subject().MembershipID(), asset, filter)
		return err
	})
	if err != nil {
		return TenurePage{}, err
	}
	if !validTenurePage(page, filter) {
		return TenurePage{}, ErrUnavailable
	}
	return page, nil
}

// validTenurePage refuses a page whose periods do not touch: BR-FLEET-012
// has exactly one tenure at any instant.
func validTenurePage(page TenurePage, filter TransferFilter) bool {
	if !validInstant(page.At) || len(page.Tenures) > filter.Limit || page.Next != 0 && len(page.Tenures) != filter.Limit {
		return false
	}
	var after *time.Time
	last := filter.Before
	for i, v := range page.Tenures {
		stored, err := fleet.NewTenure(v.Tenure)
		if err != nil || stored != v.Tenure || !canonicalID(v.ID) || !optionalID(v.Tenure.SupplierID) || (v.Tenure.SupplierID == "") != (v.SupplierName == "") || v.Sequence < 1 || last != 0 && v.Sequence != last-1 ||
			!validInstant(v.StartsAt) || !validInstant(v.RecordedAt) || v.EndsAt != nil && !v.StartsAt.Before(*v.EndsAt) || i > 0 && (v.EndsAt == nil || !v.EndsAt.Equal(*after)) || filter.Before == 0 && i == 0 && v.EndsAt != nil {
			return false
		}
		start := v.StartsAt
		after, last = &start, v.Sequence
	}
	return page.Next == 0 || page.Next == last
}
