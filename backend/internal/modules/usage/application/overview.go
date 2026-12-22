package application

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/usage/domain"
)

type Daily struct {
	Day        string `json:"day"`
	Visits     int64  `json:"visits"`
	PlayClicks int64  `json:"play_clicks"`
	Installs   *int64 `json:"play_installs"`
	Requests   int64  `json:"requests"`
	Errors     int64  `json:"errors_5xx"`
	Checkouts  int64  `json:"checkouts"`
	Editions   int64  `json:"editions"`
}
type Page struct {
	Page       string `json:"page"`
	Visits     int64  `json:"visits"`
	PlayClicks int64  `json:"play_clicks"`
}
type Region struct {
	Region   string `json:"region"`
	Visits   int64  `json:"visits"`
	Accounts int64  `json:"accounts"`
	Requests int64  `json:"requests"`
}
type Health struct {
	Database  bool   `json:"database"`
	Schema    bool   `json:"schema"`
	PoolTotal int32  `json:"pool_total"`
	PoolBusy  int32  `json:"pool_busy"`
	SurveyEnd string `json:"survey_end"`
	Pending   int64  `json:"pending_jobs"`
	Failed    int64  `json:"failed_jobs"`
}
type Overview struct {
	GeneratedAt time.Time `json:"generated_at"`
	Days        []Daily   `json:"days"`
	Pages       []Page    `json:"pages"`
	Regions     []Region  `json:"regions"`
	Health      Health    `json:"health"`
	Accounts    int64     `json:"accounts_total"`
	Pauta       int64     `json:"pauta_active"`
	LastPlay    string    `json:"play_last_day"`
}
type OverviewStore interface {
	StepCounts(context.Context, string, string) (map[Key]int64, error)
	Summary(context.Context, string, string) (Overview, map[string]int64, error)
}
type Dashboard struct {
	Store  OverviewStore
	Now    func() time.Time
	Schema func(context.Context) bool
}

func (d Dashboard) Report(ctx context.Context, days int) (Overview, error) {
	if days < 1 || days > domain.MaxReportDays {
		return Overview{}, ErrInvalidWindow
	}
	now := d.Now().UTC()
	end := domain.Day(now)
	start := domain.AddDays(end, 1-days)
	v, installs, err := d.Store.Summary(ctx, start, end)
	if err != nil {
		return Overview{}, err
	}
	counts, err := d.Store.StepCounts(ctx, start, end)
	if err != nil {
		return Overview{}, err
	}
	v.GeneratedAt = now
	v.Health.Schema = d.Schema != nil && d.Schema(ctx)
	v.Regions = []Region{}
	regions := map[string]*Region{}
	for i := range days {
		day := domain.AddDays(end, -i)
		n := func(key string) int64 { return counts[Key{day, domain.Step(key)}] }
		row := Daily{Day: day, Errors: n("errors_5xx"), Checkouts: n("checkouts"), Editions: n("editions")}
		if val, ok := installs[day]; ok {
			row.Installs = &val
		}
		for j, page := range domain.Pages {
			if i == 0 {
				v.Pages = append(v.Pages, Page{Page: page})
			}
			a, b := n("visit:"+page), n("play_click:"+page)
			row.Visits += a
			row.PlayClicks += b
			v.Pages[j].Visits += a
			v.Pages[j].PlayClicks += b
		}
		v.Days = append(v.Days, row)
	}
	for k, n := range counts {
		kind, uf, ok := strings.Cut(string(k.Step), ":")
		if !ok || (!domain.State(uf) && uf != "unknown") {
			continue
		}
		if regions[uf] == nil {
			regions[uf] = &Region{Region: uf}
		}
		r := regions[uf]
		switch kind {
		case "accounts":
			r.Accounts += n
		case "visits":
			r.Visits += n
		case "requests":
			r.Requests += n
			if i := sort.Search(len(v.Days), func(i int) bool { return v.Days[i].Day <= k.Day }); i < len(v.Days) && v.Days[i].Day == k.Day {
				v.Days[i].Requests += n
			}
		}
	}
	other := Region{Region: "other"}
	for _, r := range regions {
		if r.Region != "unknown" {
			suppress(&r.Visits, &other.Visits)
			suppress(&r.Accounts, &other.Accounts)
			suppress(&r.Requests, &other.Requests)
		}
		if r.Visits+r.Accounts+r.Requests > 0 {
			v.Regions = append(v.Regions, *r)
		}
	}
	if other.Visits+other.Accounts+other.Requests > 0 {
		v.Regions = append(v.Regions, other)
	}
	sort.Slice(v.Regions, func(i, j int) bool { return v.Regions[i].Region < v.Regions[j].Region })
	return v, nil
}

func suppress(n, total *int64) {
	if *n < 5 {
		*total += *n
		*n = 0
	}
}
