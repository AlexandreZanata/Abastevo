package adapters

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func leanProgram(enabled, secret bool) Store {
	length := 32
	if !secret {
		length = 31
	}
	return Store{Enabled: enabled, CookieKey: []byte(strings.Repeat("k", length))}
}

func TestLeanContractReferral(t *testing.T) {
	type cookie struct {
		Code    string
		Issued  int64
		Genuine bool
	}
	type in struct {
		Typed           string
		Enabled, Secret bool
		Now             int64
		Cookie          *cookie
	}
	leancontract.Replay(t, "coins/pauta-referral", func(c in) [2]string {
		program, held := leanProgram(c.Enabled, c.Secret), ""
		if c.Cookie != nil {
			signer := program
			if !c.Cookie.Genuine {
				signer = Store{CookieKey: []byte(strings.Repeat("o", 32))}
			}
			body := c.Cookie.Code + "." + strconv.FormatInt(c.Cookie.Issued, 10)
			held = body + "." + signer.signature(body)
		}
		code, source, err := program.referral(c.Typed, held, time.Unix(c.Now, 0))
		if err != nil {
			return [2]string{"refused", ""}
		}
		return [2]string{source, code}
	})
}

func TestLeanContractReferralCookie(t *testing.T) {
	type in struct {
		Code            string
		Enabled, Secret bool
	}
	now := time.Unix(1_800_000_000, 0)
	leancontract.Replay(t, "coins/pauta-referral-cookie", func(c in) bool {
		program := leanProgram(c.Enabled, c.Secret)
		cookie, err := program.IssueCookie(c.Code, now)
		if err != nil {
			return false
		}
		if _, source, _ := program.referral("", cookie, now); source != "cookie" {
			t.Errorf("%+v: the cookie that was issued does not count", c)
		}
		return true
	})
}
