package domain

import "time"

type ShiftInterval struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}
type ShiftCoverage struct {
	Gaps      []ShiftInterval `json:"gaps"`
	CoveredBy int             `json:"covered_by"`
}

// AssignmentCoverage consumes intervals in ascending start order. Multiple
// assignments may cover the same instant, but no instant counts twice.
func AssignmentCoverage(start, end time.Time, ordered []ShiftInterval) (ShiftCoverage, error) {
	if !start.Before(end) {
		return ShiftCoverage{}, ErrInvalid
	}
	answer := ShiftCoverage{Gaps: []ShiftInterval{}}
	cursor := start
	for i, r := range ordered {
		if !r.Start.Before(r.End) || i > 0 && r.Start.Before(ordered[i-1].Start) {
			return ShiftCoverage{}, ErrInvalid
		}
		if !r.Start.Before(end) || !start.Before(r.End) {
			continue
		}
		answer.CoveredBy++
		if cursor.Before(r.Start) {
			answer.Gaps = append(answer.Gaps, ShiftInterval{cursor, r.Start})
		}
		if cursor.Before(r.End) {
			cursor = r.End
		}
	}
	if cursor.Before(end) {
		answer.Gaps = append(answer.Gaps, ShiftInterval{cursor, end})
	}
	return answer, nil
}
