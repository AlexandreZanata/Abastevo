package jobs

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestUUIDRoundTrip(t *testing.T) {
	id, err := NewUUIDv4()
	if err != nil {
		t.Fatalf("uuid: %v", err)
	}
	if len(id) != 36 || id[14] != '4' {
		t.Errorf("not a v4 UUID: %q", id)
	}
	parsed, err := mustUUID(id)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := uuidString(parsed); got != strings.ToLower(id) {
		t.Errorf("round trip = %q, want %q", got, id)
	}
	if _, err := mustUUID(""); err == nil {
		t.Error("empty string parsed")
	}
	for _, bad := range []string{"xyz", "d6c74c23-63db-4c24-a2e5-408cb23bad2", "zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz"} {
		if _, err := mustUUID(bad); err == nil {
			t.Errorf("malformed UUID accepted: %q", bad)
		}
	}
}

func TestStorableTextKeepsTheBeginningOfALongReason(t *testing.T) {
	short := "timeout: ação " + strings.Repeat("x", 4000)
	if got := storableText(short); got != short {
		t.Errorf("a reason of %d bytes was changed to %d", len(short), len(got))
	}
	// Two bytes a letter: one of the two starts puts the limit inside a letter.
	for _, start := range []string{"cause:", "causes:"} {
		long := start + strings.Repeat("ã", 1<<20)
		got := storableText(long)
		if len(got) > 8<<10 || len(got) < 8<<10-3 {
			t.Errorf("kept %d bytes, want about 8 KiB", len(got))
		}
		if !utf8.ValidString(got) || !strings.HasPrefix(long, got) {
			t.Errorf("the kept text is not a clean beginning: %q", got[len(got)-8:])
		}
	}
}
