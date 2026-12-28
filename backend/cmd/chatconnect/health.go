package main

import (
	"context"
	"io/fs"
	"net/netip"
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

func readiness(portal fs.FS, ping func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		if err := checkPortal(portal); err != nil {
			return err
		}
		return ping(ctx)
	}
}
