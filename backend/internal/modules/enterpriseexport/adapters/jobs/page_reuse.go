package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
)

// A single bounded, private sidecar. The current receipt pins its digest.
// A failed or interrupted replacement can at worst force a cold build.
const pageReuseFile = ".portal-page-index"

func pageIndexDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (r Refresh) reuse(refresh RefreshState, current portalgen.Release) *portalgen.PageReuse {
	if r.OfficialOnly {
		return nil
	}
	cache := &portalgen.PageReuse{Root: r.PortalRoot, Content: current.ContentSHA256}
	if current.ContentSHA256 == "" || current.ContentSHA256 != refresh.PortalContentSHA256 || refresh.PageIndexSHA256 == "" {
		return cache
	}
	path := filepath.Join(r.PortalRoot, pageReuseFile)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > portalgen.MaxPageIndex {
		return cache
	}
	f, err := os.Open(path)
	if err != nil {
		return cache
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, portalgen.MaxPageIndex+1))
	if err == nil && len(raw) <= portalgen.MaxPageIndex && pageIndexDigest(raw) == refresh.PageIndexSHA256 {
		cache.Previous = raw
	}
	return cache
}

func (r Refresh) storeIndex(ctx context.Context, cache *portalgen.PageReuse, pages int) string {
	if cache == nil {
		return ""
	}
	if r.Log != nil {
		r.Log.Info(ctx, "portal.refresh.pages", "portal templates rendered and reused",
			slog.Int("rendered", pages-cache.Reused), slog.Int("reused", cache.Reused))
	}
	if len(cache.Index) == 0 {
		return ""
	}
	if err := writePrivateFile(r.PortalRoot, ".page-index-*.tmp", pageReuseFile, cache.Index); err != nil {
		r.logIgnored(ctx, "portal.refresh.page-index", "next refresh will render all pages", err)
		return ""
	}
	return pageIndexDigest(cache.Index)
}
