package domain

import (
	"bytes"
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

// RFC 6238 appendix B, SHA-1, cut to six digits (B-BR-BO-41).
func TestTOTPCodeMatchesRFC6238(t *testing.T) {
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471",
		1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got := TOTPCode(secret, TOTPStep(time.Unix(unix, 0))); got != want {
			t.Errorf("at %d: %s, want %s", unix, got, want)
		}
	}
}

func TestMatchTOTPAcceptsOneStepEachWayAndEachStepOnce(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(1_700_000_010, 0)
	step := TOTPStep(now)
	for offset := int64(-3); offset <= 3; offset++ {
		got, ok := MatchTOTP(secret, TOTPCode(secret, step+offset), now, 0)
		if want := offset >= -1 && offset <= 1; ok != want || (ok && got != step+offset) {
			t.Errorf("offset %d: accepted %v step %d", offset, ok, got)
		}
	}
	for offset := int64(-1); offset <= 0; offset++ {
		if _, ok := MatchTOTP(secret, TOTPCode(secret, step+offset), now, step); ok {
			t.Errorf("offset %d accepted after step %d was used", offset, step)
		}
	}
	if _, ok := MatchTOTP(secret, TOTPCode(secret, step+1), now, step); !ok {
		t.Error("the next step was refused")
	}
	code := TOTPCode(secret, step)
	for _, bad := range []string{"", code[:5], code + "0", " " + code, "abcdef", "-12345"} {
		if _, ok := MatchTOTP(secret, bad, now, 0); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, ok := MatchTOTP(nil, code, now, 0); ok {
		t.Error("empty secret accepted a code")
	}
}

func TestTOTPURICarriesTheSecretAndParameters(t *testing.T) {
	secret := bytes.Repeat([]byte{0xab}, TOTPSecretBytes)
	encoded := EncodeTOTPSecret(secret)
	decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(encoded)
	if err != nil || !bytes.Equal(decoded, secret) {
		t.Fatal("secret does not round trip")
	}
	want := "otpauth://totp/Abastevo%20backoffice:Maria%20Teste?algorithm=SHA1&digits=6&issuer=Abastevo+backoffice&period=30&secret=" + encoded
	if got := TOTPURI(secret, "Maria Teste"); got != want {
		t.Fatalf("uri %s", got)
	}
}

// B-BR-BO-42: the sealed value opens only with the same key and person.
func TestSecretSealerBindsKeyAndPerson(t *testing.T) {
	if _, err := NewSecretSealer(make([]byte, 16)); err == nil {
		t.Fatal("short key accepted")
	}
	sealer, err := NewSecretSealer(bytes.Repeat([]byte{1}, SealingKeyBytes))
	if err != nil {
		t.Fatal(err)
	}
	secret := bytes.Repeat([]byte("s"), TOTPSecretBytes)
	sealed, err := sealer.Seal(strings.NewReader(strings.Repeat("n", 12)), "person-a", secret)
	if err != nil || bytes.Contains(sealed, secret) {
		t.Fatalf("seal err=%v", err)
	}
	opened, err := sealer.Open("person-a", sealed)
	if err != nil || !bytes.Equal(opened, secret) {
		t.Fatalf("open err=%v", err)
	}
	other, _ := NewSecretSealer(bytes.Repeat([]byte{2}, SealingKeyBytes))
	tampered := bytes.Clone(sealed)
	tampered[len(tampered)-1] ^= 1
	versioned := bytes.Clone(sealed)
	versioned[0]++
	for name, try := range map[string]func() ([]byte, error){
		"another person": func() ([]byte, error) { return sealer.Open("person-b", sealed) },
		"owner":          func() ([]byte, error) { return sealer.Open("", sealed) },
		"another key":    func() ([]byte, error) { return other.Open("person-a", sealed) },
		"tampered":       func() ([]byte, error) { return sealer.Open("person-a", tampered) },
		"version":        func() ([]byte, error) { return sealer.Open("person-a", versioned) },
		"short":          func() ([]byte, error) { return sealer.Open("person-a", sealed[:8]) },
	} {
		if out, err := try(); err == nil || out != nil {
			t.Errorf("%s opened the secret", name)
		}
	}
	if _, err := sealer.Seal(strings.NewReader("n"), "person-a", secret); err == nil {
		t.Error("sealed without a whole nonce")
	}
}

// B-BR-BO-44.
func TestRecoveryCodeShapeAndNormalizing(t *testing.T) {
	code := NewRecoveryCode([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9})
	if len(code) != 19 || strings.Count(code, "-") != 3 || code != strings.ToLower(code) {
		t.Fatalf("shape %q", code)
	}
	want, ok := NormalizeRecoveryCode(code)
	if !ok || len(want) != 16 {
		t.Fatalf("normalize %q %v", want, ok)
	}
	for _, typed := range []string{strings.ToUpper(code), " " + strings.ReplaceAll(code, "-", " ") + " ", strings.ReplaceAll(code, "-", "")} {
		if got, ok := NormalizeRecoveryCode(typed); !ok || got != want {
			t.Errorf("%q: %q %v", typed, got, ok)
		}
	}
	for _, bad := range []string{"", "123456", want[:15], want + "a", strings.Repeat("1", 16), strings.Repeat("a", 200)} {
		if _, ok := NormalizeRecoveryCode(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	if !ValidHash(HashRecoveryCode(want)) || HashRecoveryCode(want) == HashKey(want) {
		t.Error("recovery hash must be its own domain")
	}
}

// B-BR-BO-45: a trailing window, not a clock one.
func TestSecondFactorLockWindow(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	var failures []time.Time
	for i := range SecondFactorFailureLimit {
		at := now.Add(time.Duration(i) * time.Minute)
		if _, locked := SecondFactorLocked(failures, at); locked {
			t.Fatalf("locked after %d", i)
		}
		failures = append(RecentFailures(failures, at), at)
	}
	retry, locked := SecondFactorLocked(failures, now.Add(5*time.Minute))
	if !locked || retry != 10*time.Minute {
		t.Fatalf("locked=%v retry=%v", locked, retry)
	}
	free := now.Add(SecondFactorWindow)
	if _, locked := SecondFactorLocked(failures, free); locked || len(RecentFailures(failures, free)) != 4 {
		t.Fatal("the oldest failure must leave the window")
	}
}
