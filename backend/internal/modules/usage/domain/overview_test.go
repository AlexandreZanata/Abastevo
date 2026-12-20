package domain

import "testing"

func TestBoundedDimensions(t *testing.T) {
	for _, s := range []Step{"visit:home", "play_click:guide", "visits:MT", "accounts:unknown", "requests:DF", "checkouts", "editions", "errors_5xx"} {
		if !s.Valid() {
			t.Fatalf("invalid %s", s)
		}
	}
	for _, s := range []Step{"visit:", "visit:SP", "visits:XX", "accounts:other", "visit:/secret", "play_click:other:foo", "requests:127.0.0.1", "city:Cuiaba"} {
		if s.Valid() {
			t.Fatal(s)
		}
	}
	if !WebEvent("visit", "pauta") || WebEvent("accounts", "MT") || WebEvent("visit", "home?query") {
		t.Fatal("web event scope")
	}
}
