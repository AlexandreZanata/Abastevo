package domain

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1" // #nosec G505 -- RFC 6238 authenticators use HMAC-SHA-1.
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

// Second factor of the backoffice (B-BR-BO-60..68).
const (
	TOTPPeriod      = 30 * time.Second
	TOTPDigits      = 6
	TOTPSkewSteps   = 1
	TOTPSecretBytes = 20
	SealingKeyBytes = 32

	RecoveryCodeCount = 10
	RecoveryCodeBytes = 10

	SecondFactorFailureLimit = 5
	SecondFactorWindow       = 15 * time.Minute

	totpIssuer    = "Abastevo backoffice"
	sealedVersion = 1
)

var (
	// ErrCodeRefused is a one-time or recovery code that opens nothing.
	ErrCodeRefused = errors.New("admin: code refused")
	// ErrCodeRequired is a right key of an enrolled person with no code. It
	// opens nothing and counts nothing.
	ErrCodeRequired = errors.New("admin: code required")
	// ErrKeyRefused is a key typed again that is not the one of the person of
	// the session.
	ErrKeyRefused = errors.New("admin: key refused")
	// ErrReadOnlyCopy is the reset on the server that only follows the primary
	// database. Its text is all that the operator sees.
	ErrReadOnlyCopy = errors.New("admin: this server has a read-only copy of the database; run the command on the primary server")
)

var unpadded = base32.StdEncoding.WithPadding(base32.NoPadding)

// TOTPStep is the RFC 6238 time counter of one moment.
func TOTPStep(now time.Time) int64 { return now.Unix() / int64(TOTPPeriod/time.Second) }

// TOTPCode is the code of one time step.
func TOTPCode(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step)) // #nosec G115 -- steps after 1970 are positive.
	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", TOTPDigits, value%1_000_000)
}

// MatchTOTP returns the step that the code belongs to. Only a step after
// lastStep counts, so no step is accepted twice (B-BR-BO-61).
func MatchTOTP(secret []byte, code string, now time.Time, lastStep int64) (int64, bool) {
	if len(secret) == 0 || len(code) != TOTPDigits {
		return 0, false
	}
	var matched int64
	found := false
	current := TOTPStep(now)
	for step := current - TOTPSkewSteps; step <= current+TOTPSkewSteps; step++ {
		if subtle.ConstantTimeCompare([]byte(TOTPCode(secret, step)), []byte(code)) == 1 && step > lastStep {
			matched, found = step, true
		}
	}
	return matched, found
}

// EncodeTOTPSecret is the form a person types into an authenticator.
func EncodeTOTPSecret(secret []byte) string { return unpadded.EncodeToString(secret) }

// TOTPURI is the otpauth link of one enrolment.
func TOTPURI(secret []byte, account string) string {
	query := url.Values{
		"secret": {EncodeTOTPSecret(secret)}, "issuer": {totpIssuer},
		"algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"},
	}
	return (&url.URL{Scheme: "otpauth", Host: "totp", Path: "/" + totpIssuer + ":" + account, RawQuery: query.Encode()}).String()
}

// SecretSealer keeps authenticator secrets unreadable without the server key.
type SecretSealer struct{ aead cipher.AEAD }

// NewSecretSealer needs exactly 32 bytes of key.
func NewSecretSealer(key []byte) (*SecretSealer, error) {
	if len(key) != SealingKeyBytes {
		return nil, ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrInvalid
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrInvalid
	}
	return &SecretSealer{aead: aead}, nil
}

// sealedFor binds a sealed value to its person; the owner has no id.
func sealedFor(member string) []byte { return []byte("admin-second-factor\x00" + member) }

// Seal answers version, nonce and ciphertext.
func (s *SecretSealer) Seal(random io.Reader, member string, secret []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(random, nonce); err != nil {
		return nil, ErrUnavailable
	}
	out := append([]byte{sealedVersion}, nonce...)
	return s.aead.Seal(out, nonce, secret, sealedFor(member)), nil
}

// Open refuses another key, another person or a changed value.
func (s *SecretSealer) Open(member string, sealed []byte) ([]byte, error) {
	head := 1 + s.aead.NonceSize()
	if len(sealed) <= head || sealed[0] != sealedVersion {
		return nil, ErrUnavailable
	}
	secret, err := s.aead.Open(nil, sealed[1:head], sealed[head:], sealedFor(member))
	if err != nil {
		return nil, ErrUnavailable
	}
	return secret, nil
}

// NewRecoveryCode writes 80 random bits as xxxx-xxxx-xxxx-xxxx.
func NewRecoveryCode(raw []byte) string {
	text := strings.ToLower(unpadded.EncodeToString(raw))
	var out strings.Builder
	for i, r := range text {
		if i > 0 && i%4 == 0 {
			out.WriteByte('-')
		}
		out.WriteRune(r)
	}
	return out.String()
}

// NormalizeRecoveryCode ignores case, spaces and hyphens of a typed code.
func NormalizeRecoveryCode(typed string) (string, bool) {
	if len(typed) > 64 {
		return "", false
	}
	text := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(typed))
	decoded, err := unpadded.DecodeString(strings.ToUpper(text))
	// The length check refuses trailing characters that carry no whole byte.
	if err != nil || len(text) != unpadded.EncodedLen(RecoveryCodeBytes) || len(decoded) != RecoveryCodeBytes {
		return "", false
	}
	return text, true
}

// HashRecoveryCode is the only stored form of a recovery code.
func HashRecoveryCode(normalized string) string {
	sum := sha256.Sum256([]byte("admin-recovery-code\x00" + normalized))
	return hex.EncodeToString(sum[:])
}

// RecentFailures keeps the refused codes that still count (B-BR-BO-65).
func RecentFailures(failures []time.Time, now time.Time) []time.Time {
	out := make([]time.Time, 0, len(failures))
	for _, at := range failures {
		if now.Sub(at) < SecondFactorWindow {
			out = append(out, at)
		}
	}
	return out
}

// SecondFactorLocked reports a person who must wait before another code.
func SecondFactorLocked(failures []time.Time, now time.Time) (time.Duration, bool) {
	recent := RecentFailures(failures, now)
	if len(recent) < SecondFactorFailureLimit {
		return 0, false
	}
	oldest := recent[0]
	for _, at := range recent[1:] {
		if at.Before(oldest) {
			oldest = at
		}
	}
	return max(oldest.Add(SecondFactorWindow).Sub(now), time.Millisecond), true
}
