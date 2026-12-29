package application

// DocumentUse is the document allowance of one verified test term
// (B-BR-FIS-245). Confirmed and pending together never pass the limit.
type DocumentUse struct {
	Enabled   bool   `json:"enabled"`
	Plan      string `json:"plan"`
	TermStart int64  `json:"term_start"`
	TermEnd   int64  `json:"term_end"`
	Limit     int64  `json:"limit"`
	Confirmed int64  `json:"confirmed"`
	Pending   int64  `json:"pending"`
}
