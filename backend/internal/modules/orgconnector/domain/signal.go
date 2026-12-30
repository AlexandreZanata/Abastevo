package domain

type Signal struct {
	Expected         int64 `json:"expected"`
	Received         int64 `json:"received"`
	Missing          int64 `json:"missing"`
	CoveragePermille int64 `json:"-"`
	Sufficient       bool  `json:"sufficient"`
}

// Count occupied cadence slots, never the number of bursts. A single
// observation cannot support a comparison between reporting intervals.
func NewSignal(expected, received int64) (Signal, error) {
	if expected < 0 || received < 0 || received > expected || expected > 7*24*3600*1000000 {
		return Signal{}, ErrInvalid
	}
	s := Signal{Expected: expected, Received: received, Missing: expected - received, Sufficient: received >= 2}
	if expected > 0 {
		s.CoveragePermille = 1000 * received / expected
	}
	return s, nil
}
