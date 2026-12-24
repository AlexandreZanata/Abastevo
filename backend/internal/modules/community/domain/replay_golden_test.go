package domain

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var updateReplay = flag.Bool("update-replay", false, "rewrite the consensus replay fixtures")

const replayPath = "testdata/consensus_replay.json"

var replayNow = time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

// replayVote is the compact fixture form of one vote: ages in hours.
type replayVote struct {
	Voter       string  `json:"voter"`
	Amount      int64   `json:"amount"`
	AgeHours    float64 `json:"age_hours"`
	Established bool    `json:"established,omitempty"`
	Blocked     bool    `json:"blocked,omitempty"`
	Media       string  `json:"media,omitempty"`
	Proximity   bool    `json:"proximity,omitempty"`
	// Confirms names the voter whose anchor this vote supports.
	Confirms string `json:"confirms,omitempty"`
}

type replayCase struct {
	Name       string                     `json:"name"`
	Moderation bool                       `json:"moderation,omitempty"`
	Votes      []replayVote               `json:"votes"`
	Want       map[string]json.RawMessage `json:"want"`
}

func replayKey() PriceKey {
	return PriceKey{StationID: "station-1", Product: "GASOLINE_REGULAR", Unit: "L", ConditionKind: "STANDARD", Qualifier: "STANDARD"}
}

func replayVotes(in []replayVote) []Vote {
	key := replayKey()
	out := make([]Vote, 0, len(in))
	for _, v := range in {
		at := replayNow.Add(-time.Duration(v.AgeHours * float64(time.Hour)))
		vote := Vote{
			VoterRef: v.Voter, ObservationID: "obs-" + v.Voter, EventID: "obs:" + v.Voter, AuthorRef: v.Voter,
			AmountMilli: v.Amount, ReceivedAt: at, AnchorReceivedAt: at, TrustTier: "NEW",
			PhotoValidated: v.Media != "", PhotoProximityOK: v.Proximity, MediaKey: v.Media,
			StationID: key.StationID, Product: key.Product, Unit: key.Unit,
			ConditionKind: key.ConditionKind, Qualifier: key.Qualifier,
		}
		if v.Established {
			vote.TrustTier = "ESTABLISHED"
		}
		if v.Blocked {
			vote.TrustTier = "BLOCKED"
		}
		if v.Confirms != "" {
			vote.ObservationID, vote.ConfirmationID = "obs-"+v.Confirms, "conf-"+v.Voter
			vote.EventID, vote.AuthorRef = "conf:"+v.Voter, v.Confirms
		}
		out = append(out, vote)
	}
	return out
}

func loadReplay(t *testing.T) []replayCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Clean(replayPath))
	if err != nil {
		t.Fatal(err)
	}
	var cases []replayCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no replay cases")
	}
	return cases
}

// TestConsensusReplayFixtures pins every published and shadow version to
// its recorded result: a changed byte means a silent reinterpretation.
func TestConsensusReplayFixtures(t *testing.T) {
	cases := loadReplay(t)
	for i, c := range cases {
		versions := make([]string, 0, len(c.Want))
		for version := range c.Want {
			versions = append(versions, version)
		}
		for _, version := range versions {
			got, err := Compute(replayKey(), replayVotes(c.Votes), replayNow, Options{Version: version, ModerationOpen: c.Moderation})
			if err != nil {
				t.Fatalf("%s %s: %v", c.Name, version, err)
			}
			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if *updateReplay {
				cases[i].Want[version] = encoded
				continue
			}
			var want Result
			if err := json.Unmarshal(c.Want[version], &want); err != nil {
				t.Fatal(err)
			}
			wantBytes, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			if string(encoded) != string(wantBytes) {
				t.Errorf("%s %s:\n got %s\nwant %s", c.Name, version, encoded, wantBytes)
			}
		}
	}
	if *updateReplay {
		out, err := json.MarshalIndent(cases, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(replayPath, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
