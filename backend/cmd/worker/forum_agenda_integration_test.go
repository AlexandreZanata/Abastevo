//go:build integration

package main

import (
	"testing"

	enterprisejobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/adapters/jobs"
)

func TestSiteRefreshAsksOncePerRevisionAndWaitsForARunningBuild(t *testing.T) {
	pool := freshNativeWorkerDB(t)
	ask := siteRefresh(pool)
	count := func() (jobs int) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM job_queue WHERE kind = $1", enterprisejobs.ReconcileKind).Scan(&jobs); err != nil {
			t.Fatal(err)
		}
		return jobs
	}
	set := func(status string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), "UPDATE job_queue SET status = $1", status); err != nil {
			t.Fatal(err)
		}
	}
	if asked, err := ask(t.Context(), 5); err != nil || !asked || count() != 1 {
		t.Fatalf("first change: %v %v, %d jobs", asked, err, count())
	}
	if asked, err := ask(t.Context(), 6); err != nil || asked || count() != 1 {
		t.Fatalf("a check still waits: %v %v, %d jobs", asked, err, count())
	}
	set("done")
	if asked, err := ask(t.Context(), 5); err != nil || !asked || count() != 1 {
		t.Fatalf("a restarted worker asks again: %v %v, %d jobs", asked, err, count())
	}
	if asked, err := ask(t.Context(), 6); err != nil || !asked || count() != 2 {
		t.Fatalf("next change: %v %v, %d jobs", asked, err, count())
	}
}
