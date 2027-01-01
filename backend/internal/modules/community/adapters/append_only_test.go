package adapters

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	sqlComment = regexp.MustCompile(`--[^\n]*`)
	factChange = regexp.MustCompile(`\b(update|delete from|merge into|truncate( table)?) (only )?(public\.)?community_(observations|observation_decisions|confirmations|disputes)\b|\binsert into (public\.)?community_(observations|observation_decisions|confirmations|disputes)\b.* do update\b`)
	// ADR-008 lets one narrow path take the person off a fact.
	personUnlinked = regexp.MustCompile(`^update community_(observations|confirmations|disputes) set contributor_ref = (@anon_ref|'erased-' \|\| id::text) where contributor_ref = @contributor_ref$`)
)

// factRewrites lists the statements that change or remove a stored community
// fact, other than the erasure of its person (B-BR-003).
func factRewrites(sql string) []string {
	var found []string
	for _, statement := range strings.Split(sqlComment.ReplaceAllString(sql, ""), ";") {
		statement = strings.ToLower(strings.Join(strings.Fields(statement), " "))
		if factChange.MatchString(statement) && !personUnlinked.MatchString(statement) {
			found = append(found, statement)
		}
	}
	return found
}

func communityQueries(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "db", "queries", "community", "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	queries := map[string]string{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		queries[filepath.Base(file)] = string(raw)
	}
	return queries
}

func TestNoDestructivePaths(t *testing.T) {
	queries := communityQueries(t)
	if queries["observations.sql"] == "" {
		t.Fatal("the observation queries were not found")
	}
	for file, sql := range queries {
		for _, statement := range factRewrites(sql) {
			t.Errorf("%s changes a stored fact: %s", file, statement)
		}
	}
}

func TestVotesStayInsertOnly(t *testing.T) {
	votes := communityQueries(t)["votes.sql"]
	if votes == "" {
		t.Fatal("the vote queries were not found")
	}
	if verb := regexp.MustCompile(`(?i)\b(update|delete|truncate|merge)\b`).FindString(sqlComment.ReplaceAllString(votes, "")); verb != "" {
		t.Errorf("the votes have a statement that changes them: %s", verb)
	}
}

// The two tests above once searched for lower-case names in upper-case text
// and could not fail. This one keeps the search honest.
func TestFactRewritesAreFound(t *testing.T) {
	for _, sql := range []string{
		"UPDATE community_observations SET amount_milli_brl = @amount WHERE id = @id;",
		"update community_observations\nset contributor_ref = @anon_ref, amount_milli_brl = 1\nwhere contributor_ref = @contributor_ref;",
		"UPDATE community_confirmations SET contributor_ref = 'erased-' || id::text;",
		"UPDATE ONLY public.community_disputes SET reason = '';",
		"DELETE FROM community_observations WHERE received_at < @before;",
		"WITH old AS (DELETE FROM community_disputes RETURNING id) SELECT count(*) FROM old;",
		"TRUNCATE TABLE community_confirmations;",
		"INSERT INTO community_observation_decisions (id) VALUES (@id)\nON CONFLICT (id) DO UPDATE SET decision = EXCLUDED.decision;",
	} {
		if len(factRewrites(sql)) != 1 {
			t.Errorf("not found: %s", sql)
		}
	}
	for _, sql := range []string{
		"-- UPDATE community_observations is not allowed here.\nSELECT 1;",
		"UPDATE community_observations\nSET contributor_ref = @anon_ref\nWHERE contributor_ref = @contributor_ref;",
		"SELECT id FROM community_observations WHERE id = @id FOR UPDATE;",
		"INSERT INTO community_confirmations (id) VALUES (@id) ON CONFLICT DO NOTHING;",
	} {
		if found := factRewrites(sql); len(found) != 0 {
			t.Errorf("refused: %v", found)
		}
	}
}
