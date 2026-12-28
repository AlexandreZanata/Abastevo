package main

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestListenerOnlyBindsPrivateIPv4OnDedicatedPort(t *testing.T) {
	for _, raw := range []string{"", "127.0.0.1:8787", "10.42.4.8:8787", "172.16.0.42:8787", "192.168.5.2:8787"} {
		got, ok := listenAddress(raw)
		want := raw
		if want == "" {
			want = "127.0.0.1:8787"
		}
		if !ok || got != want {
			t.Errorf("%q returned %s", raw, got)
		}
	}
	for _, raw := range []string{"localhost:8787", "127.0.0.2:8787", "10.42.4.8", "10.42.4.8:8877", "172.32.0.5:8787", "192.0.2.2:8787", "0.0.0.0:8787", ":8787", "[::]:8787", "[::ffff:10.42.4.8]:8787", "10.42.4.8:08787", " 10.42.4.8:8787"} {
		if _, ok := listenAddress(raw); ok {
			t.Errorf("unexpected address accepted: %s", raw)
		}
	}
}

func samplePortal() fstest.MapFS {
	portal := fstest.MapFS{}
	for _, path := range []string{"index.html", "assets/app.js", "assets/portal.js", "assets/app.css", "assets/portal.css", "assets/site.css"} {
		portal[path] = &fstest.MapFile{Data: []byte("synthetic")}
	}
	return portal
}

func TestPortalRequiresRegularNonemptyAssets(t *testing.T) {
	portal := samplePortal()
	if err := checkPortal(portal); err != nil {
		t.Fatal(err)
	}
	for file, original := range portal {
		for _, broken := range []*fstest.MapFile{nil, {}, {Mode: fs.ModeDir}} {
			if broken == nil {
				delete(portal, file)
			} else {
				portal[file] = broken
			}
			if err := checkPortal(portal); err == nil {
				t.Errorf("accepted broken %s", file)
			} else if broken == nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
		}
		portal[file] = original
	}
}
