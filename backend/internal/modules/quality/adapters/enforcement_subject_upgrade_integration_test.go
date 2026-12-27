//go:build integration

package adapters

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	quality "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/quality"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	subjectMigration  = "000502_enforcement_subject.sql"
	subjectConstraint = "quality_enforcement_source_records_subject_check"
	// A synthetic CNPJ in the new form, with right check digits.
	lettersCNPJ = "12ABC34501DE35"
)

// B-BR-ENF-04: the check of 000111 has no name of its own and accepts digits
// only. The upgrade finds it by its text, keeps every stored row and leaves
// nothing behind when it fails.
func TestEnforcementSubjectUpgradeAcceptsLettersAndKeepsStoredRows(t *testing.T) {
	ctx := t.Context()
	files, e := fs.Glob(dbmigrations.Files, "*.sql")
	if e != nil {
		t.Fatal(e)
	}
	chain := fstest.MapFS{}
	add := func(name, more string) {
		t.Helper()
		data, e := fs.ReadFile(dbmigrations.Files, name)
		if e != nil {
			t.Fatal(e)
		}
		chain[name] = &fstest.MapFile{Data: append(slices.Clone(data), more...)}
	}
	for _, name := range files {
		if name < subjectMigration {
			add(name, "")
		}
	}
	p := freshPoolWithMigrations(t, chain)
	dsn := p.Config().ConnConfig.ConnString()
	m := &idMaker{}
	pub := NewPublisher(p)

	stored := enforcementRows(40, "1")
	for i := range stored.Records {
		r := &stored.Records[i]
		if i%3 == 1 {
			r.SourceCNPJ, r.SubjectKind = "", "personal-shaped"
		} else if i%3 == 2 {
			r.SourceCNPJ, r.SubjectKind = "", "other"
		}
		r.Fingerprint = r.ContentHash()
		r.RecordKey = "enforcement-source:" + r.Fingerprint
	}
	if _, e := pub.PublishEnforcementSource(ctx, stored, m.next); e != nil {
		t.Fatal(e)
	}
	refusedBy := func(e error) string {
		var pg *pgconn.PgError
		if errors.As(e, &pg) && pg.Code == "23514" {
			return pg.ConstraintName
		}
		return ""
	}
	_, e = pub.PublishEnforcementSource(ctx, withLetters(enforcementRows(40, "2")), m.next)
	old := refusedBy(e)
	if old == "" {
		t.Fatal("the schema before the upgrade does not refuse letters", e)
	}

	state := func() (out string) {
		t.Helper()
		if e := p.QueryRow(ctx, `SELECT concat_ws(E'\n',
			(SELECT string_agg(to_jsonb(r)::text, E'\n' ORDER BY id) FROM quality_enforcement_source_records r),
			(SELECT string_agg(conname || pg_get_constraintdef(oid) || convalidated, E'\n' ORDER BY conname) FROM pg_constraint
			 WHERE conrelid = 'quality_enforcement_source_records'::regclass),
			(SELECT max(version) FROM schema_migrations))`).Scan(&out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	rows := func() (out string) {
		t.Helper()
		if e := p.QueryRow(ctx, "SELECT count(*) || md5(string_agg(to_jsonb(r)::text, '' ORDER BY id)) FROM quality_enforcement_source_records r").Scan(&out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	before, kept := state(), rows()

	// A failure at the end leaves the old check in force.
	add(subjectMigration, "\nSELECT 1 / 0;\n")
	if _, e := migratetest.Apply(ctx, dsn, chain); e == nil || !strings.Contains(e.Error(), "22012") {
		t.Fatal("injected failure", e)
	}
	if after := state(); after != before {
		t.Fatal("a failed upgrade left something behind\n", after)
	}
	add(subjectMigration, "")

	// A database without the check of 000111 is not the known one.
	var definition string
	if e := p.QueryRow(ctx, "SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = $1", old).Scan(&definition); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, "ALTER TABLE quality_enforcement_source_records DROP CONSTRAINT "+old); e != nil {
		t.Fatal(e)
	}
	if _, e := migratetest.Apply(ctx, dsn, chain); e == nil || !strings.Contains(e.Error(), "subject check of 000111") {
		t.Fatal("an unknown table was changed", e)
	}
	// The name that PostgreSQL gave does not matter.
	if _, e := p.Exec(ctx, "ALTER TABLE quality_enforcement_source_records ADD CONSTRAINT restored_with_another_name "+definition); e != nil {
		t.Fatal(e)
	}
	applied, e := migratetest.Apply(ctx, dsn, chain)
	if e != nil || !slices.Equal(applied, []string{"000502"}) {
		t.Fatal(applied, e)
	}
	if again, e := migratetest.Apply(ctx, dsn, chain); e != nil || len(again) != 0 {
		t.Fatal("replay", again, e)
	}
	if rows() != kept {
		t.Fatal("stored rows changed")
	}
	var names []string
	var validated bool
	if e := p.QueryRow(ctx, `SELECT array_agg(conname::text), bool_and(convalidated) FROM pg_constraint
		WHERE conrelid = 'quality_enforcement_source_records'::regclass AND contype = 'c'
		AND pg_get_constraintdef(oid) LIKE '%subject_kind%'`).Scan(&names, &validated); e != nil ||
		!slices.Equal(names, []string{subjectConstraint}) || !validated {
		t.Fatal("subject check", names, validated, e)
	}

	// The next editions: letters, and digits as the previous release writes them.
	if _, e := pub.PublishEnforcementSource(ctx, withLetters(enforcementRows(40, "3")), m.next); e != nil {
		t.Fatal("letters refused", e)
	}
	var letters int
	if e := p.QueryRow(ctx, "SELECT count(*) FROM quality_enforcement_source_records WHERE subject_cnpj = $1", lettersCNPJ).Scan(&letters); e != nil || letters != 1 {
		t.Fatal("letters not stored", letters, e)
	}
	if _, e := pub.PublishEnforcementSource(ctx, enforcementRows(40, "4"), m.next); e != nil {
		t.Fatal("digits refused", e)
	}

	// Only the shape is wrong in each of these rows; every other check holds.
	q := quality.New(p)
	rid := newEnforcementRevision(t, q, m, "enforcement", "enforcement-v1")
	if n, e := q.RecordEnforcementSourceContext(ctx, enforcementContextArgs(rid)); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	stage := func(cnpj, kind string) error {
		r := enforcementInput().Records[0]
		r.SourceCNPJ = cnpj
		raw := enforcementJSON(t, m, func(row map[string]any) {
			row["subject_cnpj"], row["subject_kind"] = cnpj, kind
			row["fingerprint"] = r.ContentHash()
			row["native_key"] = "enforcement-source:" + r.ContentHash()
		})
		_, e := q.StageEnforcementSourceRecords(ctx, quality.StageEnforcementSourceRecordsParams{RevisionID: rid, Records: raw})
		return e
	}
	for name, row := range map[string][2]string{
		"lowercase":               {"12abc34501de35", "company-shaped"},
		"letters in check digits": {"12ABC34501DEA5", "company-shaped"},
		"short":                   {"12ABC34501DE3", "company-shaped"},
		"separators":              {"12.ABC.345/01DE-35", "company-shaped"},
		"no company":              {"", "company-shaped"},
		"CPF as a company":        {"12345678901", "company-shaped"},
		"company of a person":     {lettersCNPJ, "personal-shaped"},
	} {
		if e := stage(row[0], row[1]); refusedBy(e) != subjectConstraint {
			t.Fatal(name, "was not refused by the subject check", e)
		}
	}
	if e := stage(lettersCNPJ, "company-shaped"); e != nil {
		t.Fatal("control row", e)
	}
}

// withLetters gives the first row of an edition a company with letters.
func withLetters(in application.EnforcementSourceInput) application.EnforcementSourceInput {
	r := &in.Records[0]
	r.SourceCNPJ = lettersCNPJ
	r.Fingerprint = r.ContentHash()
	r.RecordKey = "enforcement-source:" + r.Fingerprint
	return in
}
