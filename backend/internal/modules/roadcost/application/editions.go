package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"
)

// Editions says from when each hand-made table of the snapshot is.
type Editions struct {
	Tolls, Lubricants, Map time.Time
	// EnergyFlag is the first day of the month of the newest flag: the announced one
	// when the release carries it, because the API changes to it by itself.
	EnergyFlag time.Time
	// Freight is the day of the act, and DieselMilli the price of S10 it was made with.
	Freight     time.Time
	FreightAct  string
	DieselMilli int64
	// Vehicles is the first day of the year of the table.
	Vehicles time.Time
}

// ReadEditions reads the dates of the snapshot. It fails on a file without its date,
// so a table never looks new because nobody can tell.
func ReadEditions(files fs.FS) (Editions, error) {
	var made struct {
		On  string `json:"generated_on"`
		Map struct {
			Snapshot string `json:"snapshot"`
		} `json:"openstreetmap"`
	}
	var tolls, oils struct {
		On string `json:"generated_on"`
	}
	var energy struct {
		Flag struct {
			Month string `json:"month"`
		} `json:"flag"`
	}
	var freight struct {
		Act         string `json:"act"`
		On          string `json:"act_date"`
		DieselMilli int64  `json:"diesel_reference_milli"`
	}
	var vehicles struct {
		Edition string `json:"edition"`
	}
	for _, file := range []struct {
		name string
		into any
	}{
		{"manifest.json", &made}, {CatalogTolls + ".json", &tolls}, {CatalogMotorOils + ".json", &oils}, {CatalogEnergy + ".json", &energy},
		{CatalogFreightFloor + ".json", &freight}, {CatalogVehicles + ".json", &vehicles},
	} {
		raw, err := fs.ReadFile(files, file.name)
		if err != nil {
			return Editions{}, err
		}
		if err := json.Unmarshal(raw, file.into); err != nil {
			return Editions{}, fmt.Errorf("road-costs %s: %w", file.name, err)
		}
	}
	switch next, err := fs.ReadFile(files, energyNextFile); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return Editions{}, err
	default:
		energy.Flag.Month = ""
		if err := json.Unmarshal(next, &energy.Flag); err != nil {
			return Editions{}, fmt.Errorf("road-costs %s: %w", energyNextFile, err)
		}
	}
	out := Editions{FreightAct: freight.Act, DieselMilli: freight.DieselMilli}
	for _, date := range []struct {
		name, layout, text string
		into               *time.Time
	}{
		{"tolls", time.DateOnly, tolls.On, &out.Tolls},
		{"motor oils", time.DateOnly, oils.On, &out.Lubricants},
		{"map", "060102", strings.TrimPrefix(made.Map.Snapshot, "brazil-"), &out.Map},
		{"energy flag", "2006-01", energy.Flag.Month, &out.EnergyFlag},
		{"freight act", time.DateOnly, freight.On, &out.Freight},
		{"vehicles", "2006", vehicles.Edition, &out.Vehicles},
	} {
		day, err := time.Parse(date.layout, date.text)
		if err != nil {
			return Editions{}, fmt.Errorf("road-costs: the %s table says nothing about its date: %w", date.name, err)
		}
		*date.into = day
	}
	if out.DieselMilli <= 0 {
		return Editions{}, fmt.Errorf("road-costs: the freight table has no diesel reference")
	}
	return out, nil
}
