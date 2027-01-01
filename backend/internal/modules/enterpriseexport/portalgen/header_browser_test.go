//go:build browser

package portalgen

import (
	"os"
	"os/exec"
	"testing"
)

// TestPortalHeaderInChromium uses the same synthetic site as the structural
// header tests. Only the browser target needs Python and Playwright.
func TestPortalHeaderInChromium(t *testing.T) {
	python := os.Getenv("PANEL_PYTHON")
	if python == "" {
		python = "python3"
	}
	cmd := exec.CommandContext(t.Context(), python, "-B", "header_browser.py", generateSEOPortal(t, true), seoSite)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("portal header: %v\n%s", err, output)
	}
	t.Logf("%s", output)
}
