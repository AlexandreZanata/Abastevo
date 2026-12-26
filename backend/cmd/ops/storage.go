package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os/signal"
	"slices"
	"syscall"
	"time"

	evidencestorage "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

const storageUsage = "usage: ops storage check | ops storage copy [--reverse] [--dry-run] [--keys]"

type copyFlags struct{ reverse, dryRun, keys bool }

// runStorage prepares the change of the private storage to an external service
// and back (docs/security/media-location-policy.md, B-BR-M07). It reads only
// the storage settings, opens no database and changes no setting. When it is
// stopped, a check still removes its own files and a copy can be repeated.
func runStorage(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	if len(args) == 0 || args[0] != "check" && args[0] != "copy" {
		return errors.New(storageUsage)
	}
	var options copyFlags
	flags := flag.NewFlagSet("storage "+args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if args[0] == "copy" {
		flags.BoolVar(&options.reverse, "reverse", false, "from the external service back to the own storage")
		flags.BoolVar(&options.dryRun, "dry-run", false, "only compare")
		flags.BoolVar(&options.keys, "keys", false, "print the name of each file that is not equal on both sides")
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return errors.New(storageUsage)
	}
	own, external, err := config.LoadStorages(getenv)
	if err != nil {
		return err
	}
	if external == nil {
		return errors.New("the external storage is not set: ANPFUEL_STORAGE_{ENDPOINT,BUCKET,REGION,ACCESS_KEY_ID,SECRET_ACCESS_KEY}")
	}
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if args[0] == "check" {
		return checkStorage(ctx, external, out)
	}
	if own == nil {
		return errors.New("the own storage is not set: ANPFUEL_R2_{ENDPOINT,BUCKET,REGION,ACCESS_KEY_ID,SECRET_ACCESS_KEY}")
	}
	return copyStorage(ctx, own, external, options, out)
}

func storageService(settings *config.R2Config, timeout time.Duration) evidencestorage.Service {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 8 // one for each file that a copy moves at a time
	return evidencestorage.Service{
		Endpoint: settings.Endpoint, Bucket: settings.Bucket, Region: settings.Region,
		Credentials: evidencestorage.Credentials{AccessKeyID: settings.AccessKeyID, SecretAccessKey: settings.SecretAccessKey},
		Client:      &http.Client{Timeout: timeout, Transport: transport},
	}
}

func checkStorage(ctx context.Context, external *config.R2Config, out io.Writer) error {
	fmt.Fprintf(out, "bucket %s, region %s, %s\n", external.Bucket, external.Region, external.Endpoint)
	words := map[evidencestorage.Level]string{evidencestorage.Passed: "ok  ", evidencestorage.Noted: "look", evidencestorage.Failed: "FAIL"}
	ready := evidencestorage.Check(ctx, storageService(external, 30*time.Second), func(f evidencestorage.Finding) {
		fmt.Fprintf(out, "%s %s: %s\n", words[f.Level], f.Step, f.Text)
	})
	if ctx.Err() != nil {
		return errors.New("the check was interrupted")
	}
	if !ready {
		return errors.New("this storage cannot hold the files of the product as it is")
	}
	fmt.Fprintln(out, "the storage can be used")
	return nil
}

func copyStorage(ctx context.Context, own, external *config.R2Config, options copyFlags, out io.Writer) error {
	// While the API is stopped its relay is too: the own storage answers inside.
	if err := evidencestorage.UseInternalEndpoint(own.Endpoint, own.InternalEndpoint); err != nil {
		return err
	}
	source, target := own, external
	if options.reverse {
		source, target = external, own
	}
	fmt.Fprintf(out, "from %s at %s\nto   %s at %s\n", source.Bucket, source.Endpoint, target.Bucket, target.Endpoint)
	var note func(state, key string)
	if options.keys {
		note = func(state, key string) { fmt.Fprintln(out, state, key) }
	}
	report, err := evidencestorage.Copy(ctx, storageService(source, 2*time.Minute), storageService(target, 2*time.Minute), options.dryRun, note)
	total := report.Total()
	if err != nil {
		fmt.Fprintf(out, "until then: %d copied, %d equal\n", total.Copied, total.Equal)
		return fmt.Errorf("the copy ended early and proves nothing: %w. Nothing was deleted. Run it again to continue; ops storage check explains a refusal", err)
	}
	const line = "%-15s %8v %8v %8v %10v %8v %14v\n"
	fmt.Fprintf(out, line, "prefix", "copied", "equal", "missing", "different", "extra", "bytes")
	print := func(name string, t evidencestorage.CopyTally) {
		fmt.Fprintf(out, line, name, t.Copied, t.Equal, t.Missing, t.Different, t.Extra, t.Bytes)
	}
	for _, prefix := range slices.Sorted(maps.Keys(report)) {
		print(prefix, report[prefix])
	}
	print("total", total)
	result := fmt.Sprintf("%d missing, %d different, %d extra", total.Missing, total.Different, total.Extra)
	switch {
	case total.Complete():
		fmt.Fprintln(out, result+": both sides have the same files")
		return nil
	case total.Different+total.Extra != 0:
		return fmt.Errorf("%s: do not switch. An extra file was deleted at the source after an earlier copy. While the target is not in use, empty the target and copy again", result)
	case options.dryRun:
		return fmt.Errorf("%s: a dry run copies nothing", result)
	}
	return fmt.Errorf("%s: do not switch. Run the copy again", result)
}
