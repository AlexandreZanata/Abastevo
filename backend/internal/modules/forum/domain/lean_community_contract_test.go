package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The four public answers must agree: the two projections of a post, its own
// answer and the one of a comment.
func TestLeanCommunityPublic(t *testing.T) {
	type in struct {
		State   PublicationState
		Visible bool
	}
	leancontract.Replay(t, "community/forum-public", func(c in) bool {
		visibility := VisibilityHidden
		if c.Visible {
			visibility = VisibilityVisible
		}
		published := time.Unix(1, 0)
		post := Post{ID: "post", Kind: KindEditorial, Category: CategoryFuels, Title: "t", PublicationState: c.State,
			Visibility: visibility, FirstPublishedAt: &published}
		comment := Comment{ID: "comment", PublicationState: c.State, Visibility: visibility}
		_, summary := post.ToSummary()
		_, detail := post.ToDetail()
		public := post.IsPubliclyVisible()
		if (summary == nil) != public || (detail == nil) != public || comment.IsPubliclyVisible() != public {
			t.Errorf("%s visible=%t: the answers differ", c.State, c.Visible)
		}
		return public
	})
}

func TestLeanCommunityText(t *testing.T) {
	type in struct{ What, Raw string }
	type out struct {
		Accepted bool
		Text     string
	}
	leancontract.Replay(t, "community/forum-text", func(c in) out {
		validate := map[string]func(string) (string, error){
			"title": ValidateTopicTitle, "body": ValidateTopicBody, "comment": ValidateCommentBody}[c.What]
		text, err := validate(c.Raw)
		return out{Accepted: err == nil, Text: text}
	})
}

func TestLeanCommunityCategory(t *testing.T) {
	type in struct{ Category string }
	leancontract.Replay(t, "community/forum-category", func(c in) bool {
		category, err := ParseCategory(c.Category)
		return err == nil && string(category) == c.Category
	})
}

func TestLeanCommunityRegion(t *testing.T) {
	type in struct {
		UF           string
		Municipality *int
	}
	leancontract.Replay(t, "community/forum-region", func(c in) bool {
		return ValidateTopicRegion(c.UF, c.Municipality) == nil
	})
}

func TestLeanCommunityReaction(t *testing.T) {
	type in struct {
		Likes, Dislikes int64
		From, To        string
	}
	type out struct{ Likes, Dislikes int64 }
	leancontract.Replay(t, "community/forum-reaction", func(c in) out {
		from, errFrom := ParseReaction(c.From)
		to, errTo := ParseReaction(c.To)
		if errFrom != nil || errTo != nil {
			t.Fatal(errFrom, errTo)
		}
		return out(ReactionCounts{Likes: c.Likes, Dislikes: c.Dislikes}.Apply(from, to))
	})
}

func TestLeanCommunityReplyCursor(t *testing.T) {
	type in struct {
		Sort                      string
		Likes, Dislikes, Sequence int64
	}
	type out struct {
		Cursor string
		Score  int64
		Ranked bool
	}
	leancontract.Replay(t, "community/forum-reply-cursor", func(c in) out {
		sort, err := ParseReplySort(c.Sort)
		if err != nil {
			t.Fatal(err)
		}
		reply := Comment{LikeCount: c.Likes, DislikeCount: c.Dislikes, Sequence: c.Sequence}
		cursor := FormatReplyCursor(sort, reply)
		// The next page must start from the same place.
		read, err := ParseReplyCursor(sort, cursor)
		if err != nil || read.Sequence != c.Sequence || (read.Score != nil) != sort.Ranked() ||
			(read.Score != nil && *read.Score != sort.Score(reply)) {
			t.Errorf("%s: %q reads as %+v, %v", c.Sort, cursor, read, err)
		}
		return out{Cursor: cursor, Score: sort.Score(reply), Ranked: sort.Ranked()}
	})
}

func TestLeanCommunityBulletin(t *testing.T) {
	type in struct {
		Sum, Stations    int64
		PreviousSum      int64 `json:"previous_sum"`
		PreviousStations int64 `json:"previous_stations"`
	}
	leancontract.Replay(t, "community/forum-bulletin", func(c in) string {
		input := bulletinInput()
		input.CurrentSumMilliBrl, input.CurrentObservationCount = c.Sum, c.Stations
		input.CurrentSampledStations, input.CurrentSourceStations, input.CurrentSourceObservations = c.Stations, 1000, 1000
		input.PreviousSumMilliBrl, input.PreviousObservationCount = c.PreviousSum, c.PreviousStations
		input.PreviousSampledStations = c.PreviousStations
		input.PreviousSourceStations, input.PreviousSourceObservations = 1000, 1000
		draft, err := BuildBulletinDraft(input)
		if err != nil {
			return ""
		}
		return draft.Excerpt
	})
}

func TestLeanCommunityCanWait(t *testing.T) {
	type in struct {
		Kind    PostKind
		State   PublicationState
		Visible bool
	}
	leancontract.Replay(t, "community/forum-can-wait", func(c in) bool {
		visibility := VisibilityHidden
		if c.Visible {
			visibility = VisibilityVisible
		}
		return (&Post{Kind: c.Kind, PublicationState: c.State, Visibility: visibility}).CanSchedule() == nil
	})
}

func TestLeanCommunityOrigin(t *testing.T) {
	type in struct {
		Kind                                    PostKind
		Sourced, Dated, Author, Origin, Removed bool
		Rights                                  string
	}
	names := map[error]string{nil: "", ErrMissingSource: "source", ErrMissingSourceDate: "source date",
		ErrMissingRights: "rights", ErrMissingBulletinProvenance: "provenance",
		ErrTopicCannotHaveSource: "no source", ErrMissingAuthor: "author", ErrInvalidPostKind: "kind"}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "community/forum-origin", func(c in) string {
		var answers []string
		statuses := []RightsStatus{"APPROVED"}
		if c.Rights == "OTHER" {
			statuses = []RightsStatus{RightsPending, RightsDenied, ""}
		}
		for _, status := range statuses {
			p := &Post{Kind: c.Kind, Category: CategoryFuels, Title: "Title", PublicationState: StateDraft}
			if c.Sourced {
				p.SourceID = "source"
			}
			if c.Rights != "" {
				p.Source = &Source{RightsStatus: status}
			}
			if c.Dated {
				p.SourcePublishedAt = &at
			}
			if c.Author {
				p.AuthorAccountID = "author"
			}
			if c.Origin {
				key := "key"
				p.BulletinKey, p.BulletinGroupKey, p.BulletinProvenance = &key, &key, &BulletinProvenance{}
			}
			if c.Removed {
				p.PublicationState = StateRemoved
			}
			name, known := names[p.Validate()]
			if !known {
				t.Errorf("%+v: %v", c, p.Validate())
			}
			answers = append(answers, name)
		}
		for _, other := range answers[1:] {
			if other != answers[0] {
				t.Errorf("%+v: the statuses differ: %v", c, answers)
			}
		}
		return answers[0]
	})
}
