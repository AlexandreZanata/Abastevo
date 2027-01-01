package party

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractFis1Document(t *testing.T) {
	type out struct{ Kind, Mask string }
	leancontract.Replay(t, "fis1/party-document", func(document string) out {
		return out{Kind: DocumentKind(document), Mask: Mask(document)}
	})
}

func TestLeanContractFis1Content(t *testing.T) {
	leancontract.Replay(t, "fis1/party-content", func(p Party) bool { return p.Valid() })
}
