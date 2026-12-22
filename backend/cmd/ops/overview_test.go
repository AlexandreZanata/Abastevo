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

// BUC-USAGE-03. A single row for a segment can look like a daily total.
func TestPlayImportRejectsSegmentedDimensionsAndRepeatedEmptyDates(t *testing.T) {
	const header = "Date,Package Name,Daily Device Installs"
	const day = "2026-12-01,com.abastevo,"
	for _, dimension := range []string{"App Version Code", "Carrier", "Country", "Device", "Language", "Android OS Version", "OS Version", " Country/Region ", "device"} {
		t.Run(dimension, func(t *testing.T) {
			raw := header + "," + dimension + "\r\n" + day + "5,segment\r\n"
			if rows, err := playDays([]byte(raw), "202612"); err == nil || rows != nil {
				t.Error("accepted segmented rows as totals")
			}
		})
	}
	for _, value := range []string{"", "3"} {
		raw := header + "\n" + day + " \n" + day + value + "\n2026-12-02,com.abastevo,4\n"
		if rows, err := playDays([]byte(raw), "202612"); err == nil || rows != nil {
			t.Error("accepted a second row after a missing count")
		}
	}
}

func TestPlayImportCheckPreservesOverviewMetrics(t *testing.T) {
	raw := "Date,Package Name,Current Device Installs,Installs on active devices,Daily Device Installs,Daily Device Uninstalls,Daily Device Upgrades,Current User Installs,Total User Installs,Daily User Installs,Daily User Uninstalls,Future Metric\r\n" +
		"2026-12-01,com.abastevo,8,8,4,1,3,6,8,5,2,0\r\n"
	var output strings.Builder
	if err := runOverview([]string{"play-import", "--check", "--operator", "owner", "--month", "202612"}, func(string) string { return "" }, strings.NewReader(raw), &output); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(output.String()); got != `{"checked":"202612","days":1,"device_installs":4}` {
		t.Fatalf("unexpected check result: %s", got)
	}
}

// The unsegmented export currently spells the package column "Package name".
// Accept that spelling and the older title case, never two package columns.
func TestPlayImportCurrentExportHeader(t *testing.T) {
	data := "Date,Package name,Daily Device Installs,Daily Device Uninstalls,Daily Device Upgrades,Total User Installs,Daily User Installs,Daily User Uninstalls,Active Device Installs,Install events,Update events,Uninstall events\r\n" +
		"2026-01-03,com.abastevo,2,0,1,5,1,0,4,3,1,0\r\n"
	encoded, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	observed, err := playDays(encoded, "202601")
	if err != nil || len(observed) != 1 || observed["2026-01-03"] != 2 {
		t.Fatal(err, observed)
	}
	for _, invalid := range []string{
		strings.Replace(data, "com.abastevo", "other", 1),
		strings.Replace(data, "Install events", "Package Name", 1),
	} {
		if _, err := playDays([]byte(invalid), "202601"); err == nil {
			t.Fatal("ambiguous or foreign package accepted")
		}
	}
}
