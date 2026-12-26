package main

import (
	"context"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage/storagetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// B-BR-M07: the replay after a restore must not record a removal that the
// storage did not prove.
func TestReplayCountsOnlyAProvenRemoval(t *testing.T) {
	for name, tc := range map[string]struct {
		bucket *storagetest.Bucket
		name   string
		proven bool
	}{
		"gone":                         {bucket: &storagetest.Bucket{}, name: storagetest.Name, proven: true},
		"the service will not tell":    {bucket: &storagetest.Bucket{HidesAbsence: true}, name: storagetest.Name},
		"an older version stays":       {bucket: &storagetest.Bucket{Versioned: true}, name: storagetest.Name},
		"a bucket that does not exist": {bucket: &storagetest.Bucket{}, name: "mistyped-photos"},
	} {
		bucket := tc.bucket.Start(t)
		bucket.Store("f/photo", "synthetic")
		remove := removeFrom(&config.R2Config{Endpoint: bucket.URL, Bucket: tc.name, Region: storagetest.Region,
			AccessKeyID: storagetest.AccessKey, SecretAccessKey: storagetest.SecretKey})
		if err := remove(context.Background(), "f/photo", "f/"); (err == nil) != tc.proven {
			t.Errorf("%s: %v", name, err)
		}
	}
}
