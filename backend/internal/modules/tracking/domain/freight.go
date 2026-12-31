package domain

import (
	"strings"
	"time"
)

// A truck is attached to the origin. Evidence describes only the incoming
// leg of the named stop, for the cargo and route in this revision.
type Truck struct {
	HeightMM int    `json:"height_mm"`
	GrossKG  int    `json:"gross_kg"`
	Cargo    string `json:"cargo"`
}
type RoadLimit struct {
	Source       string `json:"source"`
	VerifiedDay  string `json:"verified_day"`
	MaxHeightMM  int    `json:"max_height_mm,omitempty"`
	MaxWeightKG  int    `json:"max_weight_kg,omitempty"`
	CargoAllowed *bool  `json:"cargo_allowed,omitempty"`
}
type Delivery struct {
	Reference      string `json:"reference"`
	WindowStart    string `json:"window_start"`
	WindowEnd      string `json:"window_end"`
	ServiceMinutes int    `json:"service_minutes"`
	TravelMinutes  int    `json:"travel_minutes"`
}

// AssessLeg never interprets missing constraints as a clearance.
func AssessLeg(t *Truck, r *RoadLimit) string {
	if t == nil || r == nil {
		return "INCOMPLETE"
	}
	if r.MaxHeightMM != 0 && t.HeightMM > r.MaxHeightMM || r.MaxWeightKG != 0 && t.GrossKG > r.MaxWeightKG || r.CargoAllowed != nil && !*r.CargoAllowed {
		return "BLOCKED"
	}
	if r.MaxHeightMM == 0 || r.MaxWeightKG == 0 || r.CargoAllowed == nil {
		return "INCOMPLETE"
	}
	return "WITHIN_RECORDED_LIMITS"
}

func validFreight(points []RouteWaypoint) bool {
	t := points[0].Truck
	if t != nil && (t.HeightMM <= 0 || t.HeightMM > 100000 || t.GrossKG <= 0 || t.GrossKG > 10000000 || t.Cargo != "GENERAL" && t.Cargo != "HAZARDOUS" && t.Cargo != "OVERSIZE") {
		return false
	}
	refs := map[string]bool{}
	for i, p := range points {
		if i > 0 && p.Truck != nil || i == 0 && (p.Restriction != nil || p.Delivery != nil) {
			return false
		}
		if d := p.Delivery; d != nil {
			ref := strings.ToUpper(strings.TrimSpace(d.Reference))
			start, e1 := time.Parse(time.RFC3339, d.WindowStart)
			end, e2 := time.Parse(time.RFC3339, d.WindowEnd)
			if e1 != nil || e2 != nil || start.Year() < 1 || !start.Before(end) || !validRouteText(d.Reference, 40, true) || refs[ref] ||
				d.ServiceMinutes < 0 || d.ServiceMinutes > 10080 || d.TravelMinutes < 0 || d.TravelMinutes > 10080 {
				return false
			}
			refs[ref] = true
		}
		if r := p.Restriction; r != nil {
			day, e := time.Parse(time.DateOnly, r.VerifiedDay)
			if e != nil || day.Year() < 1 || !validRouteText(r.Source, 120, true) || t == nil ||
				r.MaxHeightMM < 0 || r.MaxHeightMM > 100000 || r.MaxWeightKG < 0 || r.MaxWeightKG > 10000000 ||
				r.MaxHeightMM == 0 && r.MaxWeightKG == 0 && r.CargoAllowed == nil || AssessLeg(t, r) == "BLOCKED" {
				return false
			}
		}
	}
	return true
}
