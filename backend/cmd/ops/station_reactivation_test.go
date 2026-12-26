package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

const (
	reactivatedID   = "00000000-0000-4000-8000-000000000001"
	reactivatedCNPJ = "55881177000136"
)

func TestReactivateArguments(t *testing.T) {
	operator := func(string) string { return "ops-2" }
	got, err := parseStationReactivation([]string{"--station", strings.ToUpper(reactivatedID), "--reason", " wrong rows ", "--operator", "ops-1"}, operator)
	if want := (directory.ReactivationRequest{StationID: reactivatedID, Reason: "operator ops-1: wrong rows"}); err != nil || got != want {
		t.Errorf("%+v, %v", got, err)
	}
	got, err = parseStationReactivation([]string{"--cnpj", "55.881.177/0001-36", "--reason", "the ANP gave it back", "--against-registry", "revoked", "--apply"}, operator)
	if want := (directory.ReactivationRequest{CNPJ: reactivatedCNPJ, Reason: "operator ops-2: the ANP gave it back", Against: "revoked", Apply: true}); err != nil || got != want {
		t.Errorf("%+v, %v", got, err)
	}
	station := "--station " + reactivatedID
	for _, bad := range []string{
		"", "--reason mistake-of-the-registry", station, station + " --reason short", "--station nobody --reason mistake-of-the-registry",
		"--cnpj 55881177000100 --reason mistake-of-the-registry", station + " --cnpj " + reactivatedCNPJ + " --reason mistake-of-the-registry",
		station + " --reason mistake-of-the-registry extra", station + " --reason mistake-of-the-registry --against-registry authorized",
		station + " --reason " + strings.Repeat("x", 500), station + " --reason mistake-of-the-registry --force",
	} {
		if _, err := parseStationReactivation(strings.Fields(bad), operator); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	// The station and the reason are not enough without a person.
	err = run([]string{"directory", "reactivate", "--station", reactivatedID, "--reason", "mistake of the registry"}, func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "operator identity required") {
		t.Errorf("without an operator: %v", err)
	}
}

func TestReactivateReports(t *testing.T) {
	read := time.Date(2026, 1, 9, 8, 0, 0, 0, time.UTC)
	refused := application.RegistryWord{Says: "revoked", Source: "registry-csv", ReadAt: read}
	station := application.Reactivation{StationID: reactivatedID, Name: "POSTO SINTETICO", MunicipalityCode: "3550308", State: "SP", Status: "revoked"}
	with := func(word application.RegistryWord) application.Reactivation {
		out := station
		out.Registry = word
		return out
	}
	again := with(refused)
	again.LastAt, again.LastReason = read.AddDate(0, 0, 1), "operator op-9: earlier mistake"
	listed := again
	listed.Status = "active"
	for name, step := range map[string]struct {
		in         directory.ReactivationRequest
		answer     application.Reactivation
		err        error
		want, deny []string
	}{
		"a silent registry": {
			answer: station,
			want:   []string{reactivatedID + " POSTO SINTETICO, 3550308 SP", "status    revoked -> active", "says nothing", "Nothing changed", "ops directory reactivate --station " + reactivatedID + ` --operator <id> --reason "<why>" --apply`},
			deny:   []string{"WARNING", "--against-registry"},
		},
		"a registry that authorises": {
			answer: with(application.RegistryWord{Says: "authorized", Source: "dou-acts", ReadAt: read, Effective: read.AddDate(0, 0, -3)}),
			want:   []string{"authorized, by dou-acts, read 2026-01-09 08:00 UTC, in force since 2026-01-06", "Nothing changed"},
			deny:   []string{"WARNING", "--against-registry"},
		},
		"a registry that still refuses": {
			answer: again,
			want: []string{
				"revoked, by registry-csv, read 2026-01-09 08:00 UTC", "WARNING", "still says that this station is not authorised",
				"next edition or act that says so again takes it off the lists", "before    put back on 2026-01-10 08:00 UTC (operator op-9: earlier mistake)",
				`--reason "<why>" --against-registry revoked --apply`,
			},
		},
		"applied": {
			in: directory.ReactivationRequest{Apply: true, Against: "revoked"}, answer: with(refused),
			want: []string{"Put back", "status    revoked -> active", "WARNING", "admin.station.reactivate", "new map release"}, deny: []string{"Nothing changed", "<why>"},
		},
	} {
		var out bytes.Buffer
		err := reactivateStation(context.Background(), &out, fakeReactivation{step.answer, step.err}, step.in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		for _, want := range step.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%s does not say %q:\n%s", name, want, out.String())
			}
		}
		for _, deny := range step.deny {
			if strings.Contains(out.String(), deny) {
				t.Errorf("%s says %q:\n%s", name, deny, out.String())
			}
		}
	}
	for name, step := range map[string]struct {
		in     directory.ReactivationRequest
		answer application.Reactivation
		err    error
		want   string
	}{
		"listed":    {answer: listed, err: application.ErrStationListed, want: "active already (put back on 2026-01-10 08:00 UTC, operator op-9: earlier mistake); nothing changed"},
		"refuses":   {answer: with(refused), err: application.ErrRegistryRefuses, want: "says revoked (registry-csv, read 2026-01-09 08:00 UTC); nothing changed. Read the answer without --apply"},
		"differs":   {answer: with(application.RegistryWord{Says: "authorized", Source: "registry-csv", ReadAt: read}), err: application.ErrRegistryDiffers, want: "says authorized (registry-csv"},
		"silent":    {answer: station, err: application.ErrRegistryDiffers, want: "says nothing"},
		"other":     {answer: application.Reactivation{Status: "in review"}, err: application.ErrStatusUnknown, want: `"in review"; nothing changed`},
		"unclear":   {err: application.ErrUnclearStation, want: "use --station"},
		"no CNPJ":   {err: application.ErrStationWithoutCNPJ, want: "has no CNPJ now, so the registry could never take it off the lists again; nothing changed"},
		"not found": {err: application.ErrUnknownStation, want: "unknown station; nothing changed"},
		"copy":      {err: application.ErrReadOnlyCopy, want: "run the command on the primary server"},
	} {
		var out bytes.Buffer
		err := reactivateStation(context.Background(), &out, fakeReactivation{step.answer, step.err}, step.in)
		if !errors.Is(err, step.err) || !strings.Contains(err.Error(), step.want) || out.Len() != 0 {
			t.Errorf("%s: %v and %q, want %q", name, err, out.String(), step.want)
		}
	}
}

// A commit without an answer may have been written, so the command does not say
// that nothing changed.
func TestReactivateWithoutConfirmation(t *testing.T) {
	var out bytes.Buffer
	err := reactivateStation(context.Background(), &out, fakeReactivation{err: fmt.Errorf("%w: unexpected EOF", application.ErrNotConfirmed)}, directory.ReactivationRequest{Apply: true})
	if !errors.Is(err, application.ErrNotConfirmed) || strings.Contains(err.Error(), "nothing changed") || !strings.Contains(err.Error(), "without --apply") || out.Len() != 0 {
		t.Errorf("%v and %q", err, out.String())
	}
}

type fakeReactivation struct {
	answer application.Reactivation
	err    error
}

func (f fakeReactivation) ReactivateStation(context.Context, directory.ReactivationRequest, directory.AuditWriter) (application.Reactivation, error) {
	return f.answer, f.err
}
