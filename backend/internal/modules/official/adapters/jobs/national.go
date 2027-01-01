package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
)

type nationalEdition struct {
	Start  string           `json:"start"`
	End    string           `json:"end"`
	Source string           `json:"source"`
	Digest string           `json:"sha256"`
	Prices map[string]int64 `json:"milliBRLPerLitre"`
}

var errIncomplete = errors.New("invalid or incomplete ANP national retail summary")

func readNationalRetailPrices(week source.WeekLinks, rows []anp.Row) (map[string]int64, error) {
	if !anp.IsSurveyWeek(week.Start, week.End) {
		return nil, errIncomplete
	}
	prices := map[string]int64{}
	for _, r := range rows {
		c := r.Cells
		name, known, _ := anpsource.ProductOf(anpsource.Summary, c["product"])
		fuel := kernel.Product(name)
		if !known || (fuel != kernel.GasolineRegular && fuel != kernel.Ethanol && fuel != kernel.DieselS10) {
			continue
		}
		first, _, _ := parseCollected(c["first_day"])
		last, _, _ := parseCollected(c["last_day"])
		unit, _ := anpsource.UnitOf(c["unit"])
		n, err := strconv.Atoi(strings.TrimSpace(c["stations"]))
		if err != nil || n <= 0 || unit != "L" || prices[name] != 0 || anpsource.Fold(c["country"]) != "BRASIL" || !first.Equal(week.Start) || !last.Equal(week.End) {
			return nil, errIncomplete
		}
		text := sourcePriceText(plainPrice(c["average"]))
		if exact, ok := admitFloatNoise(text); ok {
			text = exact
		}
		price, err := kernel.ParsePrice(fuel, kernel.Liter, text)
		bounds, ok := anpsource.PlausiblePrice(name)
		if err != nil || !ok || price.Milli < bounds.Min || price.Milli > bounds.Max {
			return nil, errIncomplete
		}
		prices[name] = price.Milli
	}
	if len(prices) != 3 {
		return nil, errIncomplete
	}
	return prices, nil
}

// Re-read the latest file even at the same URL. ANP can correct the bytes
// without updating a cache validator. Never combine workbooks.
func publishNational(ctx context.Context, root string, fetch *source.Fetcher, links []source.WeekLinks, now time.Time) error {
	// One probe per UTC schedule day across processes. Persist the attempt
	// before the network call, including failures and interrupted runs.
	dir := filepath.Join(root, "national")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	probe, err := os.OpenFile(filepath.Join(dir, ".probe"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer probe.Close()
	if err = syscall.Flock(int(probe.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); errors.Is(err, syscall.EWOULDBLOCK) {
		return nil
	} else if err != nil {
		return err
	}
	info, err := probe.Stat()
	if err != nil {
		return err
	}
	last := info.ModTime().UTC()
	now = now.UTC()
	if info.Size() > 0 && (last.Format(time.DateOnly) == now.Format(time.DateOnly) || now.Sub(last) < 12*time.Hour) {
		return nil
	}
	if _, err = probe.WriteAt([]byte{1}, 0); err != nil {
		return err
	}
	if err = os.Chtimes(probe.Name(), now, now); err != nil {
		return err
	}
	var current nationalEdition
	if raw, err := os.ReadFile(filepath.Join(dir, "weekly.json")); err == nil {
		_ = json.Unmarshal(raw, &current)
	} else if !os.IsNotExist(err) {
		return err
	}

	weeks := slices.Clone(links)
	slices.SortFunc(weeks, func(a, b source.WeekLinks) int { return b.End.Compare(a.End) })
	attempts := 0
	lastErr := errIncomplete
	for _, week := range weeks {
		if len(week.Summaries) == 0 || !anp.IsSurveyWeek(week.Start, week.End) || !week.End.Before(now.UTC().Truncate(24*time.Hour)) {
			continue
		}
		address := week.Summaries[0]
		if len(week.Summaries) > 1 {
			corrected, ok := lastCorrection(week.Summaries)
			if !ok {
				continue
			}
			address = corrected
		}
		// Only bootstrap may try one earlier file after an invalid workbook.
		if attempts == 2 || week.Start.Format(time.DateOnly) < current.Start || (attempts > 0 && current.Start == week.Start.Format(time.DateOnly)) {
			break
		}
		attempts++
		edition, err := readNational(ctx, *fetch, address, week, current)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if !errors.Is(err, errIncomplete) || current.Start != "" {
				return err
			}
			lastErr = err
			continue
		}
		return storeNational(root, edition)
	}
	return lastErr
}

func readNational(ctx context.Context, fetch source.Fetcher, address string, week source.WeekLinks, current nationalEdition) (nationalEdition, error) {
	limits := anp.DefaultLimits()
	limits.MaxCompressedBytes = 4 << 20
	limits.MaxUncompressedBytes = 32 << 20
	fetch.MaxBytes = limits.MaxCompressedBytes
	result, err := fetch.Fetch(ctx, address, "", "")
	if err != nil {
		return nationalEdition{}, err
	}
	defer result.Close()
	if result.SHA256 == current.Digest && address == current.Source && current.Start == week.Start.Format(time.DateOnly) && current.End == week.End.Format(time.DateOnly) && len(current.Prices) == 3 {
		return current, nil
	}
	raw, err := os.ReadFile(result.Path)
	if err != nil {
		return nationalEdition{}, err
	}
	rows, err := (anp.Parser{Limits: limits}).NationalRows(raw)
	if err != nil {
		return nationalEdition{}, errIncomplete
	}
	prices, err := readNationalRetailPrices(week, rows)
	if err != nil {
		return nationalEdition{}, err
	}
	return nationalEdition{week.Start.Format(time.DateOnly), week.End.Format(time.DateOnly), address, result.SHA256, prices}, nil
}

// Lock the directory across the compare and rename. Readers always open one
// whole edition, even during a second worker's retry or a failed write.
func storeNational(root string, n nationalEdition) error {
	dir := filepath.Join(root, "national")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	lock, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	dest := filepath.Join(dir, "weekly.json")
	raw, err := os.ReadFile(dest)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var current nationalEdition
	if json.Unmarshal(raw, &current) == nil && current.Start > n.Start {
		return nil
	}
	body, err := json.Marshal(n)
	if err != nil {
		return err
	}
	if bytes.Equal(raw, body) {
		return nil
	}
	f, err := os.CreateTemp(dir, ".weekly-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(body); err == nil {
		err = f.Chmod(0644)
	}
	if closed := f.Close(); err != nil {
		return err
	} else if closed != nil {
		return closed
	}
	return os.Rename(f.Name(), dest)
}
