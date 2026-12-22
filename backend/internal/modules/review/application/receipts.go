package application

// ReceiptMatchLimit bounds the costs that one review names.
const ReceiptMatchLimit = 20

// ReceiptMatch is another cost of the same company with the same receipt
// (B-BR-EMP-843). The reviewer already holds the picture, which shows the day
// and the amount, so the match adds no vehicle and no person. Opening that
// cost still asks for its own permission.
type ReceiptMatch struct {
	Kind         string `json:"kind"`
	CostID       string `json:"cost_id"`
	ReportingDay string `json:"reporting_day"`
	State        string `json:"state"`
	PaidCentavos int64  `json:"paid_centavos,string"`
	// SameDocument tells one document linked to both costs from two uploads
	// with the same bytes.
	SameDocument bool `json:"same_document"`
}
