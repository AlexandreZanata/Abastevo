package jobs

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSafeErrorKeepsTheCauseAndDropsWhatIdentifies(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"nil", "", ""},
		{"plain", "enterprise portal refresh: another refresh holds the lock", "enterprise portal refresh: another refresh holds the lock"},
		{"sqlstate", "ERROR: relation \"stations\" does not exist (SQLSTATE 42P01)", "ERROR: relation \"stations\" does not exist (SQLSTATE 42P01)"},
		{"signed url", "get https://media.example.invalid/q/a?X-Amz-Signature=abc: 403 Forbidden", "get [url] 403 Forbidden"},
		{"connection", "failed to connect to `user=synthetic database=fuel`: 192.0.2.7:5432 (db): dial error", "failed to connect to `user=[redacted] database=[redacted] 192.0.2.7:5432 (db): dial error"},
		{"email", "no account for person@example.invalid", "no account for [email]"},
		{"uuid", "station d6c74c23-63db-4c24-a2e5-408cb23bad21 is unknown", "station [id] is unknown"},
		{"cpf", "row 12345678909 and 123.456.789-09 refused", "row [number] and [number] refused"},
		{"coordinates", "point -23.550520 -46.633308 outside", "point [number] [number] outside"},
		{"date stays", "survey 2026-12-13 is missing", "survey 2026-12-13 is missing"},
		{"token", "bad key 0123456789abcdef0123456789abcdef0123", "bad key [token]"},
		{"lines", "first\nsecond\tthird\x00", "first second third"},
	} {
		if tc.name == "connection" {
			tc.want = strings.ReplaceAll(tc.want, "192.0.2.7:5432", "[ip]")
		}
		var err error
		if tc.in != "" {
			err = errors.New(tc.in)
		}
		if got := SafeError(err); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	long := SafeError(errors.New(strings.Repeat("não ", 100_000)))
	if len(long) > safeErrorLimit || !utf8.ValidString(long) || long == "" {
		t.Errorf("unbounded or broken text: %d bytes", len(long))
	}
}

func TestOutageBackoffGrowsToItsCapAndResets(t *testing.T) {
	var backoff OutageBackoff
	seconds := []float64{}
	for range 7 {
		seconds = append(seconds, backoff.Next().Seconds())
	}
	want := []float64{1, 2, 4, 8, 16, 30, 30}
	for i := range want {
		if seconds[i] != want[i] {
			t.Fatalf("waits = %v, want %v", seconds, want)
		}
	}
	backoff.Reset()
	if got := backoff.Next().Seconds(); got != 1 {
		t.Fatalf("wait after a success = %v, want 1", got)
	}
}
