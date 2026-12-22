package application

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Record is one catalog row kept in its published form, with the fields a
// query can filter by.
type Record struct {
	ID     string
	JSON   json.RawMessage
	fields map[string]string
}

type recordRow struct {
	ID         string `json:"id"`
	UF         string `json:"uf"`
	Road       string `json:"road"`
	OperatorID string `json:"operator_id"`
	Kind       string `json:"kind"`
	Brand      string `json:"brand"`
	Model      string `json:"model"`
	Version    string `json:"version"`
}

func records(body []byte, list string, fields func(recordRow) map[string]string) ([]Record, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(body, &document); err != nil {
		return nil, fmt.Errorf("road-costs %s: %w", list, err)
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(document[list], &rows); err != nil {
		return nil, fmt.Errorf("road-costs %s: %w", list, err)
	}
	found := make([]Record, 0, len(rows))
	for _, raw := range rows {
		var row recordRow
		if err := json.Unmarshal(raw, &row); err != nil {
			return nil, fmt.Errorf("road-costs %s: %w", list, err)
		}
		found = append(found, Record{ID: row.ID, JSON: raw, fields: fields(row)})
	}
	sort.Slice(found, func(a, b int) bool { return found[a].ID < found[b].ID })
	return found, nil
}

// Fold makes names comparable: lower case, without accents.
func Fold(raw string) string {
	var out strings.Builder
	for _, char := range norm.NFD.String(strings.ToLower(strings.TrimSpace(raw))) {
		if !unicode.Is(unicode.Mn, char) {
			out.WriteRune(char)
		}
	}
	return out.String()
}

// page returns up to limit records after an id, and the id to continue from.
func page(all []Record, after string, limit int, match func(Record) bool) ([]json.RawMessage, string) {
	items := make([]json.RawMessage, 0, limit)
	last := ""
	start := sort.Search(len(all), func(at int) bool { return all[at].ID > after })
	for _, record := range all[start:] {
		if !match(record) {
			continue
		}
		if len(items) == limit {
			return items, last
		}
		items = append(items, record.JSON)
		last = record.ID
	}
	return items, ""
}

// TollFilter narrows the toll list; empty fields match everything.
type TollFilter struct {
	UF, Road, OperatorID, Kind string
}

// TollPage lists tolls in id order.
func (s *Service) TollPage(filter TollFilter, after string, limit int) ([]json.RawMessage, string) {
	wanted := map[string]string{"uf": filter.UF, "road": filter.Road, "operator_id": filter.OperatorID, "kind": filter.Kind}
	return page(s.tollRecords, after, limit, func(record Record) bool {
		for name, value := range wanted {
			if value != "" && record.fields[name] != value {
				return false
			}
		}
		return true
	})
}

// TollRecord is one toll in its published form.
func (s *Service) TollRecord(id string) (json.RawMessage, bool) {
	at := sort.Search(len(s.tollRecords), func(at int) bool { return s.tollRecords[at].ID >= id })
	if at == len(s.tollRecords) || s.tollRecords[at].ID != id {
		return nil, false
	}
	return s.tollRecords[at].JSON, true
}

// VehicleFilter narrows the fuel-economy list.
type VehicleFilter struct {
	Brand, Model, Text string
}

// VehiclePage lists versions in id order: brand and model are exact after
// folding, text matches words of brand, model and version.
func (s *Service) VehiclePage(filter VehicleFilter, after string, limit int) ([]json.RawMessage, string) {
	brand, model, words := Fold(filter.Brand), Fold(filter.Model), strings.Fields(Fold(filter.Text))
	return page(s.vehicles, after, limit, func(record Record) bool {
		if (brand != "" && record.fields["brand"] != brand) || (model != "" && record.fields["model"] != model) {
			return false
		}
		for _, word := range words {
			if !strings.Contains(record.fields["text"], word) {
				return false
			}
		}
		return true
	})
}
