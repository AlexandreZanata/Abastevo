package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgmedia/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/AccessTrail.lean: sizes are bytes.
func TestLeanAccessUploadBounds(t *testing.T) {
	const org, document = "7b0e2a54-0000-4000-8000-000000000001", "7b0e2a54-0000-4000-8000-000000000002"
	id, err := kernel.ParseOrgID(org)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	type in struct {
		Type  string
		Bytes int64
	}
	type out struct {
		Limit int64
		Fits  bool
	}
	leancontract.Replay(t, "access/upload-bounds", func(c in) out {
		limit, err := domain.ByteLimit(c.Type)
		if err != nil && (limit != 0 || !errors.Is(err, domain.ErrUnsupported)) {
			t.Fatal(c.Type, limit, err)
		}
		object := domain.Object{OrgID: org, DocumentID: document, SHA256: strings.Repeat("a", 64), MIME: c.Type,
			Bytes: c.Bytes, Revision: 1, Synthetic: true}
		return out{limit, object.Validate(scope, document) == nil}
	})
}
