package domain_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Emp2Export.lean.

func TestLeanEmp2ExportState(t *testing.T) {
	type in struct{ From, To domain.State }
	leancontract.Replay(t, "emp2/export-state", func(c in) bool {
		if c.From.Terminal() && domain.CanTransition(c.From, c.To) {
			t.Errorf("%+v: a terminal state is left", c)
		}
		return domain.CanTransition(c.From, c.To)
	})
}

func TestLeanEmp2ExportSink(t *testing.T) {
	type op struct {
		Op    string
		Bytes int
	}
	type in struct {
		Rows, Bytes int64
		Ops         []op
	}
	type out struct {
		OK          bool
		Rows, Bytes int64
	}
	leancontract.Replay(t, "emp2/export-sink", func(c in) out {
		sink, err := domain.NewSink(domain.Limits{Rows: c.Rows, Bytes: c.Bytes, Duration: time.Second})
		if err != nil {
			t.Fatal(err)
		}
		refused := false
		for _, one := range c.Ops {
			text := bytes.Repeat([]byte("x"), one.Bytes)
			switch one.Op {
			case "write":
				_, err = sink.Write(text)
			case "row":
				err = sink.Row(text)
			default:
				err = sink.CountRow()
			}
			if refused && err == nil {
				t.Errorf("%+v: a write was accepted after a refusal", c)
			}
			refused = refused || err != nil
		}
		file, err := sink.Result()
		if errors.Is(err, domain.ErrTooLarge) != refused {
			t.Errorf("%+v: the refusal is lost: %v", c, err)
		}
		return out{OK: err == nil, Rows: file.Rows, Bytes: int64(len(file.Bytes))}
	})
}

func TestLeanEmp2ExportLimits(t *testing.T) {
	type in struct{ Rows, Bytes, Milliseconds int64 }
	leancontract.Replay(t, "emp2/export-limits", func(c in) bool {
		limits := domain.Limits{Rows: c.Rows, Bytes: c.Bytes, Duration: time.Duration(c.Milliseconds) * time.Millisecond}
		_, err := domain.NewSink(limits)
		if (err == nil) != (limits.Validate() == nil) {
			t.Errorf("%+v: the sink takes other limits", c)
		}
		return err == nil
	})
}

func TestLeanEmp2ExportCell(t *testing.T) {
	type out struct{ Written, Read string }
	leancontract.Replay(t, "emp2/export-cell", func(text string) out {
		return out{domain.InertText(text), domain.RecoverText(text)}
	})
}
