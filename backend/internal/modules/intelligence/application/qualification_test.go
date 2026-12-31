package application

import "testing"

func TestQualificationChecksLastDayOfMissionWithoutDocumentFields(t *testing.T) {
	q := Qualification{License: "D", Courses: []string{"LIFT", "CHEM"}, Load: "CARGO", Revision: 1}
	if !q.Valid() {
		t.Fatal("valid requirements")
	}
	dates := map[string]string{"LIFT": "2030-06-01", "CHEM": "2030-06-03"}
	compare := func(license, expiry string) string {
		return q.Assess("2030-06-01", "2030-06-02", []string{license}, expiry, dates)
	}
	if compare("D", "2030-06-02") != "TRAINING_EXPIRES" {
		t.Fatal("training expires during trip")
	}
	dates["LIFT"] = "2030-06-02"
	if compare("D", "2030-06-02") != "QUALIFIED" {
		t.Fatal("the last day is inclusive")
	}
	if compare("D", "2030-06-01") != "LICENCE_EXPIRES" {
		t.Fatal("licence expires during trip")
	}
	if compare("E", "2030-06-02") != "LICENCE_CATEGORY" {
		t.Fatal("no implicit category equivalence")
	}
	q.Courses = []string{"LIFT", "LIFT"}
	if q.Valid() {
		t.Fatal("duplicate training")
	}
}
