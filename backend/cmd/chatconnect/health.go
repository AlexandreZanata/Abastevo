package main

import (
	"context"
	"errors"
	"io/fs"
	"net/netip"

	"github.com/jackc/pgx/v5/pgxpool"
)

func listenAddress(raw string) (string, bool) {
	const local = "127.0.0.1:8787"
	if raw == "" || raw == local {
		return local, true
	}
	ap, err := netip.ParseAddrPort(raw)
	if err != nil || !ap.Addr().Is4() || !ap.Addr().IsPrivate() || ap.Port() != 8787 || ap.String() != raw {
		return "", false
	}
	return raw, true
}

func checkPortal(portal fs.FS) error {
	for _, name := range []string{"index.html", "assets/app.js", "assets/portal.js", "assets/app.css", "assets/portal.css", "assets/site.css"} {
		info, err := fs.Stat(portal, name)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fs.ErrInvalid
		}
	}
	return nil
}

func readiness(portal fs.FS, pool *pgxpool.Pool) func(context.Context) error {
	return func(ctx context.Context) error {
		if err := checkPortal(portal); err != nil {
			return err
		}
		// A replica can answer a ping while refusing login and revocation.
		// Read only server and transaction state, never application data.
		var writable bool
		err := pool.QueryRow(ctx, `SELECT NOT pg_is_in_recovery()
			AND NOT current_setting('transaction_read_only')::boolean`).Scan(&writable)
		if err != nil {
			return err
		}
		if !writable {
			return errors.New("chat requires a writable primary")
		}
		return nil
	}
}
