package application

import (
	"context"
	"crypto/subtle"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
)

// Issuances reads only the immutable public projection. There is no storage,
// organization or export lookup in the anonymous request path.
type Issuances interface {
	PublishedReport(ctx context.Context, serialHash string) (Publication, error)
}

type Publication struct {
	IssuedAt time.Time
	File     string
	Pages    []domain.PageProof
}

type Receipt struct {
	Status, Serial string
	Page, Pages    int
	IssuedAt       time.Time
	// Reference is set only when Status is VERIFIED.
	Reference domain.PageProof
}

// VerifyReport never discloses the file fingerprint. Possession of a QR
// identifies an issuance. A matching digest of all bytes is also needed to
// verify the file itself and to receive the page fingerprints: a page has
// little that a reader does not see, so its fingerprint would confirm a guess
// of a value covered on a printed copy.
func VerifyReport(ctx context.Context, src Issuances, serial string, page int, digest string) (Receipt, error) {
	if !domain.ValidSerial(serial) || page < 1 || page > domain.MaxReportPages || digest != "" && !domain.ValidSHA256(digest) {
		return Receipt{}, domain.ErrInvalid
	}
	if src == nil {
		return Receipt{}, ErrUnavailable
	}
	pub, err := src.PublishedReport(ctx, domain.SerialHash(serial))
	if err != nil {
		return Receipt{}, err
	}
	if !validInstant(pub.IssuedAt) || !domain.ValidSHA256(pub.File) || len(pub.Pages) < 1 || len(pub.Pages) > domain.MaxReportPages {
		return Receipt{}, ErrUnavailable
	}
	if page > len(pub.Pages) {
		return Receipt{}, ErrNotFound
	}
	ref := pub.Pages[page-1]
	if !domain.ValidSHA256(ref.Text) || !domain.ValidSHA256(ref.Image) {
		return Receipt{}, ErrUnavailable
	}
	result := Receipt{Status: "REGISTERED", Serial: serial, Page: page, Pages: len(pub.Pages), IssuedAt: pub.IssuedAt.UTC()}
	if digest != "" {
		result.Status = "MISMATCH"
		if subtle.ConstantTimeCompare([]byte(pub.File), []byte(digest)) == 1 {
			result.Status, result.Reference = "VERIFIED", ref
		}
	}
	return result, nil
}
