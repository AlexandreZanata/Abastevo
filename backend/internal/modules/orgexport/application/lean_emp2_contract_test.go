package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/Emp2Access.lean.
func TestLeanEmp2ExportableRead(t *testing.T) {
	leancontract.Replay(t, "emp2/exportable-read", app.ExportableRead)
}

// The two models below are in contracts/lean/Abastevo/Rules/Emp2Export.lean.

// One attempt of the worker over the job and the store of the fakes. The
// lease is taken away after the claim when the case says so.
func TestLeanEmp2ExportBuild(t *testing.T) {
	type in struct {
		Number                                int
		Registered, Deletes, Lease, Publishes bool
		Rights, Made, Previous, Put           string
	}
	type out struct {
		State    domain.State
		Failure  domain.FailureCode
		Answer   string
		Old, New bool
	}
	outage := errors.New("synthetic outage")
	leancontract.Replay(t, "emp2/export-build", func(c in) out {
		scope, _, store, objects, format, worker := workerFixture(t, `{}`)
		store.claim.Attempts, store.stealLease = c.Number-1, !c.Lease
		fresh, raw := fileObject(t, scope, id(50), 3)
		other, otherRaw := fileObject(t, scope, id(50), 1)
		freshKey, _ := fresh.Key(scope)
		otherKey, _ := other.Key(scope)
		objects.stored = map[string][]byte{}
		switch c.Previous {
		case "same":
			store.provisional, objects.stored[freshKey] = &fresh, raw
		case "other":
			store.provisional, objects.stored[otherKey] = &other, otherRaw
		}
		if !c.Registered {
			store.claim.Kind = "test.unknown_rows"
		}
		store.rightsErr = map[string]error{"lost": app.ErrRightsLost, "outage": outage}[c.Rights]
		format.err = map[string]error{"rights-lost": app.ErrRightsLost, "error": outage}[c.Made]
		if c.Made == "too-large" {
			store.claim.Limits.Rows = 2
		}
		if !c.Deletes {
			objects.deleteErr = outage
		}
		objects.putErr = map[string]error{"mismatch": domain.ErrIntegrity, "error": outage}[c.Put]
		if !c.Publishes {
			store.publishErr = outage
		}
		err := worker.Build(t.Context(), scope, id(50))
		got := out{State: store.state, Failure: store.failure}
		_, got.Old = objects.stored[otherKey]
		_, got.New = objects.stored[freshKey]
		if errors.Is(err, app.ErrBusy) {
			got.Answer = "busy"
		} else if err != nil {
			got.Answer = "retry"
		}
		if (store.published != nil) != (store.state == domain.Ready) {
			t.Errorf("%+v: published %v in the state %s", c, store.published, store.state)
		}
		return got
	})
}

func TestLeanEmp2ExportDelivery(t *testing.T) {
	type in struct {
		Opens, Link, LinkAfter, Stored, Recorded bool
		First, Again                             string
	}
	type out struct {
		Told  string
		Lines int
	}
	refusals := map[string]error{"not-ready": app.ErrNotReady, "expired": app.ErrExpired, "not-found": app.ErrNotFound}
	leancontract.Replay(t, "emp2/export-delivery", func(c in) out {
		ctx, scope, actor, decision, _, repository, objects, tokens, recorder, service, object, _ := serviceFixture(t, app.ActionRead)
		repository.deliverErr = []error{refusals[c.First], refusals[c.Again]}
		if c.Again == "other-file" {
			later, _ := fileObject(t, scope, object.ExportID, 1)
			service.Repository = changingRepository{fakeRepository: repository, calls: new(int), later: later}
		}
		if !c.Recorded {
			recorder.err = errors.New("synthetic outage")
		}
		if !c.Stored {
			service.Objects = tamperedObjects{objects}
		}
		service.Tokens = &expiringTokens{fakeTokens: tokens, valid: []bool{c.Link, c.LinkAfter}}
		var err error
		if c.Opens {
			var content app.Content
			if content, err = service.Open(ctx, scope, actor, decision, object.ExportID, "synthetic-capability:"+id(60)); err != nil && content.Bytes != nil {
				t.Errorf("%+v: bytes with a refusal", c)
			}
		} else {
			var capability app.Capability
			if capability, err = service.Access(ctx, scope, actor, decision, object.ExportID); err != nil && capability.Token != "" {
				t.Errorf("%+v: a capability with a refusal", c)
			}
		}
		got := out{Told: "served", Lines: len(recorder.records)}
		switch {
		case errors.Is(err, app.ErrUnavailable):
			got.Told = "unavailable"
		case err != nil:
			for told, refusal := range refusals {
				if errors.Is(err, refusal) {
					got.Told = told
				}
			}
		}
		return got
	})
}

// tamperedObjects gives other bytes and no refusal, so only the check of the service can stop them.
type tamperedObjects struct{ *fakeObjects }

func (o tamperedObjects) Get(ctx context.Context, scope kernel.OrgScope, object domain.Object) ([]byte, error) {
	raw, err := o.fakeObjects.Get(ctx, scope, object)
	if err == nil {
		raw = append([]byte("X"), raw[1:]...)
	}
	return raw, err
}

// changingRepository answers another file from the second check on.
type changingRepository struct {
	*fakeRepository
	calls *int
	later domain.Object
}

func (r changingRepository) Deliverable(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member, exportID string, formats app.Registry) (domain.Object, error) {
	object, err := r.fakeRepository.Deliverable(ctx, scope, actor, member, exportID, formats)
	if *r.calls++; *r.calls > 1 && err == nil {
		return r.later, nil
	}
	return object, err
}

// expiringTokens answers each verification of a link in its order.
type expiringTokens struct {
	*fakeTokens
	valid []bool
}

func (k *expiringTokens) Verify(scope kernel.OrgScope, r app.Requester, o domain.Object, token string, now time.Time) (string, error) {
	valid := k.valid[0]
	k.valid = k.valid[1:]
	if !valid {
		return "", errors.New("synthetic refusal")
	}
	return k.fakeTokens.Verify(scope, r, o, token, now)
}
