package application_test

import (
	"errors"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/domain"
	media "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgmedia/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Emp2Document.lean. The row
// is the compare-and-set of the fake; the same one in SQL has its own tests.
func TestLeanEmp2DocumentCheck(t *testing.T) {
	type row struct {
		State    domain.State
		Reason   app.Reason
		Revision int64
	}
	type in struct {
		Row, Seen                         row
		Abandoned, Writes, Removes, Final bool
		Fetch, Inspection                 string
	}
	type out struct {
		Row     row
		State   domain.State
		Reason  app.Reason
		Error   string
		Removed bool
	}
	outage := errors.New("synthetic outage")
	failures := map[string]error{"same": nil, "differs": nil, "edited": nil, "other-type": nil, "outage": outage,
		"too-large": media.ErrTooLarge, "integrity": media.ErrIntegrity, "unsafe": media.ErrUnsafe, "unsupported": media.ErrUnsupported}
	leancontract.Replay(t, "emp2/document-check", func(c in) out {
		check, repository, objects, inspector := checker(c.Seen.State, c.Seen.Revision)
		repository.subject.Reason, repository.subject.Abandoned = c.Seen.Reason, c.Abandoned
		repository.race = func(now *app.Subject) {
			now.State, now.Reason, now.Revision = c.Row.State, c.Row.Reason, c.Row.Revision
		}
		if !c.Writes {
			repository.settleErr = outage
		}
		if !c.Removes {
			objects.deleteErr = outage
		}
		objects.getErr, inspector.err, inspector.edit = failures[c.Fetch], failures[c.Inspection], c.Inspection == "edited"
		if c.Fetch == "differs" {
			objects.raw[0] ^= 1
		}
		if c.Inspection == "other-type" {
			inspector.mime = "image/png"
		}
		told, err := check.Converge(t.Context(), scope(t), docID, c.Final)
		got := out{State: told.State, Reason: told.Reason, Removed: objects.delete == 1 && objects.deleteErr == nil}
		switch {
		case errors.Is(err, app.ErrRetry):
			got.Error = "RETRY"
		case errors.Is(err, app.ErrNotDue):
			got.Error = "NOT_DUE"
		case err != nil:
			t.Fatal(err)
		}
		// Nothing was written when the check never came to the settlement.
		got.Row = c.Row
		if repository.race == nil {
			got.Row = row{repository.subject.State, repository.subject.Reason, repository.subject.Revision}
		}
		return got
	})
}

func TestLeanEmp2UploadPermission(t *testing.T) {
	type in struct {
		Storage domain.State
		Now     int64
	}
	type out struct {
		Granted bool
		Until   int64
	}
	declared := view(domain.Uploading).CreatedAt
	leancontract.Replay(t, "emp2/upload-permission", func(c in) out {
		tokens := &fakeTokens{}
		documents := service(&fakeRepository{created: view(c.Storage)}, &fakeMedia{}, tokens)
		documents.Now = func() time.Time { return declared.Add(time.Duration(c.Now) * time.Second) }
		created, err := documents.Create(t.Context(), scope(t), actor(), command())
		if err != nil {
			t.Fatal(err)
		}
		if created.Upload == nil {
			return out{}
		}
		return out{Granted: true, Until: int64(created.Upload.ExpiresAt.Sub(declared) / time.Second)}
	})
}
