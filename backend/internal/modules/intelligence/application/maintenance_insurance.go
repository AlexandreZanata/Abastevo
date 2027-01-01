package application

import access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"

// Claims require both plan management and the company's incident authority.
func ClaimPolicy(write bool) access.Policy {
	p := PlanPolicy(write)
	p.Permission = "check.incident.manage"
	return p
}

type InsuranceClaim struct {
	Number    string `json:"claim_number"`
	OpenedOn  string `json:"opened_on"`
	SettledOn string `json:"settled_on,omitempty"`
}

type CoveredIncident struct {
	ID      string          `json:"incident_report_id"`
	AssetID string          `json:"asset_id"`
	Day     string          `json:"day"`
	State   string          `json:"claim_state"`
	Claim   *InsuranceClaim `json:"insurance_claim,omitempty"`
}

type InsurancePolicy struct {
	ID        string            `json:"policy_id"`
	Number    string            `json:"policy_number"`
	Insurer   string            `json:"insurer_name"`
	Assets    []string          `json:"asset_ids"`
	ValidFrom string            `json:"valid_from"`
	ExpiryDay string            `json:"expiry_day"`
	State     string            `json:"state"`
	Incidents []CoveredIncident `json:"incidents,omitempty"`
}

type InsuranceDesk struct {
	Enabled  bool
	Policies []InsurancePolicy
}
