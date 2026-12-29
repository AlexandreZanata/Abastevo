package application

import "testing"

func TestMovementFilter(t *testing.T) {
	for _, filter := range []MovementFilter{
		{Month: "2000-01"}, {Month: "2099-12", Method: "PIX", Status: "PENDING", Direction: "OUT"},
		{Month: "2027-12", Direction: "IN"}, {Month: "2027-12", Method: "CASH"},
		{Month: "2027-12", Method: "CARD"}, {Month: "2027-12", Method: "TRANSFER"}, {Month: "2027-12", Method: "OTHER"},
	} {
		if _, ok := filter.Start(); !ok {
			t.Fatal("valid movement filter rejected", filter)
		}
	}
	for _, filter := range []MovementFilter{
		{}, {Month: "1999-12"}, {Month: "2100-01"}, {Month: "2026-1"}, {Month: "2027-13"},
		{Month: "2027-12", Method: "pix"}, {Month: "2027-12", Status: "MATCH"}, {Month: "2027-12", Direction: "BOTH"},
	} {
		if _, ok := filter.Start(); ok {
			t.Fatal("invalid movement filter", filter)
		}
	}
}
