package portalgen

import (
	"strings"
	"testing"
)

// The site publishes these prices. A page that calls them a candidate, or
// unpublished, tells a reader and an assistant not to use them.
func TestDataPagesDoNotDenyPublication(t *testing.T) {
	t.Parallel()
	out := generatePricePortal(t, nil)
	denied := []string{
		"candidata", "não são publicados", "política de precisão", "política registrada", "depende dos direitos", "depende de direitos",
		"depends on data rights", "subject to data rights", "precision policy", "depende de los derechos", "sujeta a los derechos", "precisión monetaria",
	}
	for _, path := range []string{
		"dados/index.html", "en/data/index.html", "es/datos/index.html",
		"metodologia/index.html", "en/methodology/index.html", "es/metodologia/index.html",
	} {
		body := readPortal(t, out, path)
		for _, phrase := range denied {
			if strings.Contains(body, phrase) {
				t.Errorf("%s says %q", path, phrase)
			}
		}
	}
	// What third parties may do stays open and stays on the page.
	for path, wants := range map[string][]string{
		"dados/index.html":       {ppPeriod, dataLicenseNote, `<a href="#notas">notas</a>`},
		"en/data/index.html":     {"Oct 11, 2026 to Oct 17, 2026", "Redistribution rights for prices and station registry data are pending."},
		"es/datos/index.html":    {"11/10/2026 al 17/10/2026", "Los derechos de redistribución de los precios y del registro de estaciones están pendientes."},
		"metodologia/index.html": {`<a href="/dados/#notas">`, "três casas decimais"},
	} {
		body := readPortal(t, out, path)
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s does not have %q", path, want)
			}
		}
	}
}
