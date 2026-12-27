package main

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	evidencestorage "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage/storagetest"
	evidencedomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
	helpdeskdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
	exportdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	stationdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// storageEnv has the settings of the copy Job: the own storage, reached
// inside, and the candidate.
func storageEnv(own, external *storagetest.Bucket) map[string]string {
	vars := map[string]string{}
	if own != nil {
		maps.Copy(vars, map[string]string{
			"ANPFUEL_R2_ENDPOINT": own.URL, "ANPFUEL_R2_BUCKET": storagetest.Name, "ANPFUEL_R2_REGION": storagetest.Region,
			"ANPFUEL_R2_ACCESS_KEY_ID": storagetest.AccessKey, "ANPFUEL_R2_SECRET_ACCESS_KEY": storagetest.SecretKey,
		})
	}
	if external != nil {
		maps.Copy(vars, map[string]string{
			"ANPFUEL_STORAGE_ENDPOINT": external.URL, "ANPFUEL_STORAGE_BUCKET": storagetest.Name, "ANPFUEL_STORAGE_REGION": storagetest.Region,
			"ANPFUEL_STORAGE_ACCESS_KEY_ID": storagetest.AccessKey, "ANPFUEL_STORAGE_SECRET_ACCESS_KEY": storagetest.SecretKey,
		})
	}
	return vars
}

func storageCommand(t *testing.T, vars map[string]string, args ...string) (string, error) {
	t.Helper()
	t.Cleanup(func() { _ = evidencestorage.UseInternalEndpoint("", "") })
	var out bytes.Buffer
	err := runStorage(context.Background(), args, func(name string) string { return vars[name] }, &out)
	said := out.String()
	if err != nil {
		said += err.Error()
	}
	for _, private := range []string{storagetest.AccessKey, storagetest.SecretKey, "X-Amz-"} {
		if strings.Contains(said, private) {
			t.Errorf("%v prints %q:\n%s", args, private, said)
		}
	}
	return out.String(), err
}

func TestStorageCheckSaysEachStepAndFailsWhenOneFails(t *testing.T) {
	good := (&storagetest.Bucket{Expires: []string{"q/", "f/", "org/", "claims/", "training/", "helpdesk-q/"}, Encryption: "AES256"}).Start(t)
	out, err := storageCommand(t, storageEnv(nil, good), "check")
	if err != nil || strings.Count(out, "\nok ") != 10 || !strings.Contains(out, storagetest.Name) || !strings.Contains(out, storagetest.Region) || len(good.Files()) != 0 {
		t.Errorf("%v\n%s", err, out)
	}
	quiet := (&storagetest.Bucket{}).Start(t)
	if out, err = storageCommand(t, storageEnv(nil, quiet), "check"); err != nil || strings.Count(out, "\nlook ") != 3 {
		t.Errorf("%v\n%s", err, out)
	}
	open := (&storagetest.Bucket{PublicFiles: true}).Start(t)
	if out, err = storageCommand(t, storageEnv(nil, open), "check"); err == nil || !strings.Contains(out, "\nFAIL refuse strangers: THE BUCKET IS PUBLIC") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestStorageCopyEndsWellOnlyWhenBothSidesAreEqual(t *testing.T) {
	own, external := (&storagetest.Bucket{}).Start(t), (&storagetest.Bucket{}).Start(t)
	own.Store("driver-photos/one.jpg", "one")
	own.Store("helpdesk/two", "two")
	vars := storageEnv(own, external)

	out, err := storageCommand(t, vars, "copy", "--dry-run")
	if err == nil || !strings.Contains(err.Error(), "2 missing, 0 different, 0 extra") || len(external.Files()) != 0 || strings.Contains(out, "one.jpg") {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if out, err = storageCommand(t, vars, "copy", "--dry-run", "--keys"); err == nil || !strings.Contains(out, "missing driver-photos/one.jpg\n") {
		t.Errorf("names: %v\n%s", err, out)
	}
	out, err = storageCommand(t, vars, "copy")
	if err != nil || !strings.Contains(out, "0 missing, 0 different, 0 extra") || !maps.Equal(own.Files(), external.Files()) {
		t.Fatalf("copy: %v\n%s", err, out)
	}
	for _, prefix := range []string{"driver-photos/", "helpdesk/", "total"} {
		if !strings.Contains(out, "\n"+prefix+" ") {
			t.Errorf("no line for %s:\n%s", prefix, out)
		}
	}
	// A photo that its owner removed after an earlier copy.
	own.Remove("driver-photos/one.jpg")
	if out, err = storageCommand(t, vars, "copy"); err == nil || !strings.Contains(err.Error(), "1 extra") || !strings.Contains(err.Error(), "empty the target") {
		t.Errorf("extra: %v\n%s", err, out)
	}
	if own.Requests(http.MethodPut)+own.Requests(http.MethodDelete)+external.Requests(http.MethodDelete) != 0 {
		t.Error("the copy wrote to the source or deleted a file")
	}
	// The way back.
	own.Remove("helpdesk/two")
	external.Remove("driver-photos/one.jpg")
	if out, err = storageCommand(t, vars, "copy", "--reverse"); err != nil || own.Files()["helpdesk/two"].Body != "two" || external.Requests(http.MethodPut) != 2 {
		t.Errorf("way back: %v\n%s", err, out)
	}
	// Nothing about the files that were not compared may look like a result.
	external.Before(func(*http.Request) int { return http.StatusForbidden })
	if out, err = storageCommand(t, vars, "copy"); err == nil || !strings.Contains(err.Error(), "ended early") || strings.Contains(out, "missing") {
		t.Errorf("a refused copy: %v\n%s", err, out)
	}
}

// While the API is stopped its relay is too, so the own storage answers only
// at its internal address, for the public name of the signatures.
func TestStorageCopyReachesTheOwnStorageInside(t *testing.T) {
	own, external := (&storagetest.Bucket{}).Start(t), (&storagetest.Bucket{}).Start(t)
	own.Store("driver-photos/one.jpg", "one")
	settings := func(b *storagetest.Bucket) *config.R2Config {
		return &config.R2Config{Endpoint: b.URL, Bucket: storagetest.Name, Region: storagetest.Region,
			AccessKeyID: storagetest.AccessKey, SecretAccessKey: storagetest.SecretKey}
	}
	inside := settings(own)
	inside.Endpoint, inside.InternalEndpoint = "https://photos.example.invalid", own.URL
	t.Cleanup(func() { _ = evidencestorage.UseInternalEndpoint("", "") })
	var out bytes.Buffer
	if err := copyStorage(context.Background(), inside, settings(external), copyFlags{}, &out); err != nil || len(external.Files()) != 1 {
		t.Errorf("%v\n%s", err, out.String())
	}
}

func TestStorageCommandsRefuseToGuess(t *testing.T) {
	own, external := (&storagetest.Bucket{}).Start(t), (&storagetest.Bucket{}).Start(t)
	half := storageEnv(own, external)
	delete(half, "ANPFUEL_STORAGE_REGION")
	for name, tc := range map[string]struct {
		vars map[string]string
		args []string
		text string
	}{
		"no command":             {storageEnv(own, external), nil, "usage"},
		"another command":        {storageEnv(own, external), []string{"delete"}, "usage"},
		"a check with more":      {storageEnv(own, external), []string{"check", "now"}, "usage"},
		"a copy with more":       {storageEnv(own, external), []string{"copy", "now"}, "usage"},
		"a check without target": {storageEnv(own, nil), []string{"check"}, "ANPFUEL_STORAGE_"},
		"a copy without target":  {storageEnv(own, nil), []string{"copy"}, "ANPFUEL_STORAGE_"},
		"a copy without source":  {storageEnv(nil, external), []string{"copy"}, "ANPFUEL_R2_"},
		"half of the settings":   {half, []string{"copy"}, "ANPFUEL_STORAGE_REGION"},
	} {
		if out, err := storageCommand(t, tc.vars, tc.args...); err == nil || !strings.Contains(err.Error(), tc.text) {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
	if len(own.Files())+len(external.Files())+own.Requests(http.MethodGet)+external.Requests(http.MethodGet) != 0 {
		t.Error("a refused command sent a request")
	}
}

// A file larger than the copy accepts would stop the switch.
func TestStorageCopyTakesTheLargestFileOfEveryModule(t *testing.T) {
	largest := slices.Max([]int64{evidencedomain.MaxUploadBytes, helpdeskdomain.MaxRecordingBytes, exportdomain.MaxBytes, stationdomain.MaxProofBytes})
	if evidencestorage.MaxFileBytes < largest {
		t.Errorf("a file may have %d bytes and the copy takes %d", largest, evidencestorage.MaxFileBytes)
	}
}
