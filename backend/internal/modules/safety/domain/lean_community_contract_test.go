package domain

import (
	"errors"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanRef struct{ Kind, ID string }

func leanRefs(refs []ContentRef) []leanRef {
	out := make([]leanRef, 0, len(refs))
	for _, ref := range refs {
		out = append(out, leanRef{Kind: string(ref.Kind), ID: ref.ID})
	}
	return out
}

func TestLeanCommunityReference(t *testing.T) {
	leancontract.Replay(t, "community/safety-reference", func(c leanRef) []leanRef {
		ref, err := ParseContentRef(c.Kind, c.ID)
		if err != nil {
			return []leanRef{}
		}
		return leanRefs([]ContentRef{ref})
	})
}

func TestLeanCommunityTarget(t *testing.T) {
	type in struct{ Actor, Author string }
	leancontract.Replay(t, "community/safety-target", func(c in) string {
		switch err := CheckTarget(c.Actor, Author{AccountID: c.Author, Label: "any"}); {
		case err == nil:
			return "accepted"
		case errors.Is(err, ErrNotFound):
			return "missing"
		case errors.Is(err, ErrSelfTarget):
			return "self-target"
		default:
			return err.Error()
		}
	})
}

func TestLeanCommunityLimits(t *testing.T) {
	type in struct{ Held int }
	type out struct{ Report, Block bool }
	leancontract.Replay(t, "community/safety-limits", func(c in) out {
		return out{Report: AdmitReport(c.Held) == nil, Block: AdmitBlock(c.Held) == nil}
	})
}

func TestLeanCommunityDetail(t *testing.T) {
	type in struct{ Raw string }
	type out struct {
		Accepted bool
		Text     string
	}
	leancontract.Replay(t, "community/safety-detail", func(c in) out {
		text, err := NormalizeDetail(c.Raw)
		return out{Accepted: err == nil, Text: text}
	})
}

func TestLeanCommunityQuestion(t *testing.T) {
	type out struct {
		Accepted bool
		Refs     []leanRef
	}
	leancontract.Replay(t, "community/safety-question", func(c []leanRef) out {
		raw := make([]RawRef, 0, len(c))
		for _, ref := range c {
			raw = append(raw, RawRef(ref))
		}
		asked, err := ParseHiddenQuery(raw)
		return out{Accepted: err == nil, Refs: leanRefs(asked)}
	})
}

// The people of the model: reference 0 has no author, 1 and 2 share one.
func TestLeanCommunityHidden(t *testing.T) {
	type in struct{ Blocked, Refs []int }
	name := func(prefix string, n int) string { return prefix + string(rune('0'+n)) }
	ref := func(n int) ContentRef { return ContentRef{Kind: KindForumComment, ID: name("ref-", n)} }
	// The resolver may answer in capitals; the stored block never does.
	authors := map[ContentRef]string{ref(1): "ACCOUNT-1", ref(2): "account-1", ref(3): "account-2", ref(4): "account-3"}
	leancontract.Replay(t, "community/safety-hidden", func(c in) []int {
		blocked := make(map[string]bool, len(c.Blocked))
		for _, person := range c.Blocked {
			blocked[name("account-", person)] = true
		}
		refs := make([]ContentRef, 0, len(c.Refs))
		number := make(map[ContentRef]int, len(c.Refs))
		for _, n := range c.Refs {
			refs = append(refs, ref(n))
			number[ref(n)] = n
		}
		answer := make([]int, 0)
		for _, hidden := range HiddenSubset(refs, authors, blocked) {
			answer = append(answer, number[hidden])
		}
		return answer
	})
}

func TestLeanCommunityLabel(t *testing.T) {
	type in struct{ Alias string }
	leancontract.Replay(t, "community/safety-label", func(c in) string { return BlockLabel(c.Alias) })
}
