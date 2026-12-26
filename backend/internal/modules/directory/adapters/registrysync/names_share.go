package registrysync

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// NamesSource is the trade names of the Federal Revenue in the health of the sources.
const NamesSource = "rfb-names"

const namesEmptied = "names-emptied"

// chooseNames returns the names for this edition: the new ones, or the ones of the
// last good edition when the share of stations with a trade name fell by more than
// 20%. A month without that field would leave every station without its name.
func (r *Runner) chooseNames(ctx context.Context, s *state, temp, path string) (string, error) {
	_, descriptor, err := readNameDescriptor(path)
	if err != nil {
		return "", err
	}
	at := slices.IndexFunc(descriptor.Inputs, func(pin namePin) bool { return pin.Source == "rfb" })
	if at < 0 {
		return path, nil
	}
	pin := descriptor.Inputs[at]
	verdict := Verdict{Source: NamesSource, Edition: editionText(r.Now(), pin.SHA256)}
	if month := monthOfNames.FindStringSubmatch(pin.Edition); month != nil {
		verdict.Edition = month[1] + " " + month[2][:12]
	}
	if s.Success != nil && s.Success.NameInputsHash != "" {
		dir, err := snapshotDir(r.Root, *s.Success)
		if err != nil {
			return "", err
		}
		last := filepath.Join(dir, "names", "manifest.json")
		fell, err := namesFell(dir, last, temp, path)
		if err != nil {
			return "", err
		}
		if fell {
			if err := verifyNameInputs(dir, s.Success.NameInputsHash); err != nil {
				return "", err
			}
			path, verdict.Held, verdict.Reason = last, true, namesEmptied
			r.event("stored_names_used")
		}
	}
	r.record(ctx, verdict)
	return path, nil
}

var monthOfNames = regexp.MustCompile(`^opencnpj-([0-9]{4}-[0-9]{2})-sha256:([0-9a-f]{64})$`)

// namesFell compares the shares of two editions. An edition without its report, or
// with a few stations, says nothing.
func namesFell(beforeDir, before, nowDir, now string) (bool, error) {
	stationsBefore, stationsNow := reportedStations(beforeDir), reportedStations(nowDir)
	if stationsBefore < comparableStations || stationsNow == 0 {
		return false, nil
	}
	filledBefore, err := filledNames(before)
	if err != nil {
		return false, err
	}
	filledNow, err := filledNames(now)
	if err != nil {
		return false, err
	}
	return filledNow*stationsBefore*100 < filledBefore*stationsNow*80, nil
}

func reportedStations(dir string) int {
	var report EditionReport
	raw, err := smallFile(filepath.Join(dir, "edition-report.json"), 128<<10)
	if err != nil || json.Unmarshal(raw, &report) != nil {
		return 0
	}
	return report.Rows
}

// filledNames counts the active companies with a trade name. The preparer leaves
// out one with a zero byte.
func filledNames(manifest string) (int, error) {
	_, descriptor, err := readNameDescriptor(manifest)
	if err != nil {
		return 0, err
	}
	filled := 0
	for _, pin := range descriptor.Inputs {
		if pin.Source != "rfb" {
			continue
		}
		file, err := os.Open(filepath.Join(filepath.Dir(manifest), pin.File))
		if err != nil {
			return 0, fmt.Errorf("names unavailable")
		}
		defer file.Close()
		lines := bufio.NewScanner(io.LimitReader(file, nameFileCap+1))
		lines.Buffer(make([]byte, 4096), 256<<10)
		for lines.Scan() {
			var row minimizedRFBName
			if json.Unmarshal(lines.Bytes(), &row) != nil {
				return 0, fmt.Errorf("invalid minimized name row")
			}
			if row.Active && strings.TrimSpace(row.Trade) != "" && !strings.Contains(row.Trade, "\x00") {
				filled++
			}
		}
		if lines.Err() != nil {
			return 0, fmt.Errorf("invalid minimized name row")
		}
	}
	return filled, nil
}
