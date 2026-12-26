package registrysync

import (
	"context"
	"time"
)

// RegistrySource is the station registry in the list of the health of the sources.
const RegistrySource = "anp-registry"

// Verdict is the last word about one source of the refresh: its newest edition is
// held, with the code of the reason, or good, with a note or none.
type Verdict struct {
	Source          string
	Held            bool
	Reason, Edition string
}

func (r *Runner) record(ctx context.Context, v Verdict) {
	if r.Record != nil {
		r.Record(ctx, v)
	}
}

// editionText names an edition by the day it came and the start of its hash.
func editionText(day time.Time, hash string) string {
	return day.UTC().Format(time.DateOnly) + " " + hash[:12]
}

func (s Snapshot) edition() string { return editionText(s.fetched(), s.SourceHash) }

// fetched is the zero time for a text that is none.
func (s Snapshot) fetched() time.Time {
	at, _ := time.Parse(time.RFC3339Nano, s.FetchedAt)
	return at
}
