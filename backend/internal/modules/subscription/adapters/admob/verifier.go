// Package admob verifies AdMob rewarded-ad server-side verification (SSV)
// callbacks (docs/product/payments/rewarded-ads.md, B-BR-ADS-02).
//
// Google signs the raw callback query string up to, not including, the
// "&signature=" parameter with ECDSA P-256/SHA-256 (DER, URL-safe base64);
// "signature" and "key_id" are always the last two parameters, in that
// order. The public keys come from Google's key server and are cached for at
// most 24 hours (https://developers.google.com/admob/android/ssv).
package admob

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strconv"
	"strings"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/application"
)

// MaxQueryBytes bounds a callback query; real callbacks are a few hundred bytes.
const MaxQueryBytes = 4096

// ErrUnknownKey means the key server does not list the callback's key ID.
var ErrUnknownKey = errors.New("admob: unknown verifier key")

// KeySource returns the verifier key of an ID.
type KeySource interface {
	Key(ctx context.Context, keyID int64) (*ecdsa.PublicKey, error)
}

// Verifier implements application.AdVerifier.
type Verifier struct{ Keys KeySource }

var _ app.AdVerifier = Verifier{}

// Verify checks the signature over the raw query and returns its fields.
// The content is verified exactly as received: nothing is decoded,
// reordered or normalized before the check.
func (v Verifier) Verify(ctx context.Context, rawQuery string) (app.AdCallback, error) {
	if v.Keys == nil {
		return app.AdCallback{}, app.ErrAdKeys
	}
	content, signature, keyID, err := split(rawQuery)
	if err != nil {
		return app.AdCallback{}, err
	}
	key, err := v.Keys.Key(ctx, keyID)
	switch {
	case errors.Is(err, ErrUnknownKey):
		return app.AdCallback{}, app.ErrAdSignature
	case err != nil:
		return app.AdCallback{}, app.ErrAdKeys
	}
	digest := sha256.Sum256([]byte(content))
	if !ecdsa.VerifyASN1(key, digest[:], signature) {
		return app.AdCallback{}, app.ErrAdSignature
	}
	values, err := url.ParseQuery(content)
	if err != nil {
		return app.AdCallback{}, app.ErrAdMalformed
	}
	for name, list := range values {
		if len(list) != 1 || name == "signature" || name == "key_id" {
			return app.AdCallback{}, app.ErrAdMalformed
		}
	}
	callback := app.AdCallback{
		AdUnit:        values.Get("ad_unit"),
		CustomData:    values.Get("custom_data"),
		TransactionID: values.Get("transaction_id"),
	}
	if callback.AdUnit == "" || len(callback.TransactionID) > 256 || len(callback.CustomData) > 512 {
		return app.AdCallback{}, app.ErrAdMalformed
	}
	return callback, nil
}

// split separates the signed content, the decoded signature and the key ID.
func split(rawQuery string) (string, []byte, int64, error) {
	if rawQuery == "" || len(rawQuery) > MaxQueryBytes {
		return "", nil, 0, app.ErrAdMalformed
	}
	at := strings.Index(rawQuery, "&signature=")
	if at <= 0 || strings.Count(rawQuery, "&signature=") != 1 {
		return "", nil, 0, app.ErrAdMalformed
	}
	content := rawQuery[:at]
	encoded, rawKey, ok := strings.Cut(rawQuery[at+len("&signature="):], "&key_id=")
	if !ok || encoded == "" || strings.ContainsAny(encoded, "&") || rawKey == "" || len(rawKey) > 19 {
		return "", nil, 0, app.ErrAdMalformed
	}
	for _, c := range rawKey {
		if c < '0' || c > '9' {
			return "", nil, 0, app.ErrAdMalformed
		}
	}
	keyID, err := strconv.ParseInt(rawKey, 10, 64)
	if err != nil {
		return "", nil, 0, app.ErrAdMalformed
	}
	unescaped, err := url.QueryUnescape(encoded)
	if err != nil {
		return "", nil, 0, app.ErrAdMalformed
	}
	signature, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(unescaped, "="))
	if err != nil || len(signature) < 8 || len(signature) > 80 {
		return "", nil, 0, app.ErrAdMalformed
	}
	return content, signature, keyID, nil
}
