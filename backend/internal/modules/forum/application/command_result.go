package application

import (
	"context"
	"encoding/json"

	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
)

// commandResult is all that the stored result of a command keeps about a
// comment or a topic: a removal or an erasure clears the row of the text, never
// a copy of it (B-BR-FOR-13).
type commandResult struct {
	ID               string                  `json:"id"`
	Revision         int                     `json:"revision"`
	PublicationState domain.PublicationState `json:"publication_state"`
	Visibility       domain.Visibility       `json:"visibility"`
}

// storedPost is the result to keep for a repeated command. Only a topic belongs
// to a person; an editorial post is kept whole.
func storedPost(p *domain.Post) ([]byte, error) {
	if p.Kind != domain.KindTopic {
		return json.Marshal(p)
	}
	return json.Marshal(commandResult{ID: p.ID, Revision: p.Revision, PublicationState: p.PublicationState, Visibility: p.Visibility})
}

// postAnswer is the post as this command left it, or, for a repeated command on
// a topic, the text of now under the decision of then.
func (s *AdminService) postAnswer(ctx context.Context, done *domain.Post, res adminapp.MutationResult) (*domain.Post, error) {
	if done != nil {
		return done, nil
	}
	var whole domain.Post
	if err := json.Unmarshal(res.Body, &whole); err != nil {
		return nil, err
	}
	if whole.Kind != "" {
		return &whole, nil
	}
	var stored commandResult
	if err := json.Unmarshal(res.Body, &stored); err != nil {
		return nil, err
	}
	post, err := s.Store.GetPostByID(ctx, stored.ID)
	if err != nil {
		return nil, err
	}
	post.Revision, post.PublicationState, post.Visibility = stored.Revision, stored.PublicationState, stored.Visibility
	return post, nil
}

// commentAnswer does the same for a reviewed comment.
func (s *AdminService) commentAnswer(ctx context.Context, done *AdminCommentView, res adminapp.MutationResult) (*AdminCommentView, error) {
	if done != nil {
		return done, nil
	}
	var stored commandResult
	if err := json.Unmarshal(res.Body, &stored); err != nil {
		return nil, err
	}
	comment, err := s.Comments.GetCommentByID(ctx, stored.ID)
	if err != nil {
		return nil, err
	}
	view := adminCommentView(*comment)
	view.Revision, view.PublicationState, view.Visibility = stored.Revision, stored.PublicationState, stored.Visibility
	return &view, nil
}
