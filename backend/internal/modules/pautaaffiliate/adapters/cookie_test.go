package adapters

import (
	"errors"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/domain"
	"strings"
	"testing"
	"time"
)

func TestConsentCookieAndPrecedence(t *testing.T) {
	s := Store{Enabled: true, CookieKey: []byte(strings.Repeat("x", 32))}
	now := time.Unix(2000000000, 0)
	token, err := s.IssueCookie("test-7", now)
	if err != nil || token == "" {
		t.Fatalf("issue cookie: %v", err)
	}
	code, source, err := s.referral("", token, now.Add(CookieTTL-time.Second))
	if err != nil || source != "cookie" || code != "TEST-7" {
		t.Fatalf("cookie %q %q %v", code, source, err)
	}
	for _, tc := range []struct {
		store Store
		time  time.Time
		token string
	}{
		{s, now.Add(-time.Second), token}, {s, now.Add(CookieTTL), token}, {s, now, strings.Replace(token, "TEST-7", "TEST-8", 1)},
		{s, now, token + "z"}, {s, now, strings.Repeat("X", 200)}, {s, now, "invalid"},
		{Store{}, now, token}, {Store{Enabled: true, CookieKey: []byte("short")}, now, token},
		{Store{Enabled: true, CookieKey: []byte(strings.Repeat("y", 32))}, now, token},
	} {
		if code, _, err := tc.store.referral("", tc.token, tc.time); code != "" || err != nil {
			t.Errorf("ineligible cookie yielded %q %v", code, err)
		}
	}
	if code, source, err := s.referral("test-8", token, now); err != nil || source != "code" || code != "TEST-8" {
		t.Error("manual code did not win")
	}
	if _, _, err := s.referral("!", token, now); !errors.Is(err, domain.ErrInvalid) {
		t.Error("invalid code fell back to cookie")
	}
	if _, _, err := (Store{}).referral("test-7", token, now); !errors.Is(err, domain.ErrInvalid) {
		t.Error("disabled manual code accepted")
	}
	if _, err := (Store{}).IssueCookie("test-7", now); err == nil {
		t.Error("issued while disabled")
	}
}
