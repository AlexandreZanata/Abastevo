package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"sync"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
	"github.com/go-chi/chi/v5"
)

type segmentCount struct {
	Name     string
	Count    int
	Previous *int
}

type opportunity struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Total    int    `json:"total"`
	Count    int    `json:"count"`
	Previous *int   `json:"previous"`
}

type marketRegion struct {
	ID, Name, Month string
	Total           int
	Annual          *struct{ Delta int }
	Types           []segmentCount
}

func (a marketRegion) row(segment string) (opportunity, bool) {
	result := opportunity{ID: a.ID, Name: a.Name, Total: a.Total, Count: a.Total}
	if segment == "" {
		if a.Annual != nil {
			n := a.Total - a.Annual.Delta
			result.Previous = &n
		}
		return result, true
	}
	for _, item := range a.Types {
		if item.Name == segment {
			result.Count = item.Count
			result.Previous = item.Previous
			return result, true
		}
	}
	return opportunity{}, false
}

// Build each immutable regional index at most once, inside the authenticated
// handler. No query or account data is kept here.
func opportunityIndex(lookup func(string) []byte) map[string]func() []marketRegion {
	var places map[string]municipalities.Entry
	if json.Unmarshal(municipalities.Raw(), &places) != nil {
		return nil
	}
	ids := map[string][]string{}
	for code, entry := range places {
		if _, ok := ids[entry.UF]; !ok {
			ids["BR"] = append(ids["BR"], entry.UF)
		}
		ids[entry.UF] = append(ids[entry.UF], code)
	}
	index := map[string]func() []marketRegion{}
	for key, codes := range ids {
		index[key] = sync.OnceValue(func() []marketRegion {
			slices.Sort(codes)
			rows := make([]marketRegion, len(codes))
			for i, code := range codes {
				if json.Unmarshal(lookup(code), &rows[i]) != nil || rows[i].ID != code {
					return nil
				}
			}
			return rows
		})
	}
	return index
}

func marketComparison(raw []byte, lookup func(string) []byte) ([]byte, []json.RawMessage) {
	var q struct {
		Cities []string `json:"cities"`
	}
	if httpapi.DecodeJSON(raw, &q) != nil || len(q.Cities) < 2 || len(q.Cities) > 5 {
		return nil, nil
	}
	slices.Sort(q.Cities)
	rows := make([]json.RawMessage, len(q.Cities))
	for i, id := range q.Cities {
		if _, ok := municipalities.ByCode(id); !ok || i > 0 && q.Cities[i-1] == id {
			return nil, nil
		}
		rows[i] = lookup(id)
		if rows[i] == nil {
			return nil, nil
		}
	}
	key, _ := json.Marshal(q)
	return key, rows
}

func registerMarketInsights(r chi.Router, guard func(http.Handler) http.Handler, lookup func(string) []byte) {
	index := opportunityIndex(lookup)
	var br marketRegion
	if lookup != nil {
		_ = json.Unmarshal(lookup("BR"), &br)
	}
	run := func(w http.ResponseWriter, r *http.Request, compare bool) {
		w.Header().Set("Cache-Control", "private, no-store")
		reject := func() { httpapi.WriteError(w, r, 400, "market.invalid", "invalid analysis", nil) }
		raw, err := httpapi.ReadBody(r, 1024)
		if err != nil || r.URL.RawQuery != "" || lookup == nil {
			reject()
			return
		}
		var key []byte
		var cities []json.RawMessage
		var q struct {
			UF   string  `json:"uf"`
			Type *string `json:"type"`
		}
		if compare {
			key, cities = marketComparison(raw, lookup)
			if key == nil {
				reject()
				return
			}
		} else {
			if httpapi.DecodeJSON(raw, &q) != nil || index[q.UF] == nil || q.Type == nil {
				reject()
				return
			}
			if _, ok := br.row(*q.Type); !ok {
				reject()
				return
			}
			key, _ = json.Marshal(q)
		}
		guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var result any = cities
			if !compare {
				areas := index[q.UF]()
				rows := make([]opportunity, 0, len(areas))
				for _, area := range areas {
					row, ok := area.row(*q.Type)
					if !ok {
						break
					}
					rows = append(rows, row)
				}
				if len(rows) == 0 || len(rows) != len(areas) {
					httpapi.WriteError(w, r, 503, "market.unavailable", "incomplete edition", nil)
					return
				}
				result = rows
			}
			body, err := json.Marshal(map[string]any{"month": br.Month, "rows": result})
			if err != nil {
				httpapi.WriteError(w, r, 503, "market.unavailable", "edition unavailable", nil)
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(body)
		})).ServeHTTP(w, withMarketQuery(r, key))
	}
	r.Post("/v1/market/pro/opportunities", func(w http.ResponseWriter, r *http.Request) { run(w, r, false) })
	r.Post("/v1/market/pro/compare", func(w http.ResponseWriter, r *http.Request) { run(w, r, true) })
}
