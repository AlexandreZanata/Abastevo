package portalgen

// GasolineCity exposes only known IBGE destinations, never a user-provided
// name, unverified slug, or noncanonical host. IBGE slugs are unique per UF.
func GasolineCity(code, state string) (name, path string) {
	entry, ok := ibgeTable()[code]
	if !ok || entry.U != state || entry.N == "" {
		return "", ""
	}
	city := &cityInfo{Route: stateRoute(state) + ibgeCitySlug(code) + "/"}
	return municipalityLabel(code, ""), fuelCityRoute("GASOLINE_REGULAR", city)
}
