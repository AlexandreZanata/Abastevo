package exports

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-FIS-254. The days of one package: the first day inside and the first day after.
func TestLeanContractArchiveWindow(t *testing.T) {
	leancontract.Replay(t, "fis3/archive-window", func(c struct {
		Month string  `json:"month"`
		Day   *string `json:"day"`
	}) [2]string {
		request := map[string]string{"month": c.Month}
		if c.Day != nil {
			request["day"] = *c.Day
		}
		raw, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		w, err := parseWindow(raw)
		if _, refused := (ArchiveMonth{}).Canonical(raw); (refused == nil) != (err == nil) {
			t.Errorf("%s: the request says %v and the package %v", raw, refused, err)
		}
		if err != nil {
			return [2]string{}
		}
		return [2]string{w.since.Format(time.DateOnly), w.until.Format(time.DateOnly)}
	})
}

// The same limits and the same calls as Produce, without its documents.
func TestLeanContractArchivePackage(t *testing.T) {
	type out struct {
		Whole            bool
		Documents, Bytes int64
	}
	leancontract.Replay(t, "fis3/archive-package", func(parts []struct{ Documents, Bytes int }) out {
		sink, err := domain.NewSink(ArchiveMonth{}.Limits())
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range parts {
			for range part.Documents {
				_ = sink.CountRow()
			}
			if part.Bytes > 0 {
				_, _ = sinkWriter{sink}.Write(make([]byte, part.Bytes))
			}
		}
		file, err := sink.Result()
		if errors.Is(err, domain.ErrTooLarge) {
			return out{}
		} else if err != nil {
			t.Fatal(err)
		}
		return out{true, file.Rows, int64(len(file.Bytes))}
	})
}
