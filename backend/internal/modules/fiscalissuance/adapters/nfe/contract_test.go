package nfe

import (
	"io"
	"os"
	"testing"
)

// TestRestrictedMTContracts compares four authorized, local WSDL exports.
// Never follow WSDL imports or fetch contracts from the network in a test.
func TestRestrictedMTContracts(t *testing.T) {
	dir := os.Getenv("MT_NFE_WSDL_DIR")
	if dir == "" {
		t.Skip("set MT_NFE_WSDL_DIR to reviewed restricted WSDL exports")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal("restricted WSDL directory unavailable")
	}
	defer root.Close()
	for _, model := range []string{"55", "65"} {
		for _, operation := range []string{"status", "query"} {
			name := model + "-" + operation + ".wsdl"
			t.Run(name, func(t *testing.T) {
				file, err := root.Open(name)
				if err != nil {
					t.Fatal("required WSDL unavailable")
				}
				defer file.Close()
				info, err := file.Stat()
				if err != nil || !info.Mode().IsRegular() || info.Size() > 256<<10 {
					t.Fatal("unexpected WSDL input")
				}
				raw, err := io.ReadAll(io.LimitReader(file, (256<<10)+1))
				if err != nil {
					t.Fatal("could not read WSDL")
				}
				b, ok := contract(model, operation == "query", raw)
				if !ok {
					t.Fatal("MT SOAP contract drift")
				}
				t.Logf("%s SHA-256 %x", name, b.hash)
			})
		}
	}
}
