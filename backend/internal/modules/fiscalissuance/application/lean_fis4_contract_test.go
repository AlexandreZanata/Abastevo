package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanFis4Journal struct {
	jobs  []int
	fates map[string]string
	pages [][]int
}

func (*leanFis4Journal) Family() string { return "LEAN" }

func (j *leanFis4Journal) Due(_ context.Context, after string, limit int) (out []ProcessJob, _ error) {
	org, _ := kernel.ParseOrgID(processOrg)
	scope, _ := kernel.NewOrgScope(org)
	page := []int{}
	for _, n := range j.jobs {
		id := fmt.Sprintf("%06d", n)
		if id > after && len(page) < limit {
			page = append(page, n)
			out = append(out, ProcessJob{Principal: Principal{Scope: scope}, OperationID: id, Ready: j.fates[id] != "waiting"})
		}
	}
	j.pages = append(j.pages, page)
	return out, nil
}

func (j *leanFis4Journal) Step(_ context.Context, job ProcessJob) (dispatch.State, error) {
	switch fate := j.fates[job.OperationID]; fate {
	case "conflict":
		return "", ErrConflict
	case "denied":
		return "", ErrLegalDenied
	case "forbidden":
		return "", ErrForbidden
	case "failed":
		return "", errors.New("private")
	default:
		return dispatch.State(fate), nil
	}
}

type leanFis4Leases struct{ fates map[string]string }

func (l leanFis4Leases) Take(_ context.Context, name string) (func(), bool, error) {
	if l.fates[name[len(name)-6:]] == "busy" {
		return nil, false, nil
	}
	return func() {}, true, nil
}

// Replays contracts/lean Fis4Operations.lean: one pass over every open attempt, page by page.
func TestLeanFis4OperatorProcess(t *testing.T) {
	type in struct {
		Jobs  []int
		Fates []string
		Batch int
	}
	type out struct {
		Pages  [][]int `json:"pages"`
		Counts []int   `json:"counts"`
	}
	leancontract.Replay(t, "fis4/operator-process", func(c in) out {
		j := &leanFis4Journal{jobs: c.Jobs, fates: map[string]string{}}
		for i, n := range c.Jobs {
			j.fates[fmt.Sprintf("%06s", strconv.Itoa(n))] = c.Fates[i]
		}
		p := newProcess(nil, &bytes.Buffer{})
		p.Journals, p.Leases, p.Batch = []ProcessJournal{j}, leanFis4Leases{j.fates}, c.Batch
		total, err := p.Once(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		n := total["LEAN"]
		return out{Pages: j.pages, Counts: []int{n.Seen, n.Waiting, n.Busy, n.Stepped, n.Refused, n.Failed,
			n.Matched, n.Rejected, n.Uncertain, n.Review}}
	})
}
