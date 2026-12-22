package migrate

import (
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/roles"
)

// Only a GRANT to the runtime login may ever run in the migration job; a
// refused script never opens a connection.
func TestGrantRuntimeAcceptsOnlyItsOwnGrants(t *testing.T) {
	const header = "-- Schema version: 000338.\n"
	for label, script := range map[string]string{
		"no version": "GRANT SELECT ON TABLE public.accounts TO :\"runtime_role\";\n",
		"empty":      header,
		"revoke":     header + "REVOKE SELECT ON TABLE public.accounts FROM :\"runtime_role\";\n",
		"two":        header + "GRANT SELECT ON TABLE public.accounts TO PUBLIC; GRANT SELECT ON TABLE public.accounts TO :\"runtime_role\";\n",
		"public":     header + "GRANT SELECT ON TABLE public.accounts TO PUBLIC;\n",
		"other":      header + "DROP TABLE accounts;\n",
	} {
		if granted, err := GrantRuntime(t.Context(), "postgres://unreachable.invalid/none", script, RuntimeRole); granted || err == nil || strings.Contains(err.Error(), "connect") {
			t.Fatal(label, granted, err)
		}
	}
	_, err := GrantRuntime(t.Context(), "postgres://127.0.0.1:1/none?connect_timeout=1", roles.RuntimeGrants, RuntimeRole)
	if err == nil || !strings.Contains(err.Error(), "connect") {
		t.Fatal("the generated grants were refused before the connection", err)
	}
}
