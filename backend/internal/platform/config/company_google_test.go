package config

import "testing"

func TestCompanyAudienceMustBeSeparate(t *testing.T) {
	for _, s := range []string{"", "browser-client", "native", "android", "invalid id", linkAudience} {
		c, e := loadGoogle(func(k string) (string, bool) {
			v, ok := map[string]string{keyGoogleNativeAudience: "native", keyGoogleAuthorizedParties: "android", "ANPFUEL_GOOGLE_COMPANY_AUDIENCE": s}[k]
			return v, ok
		})
		ok := s == "" || s == "browser-client"
		if (e == nil) != ok || ok && c.CompanyAudience != s {
			t.Errorf("unexpected client admission %q", s)
		}
	}
}
