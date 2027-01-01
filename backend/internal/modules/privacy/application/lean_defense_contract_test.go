package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/DefenseExport.lean.

// B-BR-EXP-02 and 05: what the owner reads, what leaves and what the job builds are asked of the same row at the
// same moment.
func TestLeanDefenseExportState(t *testing.T) {
	type in struct {
		Status           string
		Asked, Stop, Now int64
		Parts            int
	}
	type out struct {
		Shown    string
		Expired  bool
		Download string
		Built    bool
		Until    int64
	}
	at := func(seconds int64) time.Time { return time.Unix(1_800_000_000+seconds, 0).UTC() }
	leancontract.Replay(t, "defense/export-state", func(c in) out {
		store := &fakeAccountExports{request: domain.AccountExport{ID: "export-1", AccountID: "account-1",
			Status: c.Status, RequestedAt: at(c.Asked), ExpiresAt: at(c.Stop), Chunks: c.Parts}}
		p := AccountExportPorts{Clock: func() time.Time { return at(c.Now) }, Store: store,
			NewID:  func() (string, error) { return "attempt-1", nil },
			Source: &fakeSource{rows: map[string]int{"profile.account": 1}}}
		shown, expired, err := AccountExportStatus(t.Context(), p, "account-1", "export-1")
		if err != nil {
			t.Fatal(err)
		}
		got := out{Shown: shown.Status, Expired: expired}
		switch _, err := OpenAccountExport(t.Context(), p, "account-1", "export-1"); {
		case err == nil:
			got.Download = "sent"
		case errors.Is(err, domain.ErrBadState):
			got.Download = "not-ready"
		case errors.Is(err, domain.ErrExpired):
			got.Download = "gone"
		default:
			t.Fatal(err)
		}
		if err := BuildAccountExport(t.Context(), p, "export-1"); err != nil {
			t.Fatal(err)
		}
		got.Built, got.Until = store.finished, store.request.ExpiresAt.Unix()-at(0).Unix()
		if got.Built != (len(store.chunks) > 0) {
			t.Errorf("%+v: finished %v with %d parts", c, got.Built, len(store.chunks))
		}
		return got
	})
}

// B-BR-EXP-04.
func TestLeanDefenseExportParts(t *testing.T) {
	leancontract.Replay(t, "defense/export-parts", func(texts []int) []int {
		store := &fakeAccountExports{}
		w := &partWriter{ctx: t.Context(), store: store, sum: sha256.New()}
		var whole bytes.Buffer
		for i, length := range texts {
			// Another letter for each text shows a part that is out of place.
			text := strings.Repeat(string(rune('a'+i%26)), length)
			whole.WriteString(text)
			if err := w.text(text); err != nil {
				t.Fatal(err)
			}
			if w.buffer.Len() >= domain.AccountExportChunkBytes {
				t.Errorf("%d bytes wait in memory", w.buffer.Len())
			}
		}
		if err := w.flush(); err != nil {
			t.Fatal(err)
		}
		lengths := []int{}
		for _, part := range store.chunks {
			lengths = append(lengths, len(part))
		}
		if !bytes.Equal(bytes.Join(store.chunks, nil), whole.Bytes()) || w.size != int64(whole.Len()) || w.seq != len(lengths) {
			t.Errorf("%v: the parts are not the document", texts)
		}
		return lengths
	})
}

// leanRows gives entries of the asked lengths in keyset pages.
type leanRows []int

func (leanRows) Sections() []AccountSection { return nil }

func (r leanRows) Page(_ context.Context, _, _, _ string, after []string, limit int) ([]json.RawMessage, []string, error) {
	start := 0
	if after != nil {
		start, _ = strconv.Atoi(after[0])
	}
	var rows []json.RawMessage
	for _, length := range r[start:min(start+limit, len(r))] {
		rows = append(rows, json.RawMessage(strings.Repeat("7", length)))
	}
	return rows, []string{strconv.Itoa(start + len(rows))}, nil
}

// B-BR-EXP-10. An entry has no comma of its own, so the commas count the entries.
func TestLeanDefenseExportList(t *testing.T) {
	type in struct {
		Used int64
		Runs [][2]int
	}
	type out struct {
		Kept int
		Used int64
		Cut  bool
	}
	leancontract.Replay(t, "defense/export-list", func(c in) out {
		var rows leanRows
		for _, run := range c.Runs {
			for range run[0] {
				rows = append(rows, run[1])
			}
		}
		store := &fakeAccountExports{}
		w := &partWriter{ctx: t.Context(), store: store, sum: sha256.New(), size: c.Used}
		cut, err := writeAccountList(t.Context(), rows, w, "section", "list")
		if err != nil {
			t.Fatal(err)
		}
		used := w.size + int64(w.buffer.Len())
		if err := w.flush(); err != nil {
			t.Fatal(err)
		}
		written := bytes.Join(store.chunks, nil)
		kept := bytes.Count(written, []byte(","))
		if len(written) > 0 {
			kept++
		}
		return out{kept, used, cut}
	})
}
