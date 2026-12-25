package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCleanTextRemovesControlAndOverrideCharacters(t *testing.T) {
	got, err := CleanBody("  line one\r\nline\ttwo\x00\x1b[31m \u202eevil\u2066 \u200b ")
	if err != nil {
		t.Fatal(err)
	}
	if want := "line one\nline two[31m evil"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestTextBounds(t *testing.T) {
	for name, c := range map[string]struct {
		clean func(string) (string, error)
		in    string
		ok    bool
	}{
		"subject-short":   {CleanSubject, "abc", false},
		"subject-minimum": {CleanSubject, "abcd", true},
		"subject-maximum": {CleanSubject, strings.Repeat("á", 120), true},
		"subject-long":    {CleanSubject, strings.Repeat("á", 121), false},
		"subject-newline": {CleanSubject, "two\nlines", true},
		"body-empty":      {CleanBody, " \n\x00 ", false},
		"body-maximum":    {CleanBody, strings.Repeat("é", 4000), true},
		"body-long":       {CleanBody, strings.Repeat("é", 4001), false},
		"body-invalid":    {CleanBody, "bad \xff byte", false},
	} {
		_, err := c.clean(c.in)
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v, want ok=%v", name, err, c.ok)
		}
	}
	if got, err := CleanSubject("two\n  lines"); err != nil || got != "two lines" {
		t.Errorf("subject keeps one line: %q %v", got, err)
	}
}

func TestStateMachine(t *testing.T) {
	for _, c := range []struct {
		from  Status
		event Event
		to    Status
		ok    bool
	}{
		{WaitingSupport, SupportReplied, WaitingUser, true},
		{WaitingSupport, UserReplied, WaitingSupport, true},
		{WaitingUser, UserReplied, WaitingSupport, true},
		{WaitingUser, SupportReplied, WaitingUser, true},
		{Resolved, UserReplied, WaitingSupport, true},
		{Resolved, SupportReplied, WaitingUser, true},
		{WaitingSupport, SupportResolved, Resolved, true},
		{WaitingUser, SupportResolved, Resolved, true},
		{Resolved, SupportResolved, "", false},
		{WaitingUser, UserClosed, Closed, true},
		{Resolved, UserClosed, Closed, true},
		{Closed, UserReplied, "", false},
		{Closed, SupportReplied, "", false},
		{WaitingSupport, SupportClosed, Closed, true},
		{Closed, SupportClosed, "", false},
		{Closed, UserClosed, "", false},
		{Closed, SupportResolved, "", false},
	} {
		got, err := Next(c.from, c.event)
		if (err == nil) != c.ok || got != c.to {
			t.Errorf("Next(%s,%s)=(%s,%v) want (%s,ok=%v)", c.from, c.event, got, err, c.to, c.ok)
		}
	}
}

func TestAutoClose(t *testing.T) {
	now := time.Date(2027, 1, 31, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		status Status
		age    time.Duration
		close  bool
	}{
		{Resolved, 7*24*time.Hour - time.Second, false},
		{Resolved, 7 * 24 * time.Hour, true},
		{WaitingUser, 30*24*time.Hour - time.Second, false},
		{WaitingUser, 30 * 24 * time.Hour, true},
		{WaitingSupport, 365 * 24 * time.Hour, false},
		{Closed, 365 * 24 * time.Hour, false},
	} {
		if got := DueToClose(c.status, now.Add(-c.age), now); got != c.close {
			t.Errorf("%s after %s: %v", c.status, c.age, got)
		}
	}
}

func TestAttachmentDeclaration(t *testing.T) {
	sum := strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		kind Kind
		size int64
		sum  string
		want error
	}{
		"picture":           {Picture, 1, sum, nil},
		"picture-maximum":   {Picture, 3 << 20, sum, nil},
		"picture-too-large": {Picture, 3<<20 + 1, sum, ErrFileSize},
		"recording-maximum": {Recording, 20 << 20, sum, nil},
		"recording-too-big": {Recording, 20<<20 + 1, sum, ErrFileSize},
		"empty":             {Picture, 0, sum, ErrFileSize},
		"negative":          {Picture, -1, sum, ErrFileSize},
		"unknown-kind":      {Kind("LOG"), 10, sum, ErrFileKind},
		"short-hash":        {Picture, 10, "abc", ErrFileHash},
		"uppercase-hash":    {Picture, 10, strings.Repeat("A", 64), ErrFileHash},
		"non-hex-hash":      {Picture, 10, strings.Repeat("g", 64), ErrFileHash},
	} {
		if err := CheckDeclaration(c.kind, c.size, c.sum); !errors.Is(err, c.want) {
			t.Errorf("%s: %v want %v", name, err, c.want)
		}
	}
}

func TestPartsCoverTheFileExactly(t *testing.T) {
	for _, size := range []int64{1, PartBytes - 1, PartBytes, PartBytes + 1, 3 << 20, 20 << 20} {
		n := PartCount(size)
		var total int64
		for i := 0; i < n; i++ {
			length, ok := PartLength(size, i)
			if !ok || length < 1 || length > PartBytes {
				t.Fatalf("size %d part %d: %d %v", size, i, length, ok)
			}
			total += length
		}
		if total != size {
			t.Fatalf("size %d: parts sum %d", size, total)
		}
		for _, i := range []int{-1, n} {
			if _, ok := PartLength(size, i); ok {
				t.Fatalf("size %d accepts part %d", size, i)
			}
		}
	}
}

// B-BR-HELP-06: a summary shows the start of the last message as one line.
func TestThePreviewIsTheStartOfAMessageOnOneLine(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"one line":                  {"Continua igual.", "Continua igual."},
		"breaks and runs of spaces": {"  Abri o mapa.\n\n\nNada   aparece.\u2028Fim  ", "Abri o mapa. Nada aparece. Fim"},
		"exactly the bound":         {strings.Repeat("é", 120), strings.Repeat("é", 120)},
		"cut by code points":        {strings.Repeat("é", 119) + "🚗🚗", strings.Repeat("é", 119) + "🚗"},
		"cut before a space":        {strings.Repeat("a", 119) + " bcd", strings.Repeat("a", 119)},
	} {
		if got := Preview(c.body); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
