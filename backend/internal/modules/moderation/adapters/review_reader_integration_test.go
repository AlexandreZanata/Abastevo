//go:build integration

package adapters

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

const reviewTarget = "b0000000-0000-4000-8000-00000000000"

func TestCaseInReviewCountsOnlyTriagedUnresolvedCases(t *testing.T) {
	s, pool := freshStore(t)
	ctx := context.Background()
	for i, row := range []struct{ target, status string }{
		{"OBSERVATION", "IN_REVIEW"}, {"EVIDENCE", "IN_REVIEW"}, {"OBSERVATION", "OPEN"},
		{"OBSERVATION", "RESOLVED"}, {"OBSERVATION", "REJECTED"}, {"CONTRIBUTION", "IN_REVIEW"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,policy_version)
			VALUES($1,$2,$3,$4,'P2','fixture','moderation-v1')`,
			fmt.Sprintf("c0000000-0000-4000-8000-00000000000%d", i), row.target, fmt.Sprintf("%s%d", reviewTarget, i), row.status); err != nil {
			t.Fatal(err)
		}
	}
	id := func(i int) []string { return []string{fmt.Sprintf("%s%d", reviewTarget, i)} }
	for _, tc := range []struct {
		name                   string
		observations, evidence []string
		want                   bool
	}{
		{name: "observation in review", observations: id(0), want: true},
		{name: "photo in review", evidence: id(1), want: true},
		{name: "one of several", observations: append(id(2), id(0)...), want: true},
		{name: "report only", observations: id(2)},
		{name: "resolved", observations: id(3)},
		{name: "rejected", observations: id(4)},
		{name: "social abuse", observations: id(5)},
		{name: "target type is kept apart", observations: id(1), evidence: id(0)},
		{name: "nothing eligible"},
	} {
		got, err := s.CaseInReview(ctx, tc.observations, tc.evidence)
		if err != nil || got != tc.want {
			t.Errorf("%s = %v %v, want %v", tc.name, got, err, tc.want)
		}
	}
}

// The reader must probe an index, not walk the case history.
func TestCaseInReviewUsesTheTargetIndexes(t *testing.T) {
	_, pool := freshStore(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO moderation_cases(id,target_type,target_id,status,priority,reason,policy_version)
		SELECT gen_random_uuid(), CASE WHEN i%2=0 THEN 'OBSERVATION' ELSE 'EVIDENCE' END, gen_random_uuid()::text,
			CASE WHEN i%10=0 THEN 'IN_REVIEW' WHEN i%10=1 THEN 'OPEN' ELSE 'RESOLVED' END, 'P2', 'seed', 'moderation-v1'
		FROM generate_series(1,100000) i`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "ANALYZE moderation_cases"); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `EXPLAIN (ANALYZE, BUFFERS) SELECT EXISTS (
			SELECT 1 FROM moderation_cases WHERE status = 'IN_REVIEW' AND target_type = 'OBSERVATION'
				AND target_id = ANY(ARRAY(SELECT gen_random_uuid()::text FROM generate_series(1,20))))
		OR EXISTS (SELECT 1 FROM moderation_cases WHERE status = 'IN_REVIEW' AND target_type = 'EVIDENCE'
				AND target_id = ANY(ARRAY(SELECT gen_random_uuid()::text FROM generate_series(1,20))))`)
	if err != nil {
		t.Fatal(err)
	}
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line + "\n")
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	t.Log(plan.String())
	if strings.Contains(plan.String(), "Seq Scan") || !strings.Contains(plan.String(), "moderation_cases_") {
		t.Fatalf("plan:\n%s", plan.String())
	}
}
