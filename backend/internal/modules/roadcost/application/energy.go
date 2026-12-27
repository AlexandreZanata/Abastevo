package application

import (
	"encoding/json"
	"errors"
	"time"
)

// energyNextFile is the reviewed announcement of the flag of the next month. A
// snapshot without an announcement does not have it.
const energyNextFile = "energy-next.json"

type energyFlag struct {
	Month     string `json:"month"`
	Name      string `json:"name"`
	Surcharge *int   `json:"surcharge_e4"`
}

// The reviewed announcement replaces only the monthly flag. An earlier
// distribution tariff keeps its source and date, including after the switch.
func (s *Service) prepareEnergy(next []byte) error {
	var catalog map[string]json.RawMessage
	if err := json.Unmarshal(s.documents[CatalogEnergy].Body, &catalog); err != nil {
		return err
	}
	var now, later energyFlag
	if json.Unmarshal(catalog["flag"], &now) != nil || json.Unmarshal(next, &later) != nil || later.Name == "" || later.Surcharge == nil || *later.Surcharge < 0 {
		return errors.New("invalid energy flag")
	}
	month, err := time.ParseInLocation("2006-01", now.Month, time.FixedZone("BRT", -3*3600))
	if err != nil || month.AddDate(0, 1, 0).Format("2006-01") != later.Month {
		return errors.New("expected next energy month")
	}
	s.flagFrom = month.AddDate(0, 1, 0)
	catalog["flag"], err = json.Marshal(later)
	if err != nil {
		return err
	}
	body, err := json.Marshal(catalog)
	if err != nil {
		return err
	}
	s.nextEnergy = document(body)
	return nil
}

func (s *Service) energyAt(at time.Time) Document {
	if !s.flagFrom.IsZero() && !at.Before(s.flagFrom) {
		return s.nextEnergy
	}
	return s.documents[CatalogEnergy]
}
