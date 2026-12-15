package domain

import "strconv"

// OperatingRate scales the approved company share inside the same observed
// windows as the summed usage. The operands stay exact until presentation.
func OperatingRate(cents, usage int64, hours bool) (string, InsufficiencyReason) {
	if cents < 0 || usage < 0 {
		return "", ReasonMethodUnsupported
	}
	if usage == 0 {
		return "", ReasonZeroDenominator
	}
	scale := int64(1000)
	if hours {
		scale = 3600
	}
	n, ok := costPerUnit(cents, scale, usage)
	if !ok {
		return "", ReasonMethodUnsupported
	}
	return strconv.FormatInt(n, 10), ""
}
