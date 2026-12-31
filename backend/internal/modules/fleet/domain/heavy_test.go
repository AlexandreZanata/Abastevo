package domain_test

import (
	"testing"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
)

func TestHeavyAssetByKindCategoryAndLicence(t *testing.T) {
	for _, c := range []struct {
		kind              fleet.Kind
		category, licence string
		want              bool
	}{
		{fleet.Vehicle, "Carro de passeio", "", false},
		{fleet.Vehicle, "Caminhonete", "B", false},
		{fleet.Vehicle, "Moto", "A", false},
		{fleet.Vehicle, "", "", false},
		{fleet.Vehicle, "Caminhão toco", "", true},
		{fleet.Vehicle, "CAMINHÕES-PIPA", "", true},
		{fleet.Vehicle, "Caminha\u0303o", "", true},
		{fleet.Vehicle, "Ônibus", "", true},
		{fleet.Vehicle, "Frota norte", "D", true},
		{fleet.Vehicle, "Frota norte", "ACC", false},
		{fleet.Machine, "Gerador", "", true},
	} {
		if got := fleet.HeavyAsset(c.kind, c.category, c.licence); got != c.want {
			t.Errorf("%s %q %q: %v", c.kind, c.category, c.licence, got)
		}
	}
}
