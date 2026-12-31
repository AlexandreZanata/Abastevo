package portalgen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// RefreshRequestFile in the release root asks for a refresh that would
// otherwise wait for the quiet hours.
const RefreshRequestFile = "refresh-requested"

// RequestRefresh leaves the request for the next refresh run, which removes it
// when it finishes.
func RequestRefresh(root string) error {
	if info, err := os.Lstat(root); err != nil {
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("portal release: root must be a directory, not a symlink")
	}
	return os.WriteFile(filepath.Join(root, RefreshRequestFile), nil, 0o600)
}

// ServingKey identifies what live pages depend on outside their own data and
// design: the content-hashed files that they load from the landing, which a
// new landing no longer has, and the options that crawlers and links obey. A
// release with another key is wrong now, not merely old.
func ServingKey(opts Options) string {
	var assets []string
	for path := range LandingRoutes {
		if strings.HasPrefix(path, "/assets/") {
			assets = append(assets, path)
		}
	}
	for _, route := range opts.MarketRoutes {
		assets = append(assets, route)
	}
	slices.Sort(assets)
	sum := sha256.Sum256(fmt.Appendf(nil, "%q %q %t %t %q",
		opts.SiteURL, strings.TrimRight(opts.LandingURL, "/"), opts.Indexable, opts.OfficialOnly, assets))
	return "sha256:" + hex.EncodeToString(sum[:])
}
