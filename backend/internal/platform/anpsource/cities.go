package anpsource

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed city-names-v1.json
var citiesJSON []byte

// CityNames is one city that ANP and IBGE write in more than one way.
type CityNames struct {
	IBGE  string   `json:"ibge"`
	UF    string   `json:"uf"`
	Names []string `json:"names"`
}

var loadCities = sync.OnceValue(func() []CityNames {
	var file struct {
		Cities []CityNames `json:"cities"`
	}
	if err := json.Unmarshal(citiesJSON, &file); err != nil {
		panic("anpsource: " + err.Error())
	}
	return file.Cities
})

// Cities lists the cities with an old name or a second spelling. Callers must not
// change it.
func Cities() []CityNames { return loadCities() }
