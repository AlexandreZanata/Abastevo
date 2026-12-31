package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// The context is cancelled before the call, so the address of the list stops before any connection: what tells the two
// groups apart is who refuses, the list or the context.
func TestLeanVehiclesDiscoveryStaysOnItsList(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, address := range []string{
		"https://raw.githubusercontent.com/openchargemap/ocm-export/main/index.json",
		"https://api.github.com/repos/openchargemap/ocm-export/commits",
		"https://www.gov.br/inmetro/index",
	} {
		if _, err := Discover(ctx, address); !errors.Is(err, context.Canceled) {
			t.Errorf("%s is on the list and must get past it: %v", address, err)
		}
	}
	for _, address := range []string{
		"https://example.test/openchargemap/ocm-export/main/index.json",
		"https://www.gov.br.example.test/inmetro/index",
		"https://www.gov.br:8443/inmetro/index",
		"https://WWW.GOV.BR@example.test/inmetro/index",
		"https://user:word@www.gov.br/inmetro/index",
		"https://www.gov.br/outro/index",
		"https://api.github.com/repos/another/project/commits",
		"https://127.0.0.1/inmetro/index",
		"http://www.gov.br/inmetro/index",
		"ftp://www.gov.br/inmetro/index",
		"https://www.gov.br/inmetro/index#part",
		"",
	} {
		if _, err := Discover(ctx, address); err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("%q must be refused by the list: %v", address, err)
		}
	}
}
