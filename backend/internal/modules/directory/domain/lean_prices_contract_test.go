package domain

import (
	"maps"
	"strconv"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanPricesStationName(t *testing.T) {
	type in struct {
		Legal      string `json:"legal"`
		Trade      string `json:"trade"`
		CNPJ       string `json:"cnpj"`
		Correction string `json:"correction"`
	}
	leancontract.Replay(t, "prices/station-name", func(c in) string {
		return StationDisplayName(c.Legal, c.Trade, c.CNPJ, c.Correction)
	})
}

// The place in the list stands in the components, so the answer says which one was chosen.
func TestLeanPricesStationAddress(t *testing.T) {
	type in struct {
		Addresses []struct {
			Source string `json:"source"`
			Street bool   `json:"street"`
			Raw    bool   `json:"raw"`
			Name   bool   `json:"name"`
			State  bool   `json:"state"`
		} `json:"addresses"`
	}
	leancontract.Replay(t, "prices/station-address", func(c in) *int {
		var candidates []StationAddress
		text := func(has bool, value, empty string) string {
			if has {
				return value
			}
			return empty
		}
		for i, a := range c.Addresses {
			candidates = append(candidates, StationAddress{Source: a.Source, Components: map[string]string{
				"place": strconv.Itoa(i), "street": text(a.Street, "Rua Exemplo", " "), "raw": text(a.Raw, "Rua Exemplo, 10", ""),
				"municipio": text(a.Name, "Cidade Exemplo", "5107602"), "uf": text(a.State, "mt", "XX"),
			}})
		}
		chosen := SelectStationAddress(candidates...)
		if chosen.Source == "" {
			return nil
		}
		place, err := strconv.Atoi(chosen.Components["place"])
		if err != nil {
			t.Fatal(err)
		}
		if want := candidates[place]; chosen.Source != want.Source || !maps.Equal(chosen.Components, want.Components) {
			t.Errorf("chosen %+v, want %+v", chosen, want)
		}
		return &place
	})
}
