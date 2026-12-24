package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	forumapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
)

func TestForumAgendaAsksForTheSiteOnceForEachChange(t *testing.T) {
	logger, _ := testLogger(t)
	revision, building := int64(7), true
	var asked []int64
	agenda := &forumAgenda{
		publish:  func(context.Context) (forumapp.DueReport, error) { return forumapp.DueReport{}, nil },
		revision: func(context.Context) (int64, error) { return revision, nil },
		refresh: func(_ context.Context, revision int64) (bool, error) {
			if building {
				return false, nil
			}
			asked = append(asked, revision)
			return true, nil
		},
		log: logger,
	}
	agenda.run(t.Context())
	revision = 9 // Two edits while a build runs join the next one.
	building = false
	agenda.run(t.Context())
	agenda.run(t.Context())
	if len(asked) != 1 || asked[0] != 9 {
		t.Fatalf("asked %v, want one request for revision 9", asked)
	}
	revision = 10
	agenda.run(t.Context())
	if len(asked) != 2 || asked[1] != 10 {
		t.Fatalf("asked %v, want the next change too", asked)
	}
}

func TestForumAgendaReportsWhatNeedsAPersonAndSurvivesAnOutage(t *testing.T) {
	logger, out := testLogger(t)
	refreshed := 0
	agenda := &forumAgenda{
		publish: func(context.Context) (forumapp.DueReport, error) {
			return forumapp.DueReport{Published: 1, Refused: map[string]string{"post-a": "missing-rights"}}, errors.New("reset by peer")
		},
		revision: func(context.Context) (int64, error) { return 1, nil },
		refresh:  func(context.Context, int64) (bool, error) { refreshed++; return false, errors.New("database away") },
		log:      logger,
	}
	agenda.run(t.Context())
	agenda.run(t.Context())
	for _, code := range []string{"forum.schedule-published", "forum.schedule-refused", "missing-rights", "forum.schedule-unavailable", "forum.site-refresh-unavailable"} {
		if !strings.Contains(out.String(), code) {
			t.Errorf("log misses %s: %s", code, out)
		}
	}
	if refreshed != 2 {
		t.Fatalf("a failed request must run again, got %d", refreshed)
	}
}

func TestForumAgendaLeavesTheSiteToTheServerThatBuildsIt(t *testing.T) {
	logger, _ := testLogger(t)
	agenda := &forumAgenda{
		publish: func(context.Context) (forumapp.DueReport, error) { return forumapp.DueReport{}, nil },
		revision: func(context.Context) (int64, error) {
			t.Fatal("a server without the export has nothing to compare")
			return 0, nil
		},
		log: logger,
	}
	agenda.run(t.Context())
}
