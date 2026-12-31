package application

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanAuthority struct {
	principal Principal
	err       error
}

func (a leanAuthority) Verify(context.Context, Proof) (Principal, error) { return a.principal, a.err }

func TestLeanVehiclesWorkOwner(t *testing.T) {
	type in struct {
		Origin, Owner    string
		Signer           *[2]string
		Contributor, Key bool
	}
	leancontract.Replay(t, "vehicles/work-owner", func(c in) bool {
		authority := leanAuthority{err: errors.New("the signature is not valid")}
		if c.Signer != nil {
			authority = leanAuthority{principal: Principal{Owner: c.Signer[0], Origin: c.Signer[1]}}
		}
		if c.Contributor {
			authority.principal.Contributor = "someone"
		}
		if c.Key {
			authority.principal.KeyID = "key"
		}
		service := &CommandService{Authority: authority, Origin: c.Origin}
		_, err := service.authorize(context.Background(), Proof{}, c.Owner)
		if err != nil && !errors.Is(err, ErrSignedProof) {
			t.Fatal(err)
		}
		return err == nil
	})
}

// Every command and every reading of the diary goes through the check of the model above: with no signature, or with
// the one of another owner, no method of the service gets as far as the store, which does not exist here.
func TestLeanVehiclesNoMethodWithoutItsOwner(t *testing.T) {
	const owner, origin = "11111111-1111-4111-8111-111111111111", "https://api.example.test"
	stranger := Principal{Origin: origin, Contributor: "someone", KeyID: "key"}
	stranger.Owner = "22222222-2222-4222-8222-222222222222"
	refused := map[string]leanAuthority{
		"no signature":  {err: errors.New("the signature is not valid")},
		"another owner": {principal: stranger},
	}
	text, failure := reflect.TypeFor[string](), reflect.TypeFor[error]()
	for name, authority := range refused {
		service := reflect.ValueOf(&CommandService{Authority: authority, Origin: origin})
		if service.NumMethod() == 0 {
			t.Fatal("the service has no method")
		}
		for i := range service.NumMethod() {
			method, kind := service.Type().Method(i).Name, service.Method(i).Type()
			t.Run(name+"/"+method, func(t *testing.T) {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("the method reached the store: %v", r)
					}
				}()
				if kind.NumIn() < 3 || kind.In(2) != text || kind.Out(kind.NumOut()-1) != failure {
					t.Fatalf("a method of another shape needs its own test: %v", kind)
				}
				args := make([]reflect.Value, kind.NumIn())
				for n := range args {
					args[n] = reflect.Zero(kind.In(n))
				}
				args[0], args[2] = reflect.ValueOf(context.Background()), reflect.ValueOf(owner)
				out := service.Method(i).Call(args)
				if err, _ := out[len(out)-1].Interface().(error); !errors.Is(err, ErrSignedProof) {
					t.Fatalf("got %v, want the refusal of the signature", err)
				}
			})
		}
	}
}
