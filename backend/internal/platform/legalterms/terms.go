// Package legal publishes the exact text reviewed by the Android owner.
package legal

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
)

const Version = "training-terms-v2"

//go:embed text/training-consent-pt-BR.txt
var Text string

var Digest = digest(Text)

// PreviousDigest identifies the text of training-terms-v1. A server keeps its
// settings while a release changes only the images, so the first start of this
// text can still find the digest of the previous one. No grant is accepted
// with it: replace it with the digest of the older text at the next change.
const PreviousDigest = "4a9763192620d267311f49fd43c9f4502144fa3bf78edc04b4112982e87bf8ce"

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
