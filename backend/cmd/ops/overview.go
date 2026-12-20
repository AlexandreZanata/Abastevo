package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	migrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/adapters/playreport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"golang.org/x/text/encoding/unicode"
)

var errReport = errors.New("invalid Play installs overview, expected com.abastevo daily device totals")

const reportLimit = 2 << 20

func playDays(raw []byte, month string) (map[string]int64, error) {
	if len(raw) == 0 || len(raw) > reportLimit {
		return nil, errReport
	}
	if bytes.HasPrefix(raw, []byte{255, 254}) || bytes.HasPrefix(raw, []byte{254, 255}) {
		decoded, err := unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(raw)
		if err != nil {
			return nil, errReport
		}
		raw = decoded
	}
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return nil, errReport
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte{239, 187, 191})))
	header, err := r.Read()
	if err != nil {
		return nil, errReport
	}
	idx := map[string]int{}
	for i, h := range header {
		// Reject known breakdowns even when a segment happens to be the only
		// row for a day. Keep accepting new aggregate metric columns.
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "app version code", "carrier", "country", "country/region", "device", "language", "android os version", "os version":
			return nil, errReport
		}
		if h == "Package name" {
			h = "Package Name"
		}
		if _, ok := idx[h]; ok {
			return nil, errReport
		}
		idx[h] = i
	}
	for _, h := range []string{"Date", "Package Name", "Daily Device Installs"} {
		if _, ok := idx[h]; !ok {
			return nil, errReport
		}
	}
	out := map[string]int64{}
	seen := map[string]bool{}
	for {
		row, e := r.Read()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil || row[idx["Package Name"]] != "com.abastevo" {
			return nil, errReport
		}
		day := row[idx["Date"]]
		parsed, e := time.Parse(time.DateOnly, day)
		if e != nil || parsed.Format("200601") != month {
			return nil, errReport
		}
		if seen[day] {
			return nil, errReport
		}
		seen[day] = true
		v := strings.TrimSpace(row[idx["Daily Device Installs"]])
		if v == "" {
			continue
		}
		n, e := strconv.ParseUint(v, 10, 31)
		if e != nil {
			return nil, errReport
		}
		out[day] = int64(n)
	}
	if len(out) == 0 {
		return nil, errReport
	}
	return out, nil
}

func runOverview(args []string, getenv func(string) string, in io.Reader, out io.Writer) error {
	invalid := errors.New("use ops overview show, play-import or play-sync with an operator")
	if len(args) == 0 {
		return invalid
	}
	set := flag.NewFlagSet("overview", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	dryRun := set.Bool("check", false, "validate an import without writing")
	days := set.Int("days", 30, "daily window")
	operator := set.String("operator", "", "operator identifier")
	month := set.String("month", "", "YYYYMM")
	bucket := set.String("bucket", "", "Play reporting bucket")
	if set.Parse(args[1:]) != nil || set.NArg() != 0 || *days < 1 || *days > domain.MaxReportDays {
		return invalid
	}
	actor, err := resolveOperatorID(*operator, getenv)
	if err != nil || !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`).MatchString(actor) {
		return invalid
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var rows map[string]int64
	switch args[0] {
	case "show":
		if *dryRun || *month != "" || *bucket != "" {
			return invalid
		}
	case "play-import", "play-sync":
		if _, err = time.Parse("200601", *month); err != nil {
			return invalid
		}
		var raw []byte
		if args[0] == "play-import" {
			if *bucket != "" {
				return invalid
			}
			raw, err = io.ReadAll(io.LimitReader(in, reportLimit+1))
		} else {
			if *bucket == "" {
				return invalid
			}
			raw, err = playreport.Fetch(ctx, getenv("ANPFUEL_PLAY_SERVICE_ACCOUNT_FILE"), *bucket, *month)
		}
		if err != nil {
			return err
		}
		rows, err = playDays(raw, *month)
		if err != nil {
			return err
		}
	default:
		return invalid
	}
	if *dryRun && rows != nil {
		var total int64
		for _, n := range rows {
			total += n
		}
		return json.NewEncoder(out).Encode(map[string]any{"checked": *month, "days": len(rows), "device_installs": total})
	}
	pool, _, err := openPool(ctx)
	if err != nil {
		return errors.New("overview database unavailable")
	}
	defer pool.Close()
	store := adapters.Store{Pool: pool.Underlying()}
	if rows != nil {
		if err = store.Import(ctx, rows, actor, time.Now()); err != nil {
			return errors.New("play overview import refused")
		}
		return json.NewEncoder(out).Encode(map[string]any{"month": *month, "days": len(rows)})
	}
	check, err := migrate.NewChecker(migrations.Files)
	if err != nil {
		return errors.New("schema checker unavailable")
	}
	dashboard := application.Dashboard{Store: store, Now: time.Now, Schema: func(ctx context.Context) bool { return check.Check(ctx, pool.Underlying()) == nil }}
	report, err := dashboard.Report(ctx, *days)
	if err != nil {
		return errors.New("overview unavailable")
	}
	funnel, err := (application.Service{Store: store, Now: time.Now}).Report(ctx, *days)
	if err != nil {
		return errors.New("usage unavailable")
	}
	return json.NewEncoder(out).Encode(map[string]any{"overview": report, "usage": funnel, "pool_scope": "cli", "regions_source": "IP geolocation by DB-IP (https://db-ip.com/), adapted, CC BY 4.0"})
}
