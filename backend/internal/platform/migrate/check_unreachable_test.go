package migrate

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCheckReportsAnUnreachableDatabaseAsUnreachable(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close() // Nothing listens there any more.
	pool, err := pgxpool.New(context.Background(), "postgres://user:synthetic@"+address+"/db?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := Check(ctx, pool, dbmigrations.Files); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("check = %v, want ErrUnreachable", err)
	}
}

func TestOnlyMissingAnswersCountAsUnreachable(t *testing.T) {
	for code, want := range map[string]bool{
		"57P01": true,  // admin shutdown
		"57P03": true,  // cannot connect now: starting up
		"53300": true,  // too many connections
		"08006": true,  // connection failure
		"42P01": false, // no ledger: this database was never migrated
		"42501": false, // no grant on the ledger
		"28P01": false, // wrong password
		"3D000": false, // no such database
	} {
		if got := unreachable(fmt.Errorf("query: %w", &pgconn.PgError{Code: code})); got != want {
			t.Errorf("SQLSTATE %s unreachable = %v, want %v", code, got, want)
		}
	}
	if !unreachable(errors.New("unexpected EOF")) {
		t.Error("a broken connection was read as a schema verdict")
	}
}
