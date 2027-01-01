package product

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractFis1Profile(t *testing.T) {
	leancontract.Replay(t, "fis1/product-profile", func(p Profile) bool { return p.Valid() })
}
