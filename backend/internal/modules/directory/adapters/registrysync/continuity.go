package registrysync

import (
	"encoding/json"
	"fmt"
	"path/filepath"
)

type EditionReport struct {
	Schema         string `json:"schema"`
	Rows           int    `json:"rows"`
	Added          int    `json:"added"`
	Changed        int    `json:"changed"`
	Missing        int    `json:"missing"`
	Unchanged      int    `json:"unchanged"`
	SetAside       int    `json:"set_aside"`
	SourceSHA256   string `json:"source_sha256"`
	PreviousSHA256 string `json:"previous_sha256,omitempty"`
}

// AnalyzeRegistryEdition compares an edition with the last good one, and refuses
// it with the reason that holds it. Missing means absent from this comparable
// source edition, never closed.
func AnalyzeRegistryEdition(previous, current string) (EditionReport, error) {
	report := EditionReport{Schema: "abastevo-registry-edition-v1"}
	path := filepath.Join(current, "registry.csv")
	now, err := readEdition(path)
	if err != nil {
		return report, err
	}
	report.Rows, report.SetAside = len(now.rows), now.aside
	report.SourceSHA256, err = fileHash(path, SourceCap)
	if err != nil {
		return report, err
	}
	var before edition
	if previous != "" {
		path = filepath.Join(previous, "registry.csv")
		before, err = readEdition(path)
		if err != nil {
			return report, fmt.Errorf("last registry edition unavailable: %v", err)
		}
		report.PreviousSHA256, err = fileHash(path, SourceCap)
		if err != nil {
			return report, err
		}
	}
	described := 0 // stations that say something else of themselves
	for id, hash := range now.rows {
		old, ok := before.rows[id]
		if !ok {
			report.Added++
			continue
		}
		if old.cells != hash.cells {
			report.Changed++
		} else {
			report.Unchanged++
		}
		if old.words != hash.words {
			described++
		}
	}
	for id := range before.rows {
		if _, ok := now.rows[id]; !ok {
			report.Missing++
		}
	}
	switch {
	case now.header != "":
		return report, Refusal{now.header}
	case now.aside*100 > now.input:
		return report, Refusal{quarantineShare}
	case len(now.rows)*100 < len(before.rows)*80:
		return report, Refusal{rowDrop}
	case len(before.rows) >= comparableStations && now.emptied(before):
		return report, Refusal{columnEmptied}
	case len(before.rows) >= comparableStations && described*100 > len(before.rows)*20:
		return report, Refusal{stationsChanged}
	}
	raw, _ := json.Marshal(report)
	err = atomicFile(current, "edition-report.json", append(raw, '\n'))
	return report, err
}

// ValidateRegistryAdmission lets a prepared edition go to the database when at
// most 1% of its lines were set aside: the wrong ones and the repeated ones. With
// more, up to all of them, the edition is refused; without a true count of them the
// preparation failed.
func ValidateRegistryAdmission(dir string) error {
	raw, err := smallFile(filepath.Join(dir, "manifest.json"), 1<<20)
	if err != nil {
		return err
	}
	var manifest struct {
		Counts map[string]struct{ Input, Accepted, Duplicates, Quarantined int }
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return fmt.Errorf("registry admission manifest invalid")
	}
	counts, ok := manifest.Counts["registry-13col"]
	if !ok || counts.Input <= 0 || counts.Input > 500000 || counts.Accepted < 0 || counts.Accepted > counts.Input || counts.Duplicates < 0 || counts.Duplicates > counts.Input || counts.Quarantined < 0 || counts.Quarantined > counts.Input ||
		counts.Accepted+counts.Duplicates+counts.Quarantined != counts.Input {
		return fmt.Errorf("registry quarantine/completeness requires review")
	}
	if (counts.Quarantined+counts.Duplicates)*100 > counts.Input {
		return Refusal{quarantineShare}
	}
	return nil
}
