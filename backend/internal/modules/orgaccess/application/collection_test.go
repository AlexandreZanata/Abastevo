package application_test

import (
	"errors"
	"testing"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
)

// B-BR-EMP-700: rows are read between two equal, non-empty proofs.
func TestWithinReachPublishesOnlyBetweenTwoEqualProofs(t *testing.T) {
	refusal, broken := errors.New("synthetic refusal"), errors.New("synthetic failure")
	norte, sul := d.Reach{Units: []string{"norte"}}, d.Reach{Units: []string{"sul"}}
	for _, tc := range []struct {
		name          string
		first, second d.Reach
		firstErr      error
		secondErr     error
		listErr       error
		want          error
		read          bool
	}{
		{"unchanged", norte, norte, nil, nil, nil, nil, true},
		{"whole company", d.Reach{All: true}, d.Reach{All: true}, nil, nil, nil, nil, true},
		{"refused before", d.Reach{}, d.Reach{}, refusal, nil, nil, refusal, false},
		{"empty reach", d.Reach{}, d.Reach{}, nil, nil, nil, app.ErrUnavailable, false},
		{"failed read", norte, norte, nil, nil, broken, broken, true},
		{"ended meanwhile", norte, d.Reach{}, nil, refusal, nil, refusal, true},
		{"moved meanwhile", norte, sul, nil, nil, nil, app.ErrUnavailable, true},
		{"narrowed meanwhile", d.Reach{All: true}, norte, nil, nil, nil, app.ErrUnavailable, true},
		{"widened meanwhile", norte, d.Reach{All: true}, nil, nil, nil, app.ErrUnavailable, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proofs, read := 0, false
			err := app.WithinReach(func() (d.Reach, error) {
				proofs++
				if proofs == 1 {
					return tc.first, tc.firstErr
				}
				return tc.second, tc.secondErr
			}, func(r d.Reach) error {
				read = true
				if !r.Equal(tc.first) {
					t.Error("the list got another reach", r)
				}
				return tc.listErr
			})
			if !errors.Is(err, tc.want) || (err == nil) != (tc.want == nil) || read != tc.read {
				t.Fatal(err, read)
			}
		})
	}
}
