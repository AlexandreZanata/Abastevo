//go:build integration

package adapters

import (
	"context"
	"testing"
)

// The validation of a photo outlives its bytes and ends with its owner.
func TestCommunityEvidenceStaysValidatedUntilItsOwnerIsErased(t *testing.T) {
	s, pool := freshStore(t)
	ctx := context.Background()
	obj := readyFixture(t, s, "e0000000-0000-4000-8000-000000000001", "upl-1")
	if _, err := pool.Exec(ctx, `UPDATE evidence_objects SET final_deleted_at=now() WHERE id=$1`, obj.ID); err != nil {
		t.Fatal(err)
	}
	view, err := s.ForCommunity(ctx, obj.ID)
	if err != nil || !view.Found || view.Ready || !view.Validated {
		t.Fatalf("after retention = %+v, %v", view, err)
	}
	if _, _, err := s.EraseContributor(ctx, "tok-c1", func(context.Context, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if view, err = s.ForCommunity(ctx, obj.ID); err != nil || !view.Found || view.Ready || view.Validated {
		t.Fatalf("after erasure = %+v, %v", view, err)
	}
}
