package adapters

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAFailedKeyLookupIsNotAnUnknownKey(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://synthetic@127.0.0.1:1/synthetic?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := (&Registrar{pool: pool}).FindDeviceKey(context.Background(), "fp:any"); !errors.Is(err, ErrKeySourceUnavailable) {
		t.Fatalf("a database that does not answer: %v", err)
	}
}
