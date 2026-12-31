package domain

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Data.lean. It counts seconds and days and names things by
// number; zero is an absent instant, a malformed day or a malformed name.

func emp6At(second int64) time.Time {
	if second == 0 {
		return time.Time{}
	}
	return time.Unix(second, 0).UTC()
}

func emp6Day(day int) string {
	if day == 0 {
		return "2026-13-01"
	}
	return time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC).Format(surveyDate)
}

func emp6Digest(n int64) string {
	if n == 0 {
		return "sha256:short"
	}
	return fmt.Sprintf("sha256:%064x", n)
}

func emp6Official(n int64) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n)
}

type emp6Key struct {
	State                    KeyState
	Scopes                   []Scope
	Issued, Expires, Overlap int64
}

func (k emp6Key) key() Key {
	return Key{State: k.State, Scopes: k.Scopes, IssuedAt: emp6At(k.Issued), ExpiresAt: emp6At(k.Expires),
		OverlapUntil: emp6At(k.Overlap)}
}

func TestLeanEmp6DataKey(t *testing.T) {
	type in struct {
		Key  emp6Key
		Need Scope
		Now  int64
	}
	type out struct {
		Live  bool
		Shown KeyState
	}
	leancontract.Replay(t, "emp6/data-key", func(c in) out {
		return out{Live: c.Key.key().LiveAt(emp6At(c.Now), c.Need), Shown: c.Key.key().DisplayStateAt(emp6At(c.Now))}
	})
}

func TestLeanEmp6DataRotation(t *testing.T) {
	type in struct {
		Key                   emp6Key
		Scopes                []Scope
		Overlap, Expires, Now int64
	}
	leancontract.Replay(t, "emp6/data-rotation", func(c in) string {
		switch err := c.Key.key().CanRotate(c.Scopes, emp6At(c.Overlap), emp6At(c.Expires), emp6At(c.Now)); {
		case err == nil:
			return ""
		case errors.Is(err, ErrKeyConflict):
			return "CONFLICT"
		case errors.Is(err, ErrKeyDenied):
			return "DENIED"
		default:
			return err.Error()
		}
	})
}

type emp6Pin struct{ Source, Digest, Revision int64 }

func (p emp6Pin) pin() SourcePin {
	source := map[int64]Source{1: PublicRegistry, 2: OfficialPrices, 3: "S-ESP-03"}[p.Source]
	return SourcePin{Source: source, Digest: emp6Digest(p.Digest), ReviewRevision: p.Revision}
}

type emp6Dataset struct {
	Revision           int64
	State              string
	Stations           int
	Method             bool
	Snapshot, Official int64
	Registry, Prices   emp6Pin
}

func (d emp6Dataset) definition() Definition {
	method := analytics.MetricsVersion
	if !d.Method {
		method = "another-method"
	}
	return Definition{Key: "regional-prices", DisplayName: "Regional prices", Revision: d.Revision,
		MarketState:     d.State,
		MinimumStations: d.Stations, Method: method, Snapshot: emp6Digest(d.Snapshot),
		OfficialRevision: emp6Official(d.Official),
		Registry:         d.Registry.pin(), Prices: d.Prices.pin()}
}

func emp6Answer(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrInvalidDataset):
		return "INVALID"
	case errors.Is(err, ErrRightsPending):
		return "PENDING"
	case errors.Is(err, ErrSourceBinding):
		return "BINDING"
	default:
		return err.Error()
	}
}

func TestLeanEmp6DataRights(t *testing.T) {
	type review struct {
		Pin                  emp6Pin
		Rights               RightsState
		Licence, Attribution bool
	}
	type in struct {
		Dataset emp6Dataset
		Reviews []review
	}
	text := func(stated bool, value string) string {
		if stated {
			return value
		}
		return ""
	}
	leancontract.Replay(t, "emp6/data-rights", func(c in) string {
		reviews := []Review{}
		for _, r := range c.Reviews {
			reviews = append(reviews, Review{Pin: r.Pin.pin(), State: r.Rights,
				LicenseRef:  text(r.Licence, "licence-1"),
				Attribution: text(r.Attribution, ANPAttribution)})
		}
		return emp6Answer(c.Dataset.definition().CheckAdmission(reviews))
	})
}

func TestLeanEmp6DataManifest(t *testing.T) {
	type file struct {
		Name   string
		Digest int64
	}
	type in struct {
		Dataset                 emp6Dataset
		Known, Directory, Forum bool
		Snapshot                int64
		Posts                   int
		Files                   []file
		Official                [][2]int64
	}
	leancontract.Replay(t, "emp6/data-manifest", func(c in) string {
		manifest := enterpriseexport.Manifest{SchemaVersion: enterpriseexport.SchemaVersion,
			ContentVersion: enterpriseexport.ContentVersion, PublicFieldPolicy: enterpriseexport.PublicFieldPolicy,
			ContentSHA256: emp6Digest(c.Snapshot)}
		manifest.Sources.Directory.Source, manifest.Sources.Directory.Kind = string(PublicRegistry), "directory"
		manifest.Counts.ForumPosts = c.Posts
		if c.Forum {
			manifest.Sources.Forum = &enterpriseexport.ForumPin{}
		}
		for _, f := range c.Files {
			manifest.Files = append(manifest.Files, enterpriseexport.FileDigest{Name: f.Name,
				SHA256: emp6Digest(f.Digest)})
		}
		for _, o := range c.Official {
			manifest.Sources.Official = append(manifest.Sources.Official,
				enterpriseexport.RevisionPin{RevisionID: emp6Official(o[0]), SourceChecksum: emp6Digest(o[1])})
		}
		definition := c.Dataset.definition()
		if c.Known && c.Directory {
			return emp6Answer(definition.MatchManifest(manifest))
		}
		answers := map[string]bool{}
		for _, spoil := range []func(*enterpriseexport.Manifest){
			func(m *enterpriseexport.Manifest) { m.SchemaVersion = "other" },
			func(m *enterpriseexport.Manifest) { m.ContentVersion = "other" },
			func(m *enterpriseexport.Manifest) { m.PublicFieldPolicy = "other" },
			func(m *enterpriseexport.Manifest) { m.Sources.Directory.Source = "S-ESP-99" },
			func(m *enterpriseexport.Manifest) { m.Sources.Directory.Kind = "company" },
		} {
			other := manifest
			spoil(&other)
			answers[emp6Answer(definition.MatchManifest(other))] = true
		}
		for answer := range answers {
			if len(answers) == 1 {
				return answer
			}
		}
		return fmt.Sprintf("the headers disagree: %v", answers)
	})
}

func TestLeanEmp6DataSeries(t *testing.T) {
	type in struct {
		Dates, Source bool
		Samples       []Sample
		Threshold     int
	}
	leancontract.Replay(t, "emp6/data-series", func(c in) bool {
		series := Series{SurveyStart: emp6Day(10), SurveyEnd: emp6Day(16), PublishedAt: emp6At(100),
			SourceURL: "https://example.org/survey", Samples: c.Samples}
		if !c.Dates {
			series.SurveyEnd = emp6Day(9)
		}
		if !c.Source {
			series.SourceURL = "http://example.org/survey"
		}
		return series.Validate(c.Threshold) == nil
	})
}

type emp6Survey struct {
	Revision             int64
	Region, Method       string
	Start, Stop, Minimum int
	Sample               Sample
}

func TestLeanEmp6DataWatch(t *testing.T) {
	read := func(s emp6Survey) WatchObservation {
		return WatchObservation{Revision: s.Revision, Region: s.Region, Method: s.Method, SurveyEnd: emp6Day(s.Stop),
			MinimumStations: s.Minimum, Sample: s.Sample}
	}
	leancontract.Replay(t, "emp6/data-watch", func(c struct{ Before, Next emp6Survey }) WatchMove {
		return CompareWatchObservations(read(c.Before), read(c.Next))
	})
}

func TestLeanEmp6DataMarket(t *testing.T) {
	type out struct {
		Readiness  ComparisonReadiness
		Difference string
	}
	read := func(s emp6Survey) MarketBasis {
		return MarketBasis{Region: s.Region, Method: s.Method, Start: emp6Day(s.Start), End: emp6Day(s.Stop),
			MinimumStations: s.Minimum, Sample: s.Sample}
	}
	leancontract.Replay(t, "emp6/data-market", func(c struct{ Before, Next emp6Survey }) out {
		got := CompareMarket(read(c.Before), read(c.Next))
		return out{Readiness: got.Readiness, Difference: got.MilliBRLPerUnit}
	})
}
