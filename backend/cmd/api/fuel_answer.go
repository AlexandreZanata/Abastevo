package main

import (
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/portalgen"
)

// answerCity gives the name of a city and the path of its page on the site. The
// portal exports the address of the gasoline page of a city; without the fuel
// it is the page of the city, which exists for any fuel in the survey.
func answerCity(ibge, uf string) (name, path string) {
	name, path = portalgen.GasolineCity(ibge, uf)
	return name, strings.Replace(path, "/precos/gasolina-comum/", "/precos/", 1)
}
