package domain

import (
	"encoding/json"
	"testing"
)

func computeReplay(t *testing.T, c replayCase, votes []replayVote, version string) Result {
	t.Helper()
	got, err := Compute(replayKey(), replayVotes(votes), replayNow, Options{Version: version, ModerationOpen: c.Moderation})
	if err != nil {
		t.Fatalf("%s %s: %v", c.Name, version, err)
	}
	return got
}

// The near-duplicate rule only merges photos up to the distance limit.
func TestConsensusShadowNearDuplicatePhotos(t *testing.T) {
	want := map[string]string{
		"high_quorum_distinct_photos":                ConfHigh,
		"photo_distance_0":                           ConfMedium,
		"photo_distance_1":                           ConfMedium,
		"photo_distance_4_limit":                     ConfMedium,
		"photo_distance_5":                           ConfHigh,
		"photo_distance_1_with_proximity":            ConfMedium,
		"photo_chain_of_near_copies":                 ConfMedium,
		"photo_key_that_is_not_a_hash":               ConfHigh,
		"single_photo_anchor":                        ConfLow,
		"two_supporters_one_photo_without_proximity": ConfMedium,
	}
	seen := 0
	for _, c := range loadReplay(t) {
		confidence, ok := want[c.Name]
		if !ok {
			continue
		}
		seen++
		got := computeReplay(t, c, c.Votes, ConsensusShadow)
		if got.Confidence != confidence || got.Verdict != VerdictPrice || got.AmountMilli != 5999 {
			t.Errorf("%s = %s %s %d, want PRICE %s 5999", c.Name, got.Verdict, got.Confidence, got.AmountMilli, confidence)
		}
	}
	if seen != len(want) {
		t.Fatalf("cases seen = %d, want %d", seen, len(want))
	}
}

// B-BR-007: every input order yields the same bytes, whatever the version.
func TestConsensusPermutations(t *testing.T) {
	for _, version := range []string{ConsensusV1, ConsensusCommunity, ConsensusShadow} {
		for _, c := range loadReplay(t) {
			first := ""
			permute(append([]replayVote(nil), c.Votes...), 0, func(votes []replayVote) {
				encoded, err := json.Marshal(computeReplay(t, c, votes, version))
				if err != nil {
					t.Fatal(err)
				}
				if first == "" {
					first = string(encoded)
				} else if string(encoded) != first {
					t.Fatalf("%s %s depends on input order:\n%s\n%s", c.Name, version, first, encoded)
				}
			})
		}
	}
}

func permute(votes []replayVote, k int, visit func([]replayVote)) {
	if k >= len(votes)-1 {
		visit(votes)
		return
	}
	for i := k; i < len(votes); i++ {
		votes[k], votes[i] = votes[i], votes[k]
		permute(votes, k+1, visit)
		votes[k], votes[i] = votes[i], votes[k]
	}
}
