package application

import (
	"fmt"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanAt is a minute of the models: they count from this instant.
func leanAt(minute int64) time.Time {
	return time.Date(2026, 11, 14, 8, 0, 0, 0, time.UTC).Add(time.Duration(minute) * time.Minute)
}

func leanID(kind, n int) string { return fmt.Sprintf("ad000000-0000-4000-%04d-%012d", 8000+kind, n) }

func TestLeanContractAssetCommand(t *testing.T) {
	type in struct {
		Command  fleet.LifecycleCommand
		Reason   string
		Disposal fleet.DisposalKind
		Instant  bool
	}
	leancontract.Replay(t, "money/asset-command", func(c in) bool {
		v := AssetLifecycleInput{Command: c.Command, OperationID: leanID(1, 1), AssetID: leanID(2, 1), ExpectedRevision: 1,
			Reason: c.Reason, DisposalKind: c.Disposal}
		if c.Instant {
			v.At = leanAt(0)
		}
		_, err := NewAssetLifecycle(v)
		return err == nil
	})
}

func TestLeanContractTenurePage(t *testing.T) {
	type in struct {
		Limit        int
		Before, Next int64
		Tenures      []struct {
			Number int64
			Tenure struct {
				Kind                  fleet.TenureKind
				Supplier              int
				Contract, ExpectedEnd bool
			}
			From int64
			To   *int64
		}
	}
	leancontract.Replay(t, "money/tenure-page", func(c in) bool {
		page := TenurePage{At: leanAt(0), Next: c.Next}
		for i, row := range c.Tenures {
			v := TenureView{ID: leanID(1, i+1), Sequence: row.Number, Tenure: fleet.Tenure{Kind: row.Tenure.Kind},
				StartsAt: leanAt(row.From), RecordedAt: leanAt(row.From)}
			if row.Tenure.Supplier != 0 {
				v.Tenure.SupplierID, v.SupplierName = leanID(2, row.Tenure.Supplier), "Supplier"
			}
			if row.Tenure.Contract {
				v.Tenure.ContractReference = "Contract 1"
			}
			if row.Tenure.ExpectedEnd {
				v.Tenure.ExpectedEnd = "2027-11-14"
			}
			if row.To != nil {
				end := leanAt(*row.To)
				v.EndsAt = &end
			}
			page.Tenures = append(page.Tenures, v)
		}
		return validTenurePage(page, TransferFilter{Before: c.Before, Limit: c.Limit})
	})
}
