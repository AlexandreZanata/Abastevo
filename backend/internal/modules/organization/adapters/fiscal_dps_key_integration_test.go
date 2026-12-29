//go:build integration

package adapters_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func dpsKeys(t *testing.T, provider string) (*rsa.PrivateKey, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal("generate synthetic DPS key")
	}
	type otherName struct {
		Type  asn1.ObjectIdentifier
		Value []byte `asn1:"explicit,tag:0"`
	}
	san, err := asn1.Marshal(struct {
		Other otherName `asn1:"tag:0"`
	}{otherName{asn1.ObjectIdentifier{2, 16, 76, 1, 3, 3}, []byte(provider)}})
	if err != nil {
		t.Fatal("encode synthetic DPS issuer")
	}
	issued := time.Date(2026, 11, 1, 10, 0, 0, 0, time.FixedZone("MT", -4*3600))
	leaf := x509.Certificate{
		Subject:               pkix.Name{CommonName: "Abastevo synthetic DPS integration"},
		NotBefore:             issued.Add(-time.Hour),
		NotAfter:              time.Now().Add(2 * time.Hour),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		ExtraExtensions:       []pkix.Extension{{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Value: san}},
	}
	der, err := x509.CreateCertificate(rand.Reader, &leaf, &leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal("create synthetic DPS leaf")
	}
	return key, der
}

func dpsOperatorPool(t *testing.T, x splitFixture) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	// Script mode serves requests with a different login than RuntimeRole.
	// Check both and inherit the exact login used by the API.
	server := x.f.Runtime.Config().ConnConfig.User
	const tables = ` FROM unnest(ARRAY['public.org_fiscal_dps_series'::regclass,
		'public.org_fiscal_dps_jobs'::regclass, 'public.org_fiscal_dps_steps'::regclass]) AS p(rel)`
	checkIsolation := func() {
		t.Helper()
		for _, role := range []string{x.f.RuntimeRole, server} {
			var isolated bool
			err := x.f.Admin.QueryRow(ctx, `SELECT bool_and(
				NOT has_table_privilege($1::name,rel,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
				AND NOT has_any_column_privilege($1::name,rel,'SELECT,INSERT,UPDATE,REFERENCES'))`+tables, role).Scan(&isolated)
			if err != nil || !isolated {
				t.Fatal("server must have no access to DPS custody tables")
			}
		}
	}
	checkIsolation()

	// Only quoted identifiers and a generated hexadecimal password enter DDL.
	var raw [32]byte
	rand.Read(raw[:])
	login, password := "dps_operator_"+hex.EncodeToString(raw[:8]), hex.EncodeToString(raw[8:])
	quoted := pgx.Identifier{login}.Sanitize()
	if _, err := x.f.Admin.Exec(ctx, "CREATE ROLE "+quoted+
		" LOGIN INHERIT NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD '"+password+"'"); err != nil {
		t.Fatal("create temporary DPS operator")
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := x.f.Admin.Exec(cleanup, "DROP OWNED BY "+quoted+"; DROP ROLE "+quoted); err != nil {
			t.Error("remove temporary DPS operator")
		}
	})
	if _, err := x.f.Admin.Exec(ctx, "GRANT "+pgx.Identifier{server}.Sanitize()+" TO "+quoted+
		"; GRANT SELECT,INSERT ON public.org_fiscal_dps_series,public.org_fiscal_dps_jobs,public.org_fiscal_dps_steps TO "+quoted); err != nil {
		t.Fatal("grant temporary DPS operator privileges")
	}
	journalPermit(t, x.f.Admin, login, "DPS", "", "", "")
	checkIsolation()
	pool := x.f.ScriptRuntimePool(t, login, password, 8)
	var permitted bool
	err := database.WithOrgTx(ctx, pool, x.scope, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user=session_user AND current_user=$1::name
			AND has_table_privilege('public.org_audit_events','SELECT')
			AND has_table_privilege('public.org_audit_events','INSERT')
			AND bool_and(has_table_privilege(rel,'SELECT') AND has_table_privilege(rel,'INSERT')
				AND NOT has_table_privilege(rel,'UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER'))`+tables, login).Scan(&permitted)
	})
	if err != nil || !permitted {
		t.Fatal("DPS operator requires a separate ordinary login with append-only access")
	}
	return pool
}
