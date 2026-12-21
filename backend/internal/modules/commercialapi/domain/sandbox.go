package domain

import "time"

// SandboxStation is one frozen synthetic fixture for the public playground.
type SandboxStation struct {
	ID               string         `json:"station_id"`
	CNPJ             *string        `json:"cnpj_normalized"`
	DisplayName      string         `json:"display_name"`
	LegalName        *string        `json:"legal_name"`
	AddressSource    *string        `json:"address_source"`
	Address          map[string]any `json:"address"`
	MunicipalityCode *string        `json:"municipality_code"`
	State            *string        `json:"state"`
	Status           string         `json:"status"`
	LocationQuality  string         `json:"location_quality"`
	Coordinates      *SandboxCoords `json:"coordinates"`
	Attribution      string         `json:"attribution"`
}

type SandboxCoords struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

type SandboxPrice struct {
	FuelProduct string `json:"fuel_product"`
	Unit        string `json:"unit"`
	Condition   struct {
		Kind        string  `json:"kind"`
		QualifierID *string `json:"qualifier_id"`
	} `json:"condition"`
	Official struct {
		Source          string `json:"source"`
		AmountMilliBRL  int64  `json:"amount_milli_brl"`
		Currency        string `json:"currency"`
		CollectedOn     string `json:"collected_on"`
		SurveyWeekStart string `json:"survey_week_start"`
		SurveyWeekEnd   string `json:"survey_week_end"`
		RevisionID      string `json:"revision_id"`
		SourceURL       string `json:"source_url"`
		SourceChecksum  string `json:"source_checksum"`
		RawPriceText    string `json:"raw_price_text"`
	} `json:"official"`
}

func strPtr(s string) *string { return &s }

// SandboxStations returns clearly labeled synthetic fixtures (no real stations or PII).
func SandboxStations() []SandboxStation {
	return []SandboxStation{
		{
			ID: "00000000-0000-4000-8000-000000000101", CNPJ: strPtr("00000000000191"),
			DisplayName: "Posto Exemplo Avenida Paulista", LegalName: strPtr("POSTO EXEMPLO LTDA (SANDBOX)"),
			AddressSource:    strPtr("SANDBOX"),
			Address:          map[string]any{"street": "Av. Exemplo", "number": "100", "neighborhood": "Centro", "city": "São Paulo", "state": "SP"},
			MunicipalityCode: strPtr("3550308"), State: strPtr("SP"), Status: "active",
			LocationQuality: "reviewed", Coordinates: &SandboxCoords{Lat: -23.5614, Lon: -46.6559},
			Attribution: "Fonte: ANP (dados sintéticos de sandbox)",
		},
		{
			ID: "00000000-0000-4000-8000-000000000102", CNPJ: strPtr("00000000000272"),
			DisplayName: "Posto Modelo Rodovia Sul", LegalName: strPtr("POSTO MODELO LTDA (SANDBOX)"),
			AddressSource:    strPtr("SANDBOX"),
			Address:          map[string]any{"street": "Rod. Modelo km 12", "number": "S/N", "neighborhood": "Distrito Industrial", "city": "Curitiba", "state": "PR"},
			MunicipalityCode: strPtr("4106902"), State: strPtr("PR"), Status: "active",
			LocationQuality: "reviewed", Coordinates: &SandboxCoords{Lat: -25.4284, Lon: -49.2733},
			Attribution: "Fonte: ANP (dados sintéticos de sandbox)",
		},
	}
}

// SandboxPrices returns deterministic synthetic prices for the fixture stations.
func SandboxPrices(stationID string) ([]SandboxPrice, bool) {
	if stationID != "00000000-0000-4000-8000-000000000101" && stationID != "00000000-0000-4000-8000-000000000102" {
		return nil, false
	}
	baseGas := int64(5899)
	baseEth := int64(3799)
	baseD10 := int64(6099)
	if stationID == "00000000-0000-4000-8000-000000000102" {
		baseGas, baseEth, baseD10 = 6049, 3999, 5949
	}
	mk := func(fuel string, amount int64, raw string) SandboxPrice {
		var p SandboxPrice
		p.FuelProduct = fuel
		p.Unit = "L"
		p.Condition.Kind = "STANDARD"
		p.Official.Source = "ANP"
		p.Official.AmountMilliBRL = amount
		p.Official.Currency = "BRL"
		p.Official.CollectedOn = "2026-12-09"
		p.Official.SurveyWeekStart = "2026-12-06"
		p.Official.SurveyWeekEnd = "2026-12-12"
		p.Official.RevisionID = "00000000-0000-4000-8000-000000000999"
		p.Official.SourceURL = "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos"
		p.Official.SourceChecksum = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
		p.Official.RawPriceText = raw
		return p
	}
	return []SandboxPrice{
		mk("ETHANOL", baseEth, "3,799"),
		mk("GASOLINE_REGULAR", baseGas, "5,899"),
		mk("DIESEL_S10", baseD10, "6,099"),
	}, true
}

// SandboxBenchmark returns a synthetic state benchmark clearly tagged sandbox.
func SandboxBenchmark(uf string, now time.Time) map[string]any {
	return map[string]any{
		"sandbox":           true,
		"level":             "state",
		"code":              uf,
		"revision_id":       "00000000-0000-4000-8000-000000000999",
		"survey_week_start": "2026-12-06",
		"survey_week_end":   "2026-12-12",
		"source_url":        "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos",
		"source_checksum":   "sha256:0000000000000000000000000000000000000000000000000000000000000000",
		"minimum_stations":  5,
		"method_version":    "abastevo-metrics-v1",
		"attribution":       "Fonte: ANP (dados sintéticos de sandbox)",
		"items": []map[string]any{
			{
				"fuel_product": "GASOLINE_REGULAR", "unit": "L", "readiness": "AVAILABLE",
				"station_count": 42, "observation_count": 42, "minimum_stations": 5,
				"mean_milli_brl": 5990, "min_milli_brl": 5699, "max_milli_brl": 6499,
				"spread_milli_brl": 800, "sum_milli_brl": 251580,
			},
			{
				"fuel_product": "ETHANOL", "unit": "L", "readiness": "AVAILABLE",
				"station_count": 38, "observation_count": 38, "minimum_stations": 5,
				"mean_milli_brl": 3890, "min_milli_brl": 3499, "max_milli_brl": 4399,
				"spread_milli_brl": 900, "sum_milli_brl": 147820,
			},
		},
		"generated_at": now.UTC().Format(time.RFC3339),
	}
}
