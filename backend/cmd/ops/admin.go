package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

const adminUsage = `ops admin commands
  keygen
  accounts [--q alias-or-uuid] [--status active|suspended|deleted] [--access granted|paid|none]
  account --account <uuid>
  grants [--tier PRO|CONTRIBUTOR|ENTERPRISE] [--state ACTIVE|REVOKED]
  grant --account <uuid> --days <1..1825> --reason <reference> [--replace <current-grant-uuid>]
  revoke --grant <uuid> --reason <reference>
  audit [--action <action>] [--target-id <id>]
  overview [--days <1..400>]
  usage [--days <1..400>]
  affiliates [--live=false] [--after <code>]
  affiliate-set --account <uuid> --code <code> --bps <1..10000> --status active|suspended
      --revision <expected, 0 for create> --reason <reference> (requires enabled program)

accounts, grants and audit accept --limit <1..100> and --cursor <token>.
Supply the admin key on stdin through a pipe inside the API container.
With a second factor, add its code as a second line of the same pipe.
Use --via-origin for the configured HTTPS origin instead of loopback.
Use a non-personal reason of 10 to 500 characters. Keep private output secure.
keygen runs offline and prints a new secret exactly once`

func runAdmin(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(adminUsage)
	}
	switch args[0] {
	case "help", "-h", "--help":
		_, err := fmt.Fprintln(out, adminUsage)
		return err
	case "keygen":
		if len(args) != 1 {
			return errors.New(adminUsage)
		}
	default:
		return runAdminClient(args, os.Getenv, os.Stdin, out)
	}
	// Offline key ceremony. The raw key and hash go only to stdout (ADM-02).
	raw := make([]byte, admindomain.KeyRandom)
	if _, err := rand.Read(raw); err != nil {
		return errors.New("admin key generation failed")
	}
	key := admindomain.KeyPrefix + base64.RawURLEncoding.EncodeToString(raw)
	if !admindomain.ValidKey(key) {
		return errors.New("admin key generation failed")
	}
	if _, err := fmt.Fprintf(out, "key=%s\nsha256=%s\n", key, admindomain.HashKey(key)); err != nil {
		return errors.New("admin key output failed")
	}
	return nil
}
