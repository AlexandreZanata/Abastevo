package main

import (
	"io"
	"strings"
	"testing"

	"golang.org/x/text/encoding/unicode"
)

func TestPlayImportOnlyDailyOverviewForTheRightPackageAndMonth(t *testing.T) {
	header := "Date,Package Name,Daily Device Installs,Current Device Installs\r\n"
	row := "2026-12-01,com.abastevo,3,47\r\n"
	data := header + row + "2026-12-02,com.abastevo,0,47\r\n2026-12-03,com.abastevo,,48\r\n"
	utf, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{[]byte(data), utf} {
		out, e := playDays(raw, "202612")
		if e != nil || len(out) != 2 || out["2026-12-01"] != 3 || out["2026-12-02"] != 0 {
			t.Fatal(e, out)
		}
	}
	for _, invalid := range []string{header, header + row + row, strings.Replace(data, "com.abastevo", "other", 1), strings.Replace(data, "2026-12-01", "2026-11-01", 1), strings.Replace(data, ",3,", ",-1,", 1), strings.Replace(data, "Daily Device Installs", "fake", 1), strings.Repeat("x", reportLimit+1)} {
		if _, e := playDays([]byte(invalid), "202612"); e == nil {
			t.Fatal("untrusted report accepted")
		}
	}
}
func TestOverviewRejectsAnonymousAccessAndInvalidFlags(t *testing.T) {
	for _, args := range [][]string{{"show"}, {"show", "--days", "401", "--operator", "owner"}, {"show", "--operator", "  "}, {"play-sync", "--operator", "owner", "--month", "202614"}, {"play-import", "--operator", "owner", "--month", "202612"}} {
		if runOverview(args, func(string) string { return "" }, strings.NewReader(""), io.Discard) == nil {
			t.Fatal(args)
		}
	}
}
