package adapters

import (
	"fmt"
	"testing"
	"time"
)

func TestTokenBucketAdmitsNewCallersWhenEverySlotIsActive(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	b := NewTokenBucket(64, func() time.Time { return now })
	for i := range 65 {
		if !b.Allow(fmt.Sprint("caller-", i), 60, 1).Allowed {
			t.Fatalf("caller %d was locked out by a full table", i)
		}
	}
	if len(b.buckets) > 64 {
		t.Fatalf("buckets=%d", len(b.buckets))
	}
	if b.Allow("caller-64", 60, 1).Allowed {
		t.Fatal("a spent caller got a second token")
	}
}
