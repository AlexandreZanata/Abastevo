package application

import "regexp"

// Qualification is a company requirement, never a legal equivalence table.
// Empty criteria explicitly retire an older rule for this asset and load.
type Qualification struct {
	Load     string   `json:"load_kind"`
	License  string   `json:"category"`
	Courses  []string `json:"courses"`
	Revision int64    `json:"revision"`
}

var trainingCode = regexp.MustCompile("^[A-Z][A-Z0-9_-]{0,31}$")

func ValidCourse(code string) bool { return trainingCode.MatchString(code) }
func (q Qualification) Valid() bool {
	switch q.License {
	case "", "ACC", "A", "B", "C", "D", "E":
	default:
		return false
	}
	if q.Revision < 0 || q.Courses == nil || len(q.Courses) > 10 || q.Load != "NONE" && q.Load != "CARGO" && q.Load != "PASSENGERS" {
		return false
	}
	seen := map[string]bool{}
	for _, code := range q.Courses {
		if seen[code] || !ValidCourse(code) {
			return false
		}
		seen[code] = true
	}
	return true
}
func (q Qualification) Assess(start, end string, categories []string, expires string, courses map[string]string) string {
	if q.License == "" && len(q.Courses) == 0 {
		return "NO_RULE"
	}
	if q.License != "" {
		if expires == "" || len(categories) == 0 {
			return "LICENCE_MISSING"
		}
		ok := false
		for _, c := range categories {
			if c == q.License {
				ok = true
			}
		}
		if !ok {
			return "LICENCE_CATEGORY"
		}
		if expires < start {
			return "LICENCE_INVALID"
		}
		if expires < end {
			return "LICENCE_EXPIRES"
		}
	}
	for _, code := range q.Courses {
		if courses[code] < start {
			return "TRAINING_MISSING"
		}
		if courses[code] < end {
			return "TRAINING_EXPIRES"
		}
	}
	return "QUALIFIED"
}
