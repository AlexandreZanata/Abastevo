package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	forumsql "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/forum"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/domain"
)

func commentQuotaSubjectHourly(accountID string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("forum:quota:comment:hour:%s", accountID)))
	return hex.EncodeToString(sum[:])
}

func commentQuotaSubjectDaily(accountID string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("forum:quota:comment:day:%s", accountID)))
	return hex.EncodeToString(sum[:])
}

func mapCommentRowToDomain(r forumsql.ForumComment) *domain.Comment {
	var parentID *string
	if r.ParentID.Valid {
		pid := uuidString(r.ParentID)
		parentID = &pid
	}
	var pubAt *time.Time
	if r.PublishedAt.Valid {
		t := r.PublishedAt.Time.UTC()
		pubAt = &t
	}
	return &domain.Comment{
		ID:                uuidString(r.ID),
		PostID:            uuidString(r.PostID),
		AuthorAccountID:   uuidString(r.AuthorAccountID),
		PublicAlias:       r.PublicAlias,
		ParentID:          parentID,
		Depth:             r.Depth,
		Sequence:          r.Sequence,
		BodyText:          r.BodyText,
		Revision:          int(r.Revision),
		PublicationState:  domain.PublicationState(r.PublicationState),
		Visibility:        domain.Visibility(r.Visibility),
		CreatedAt:         r.CreatedAt.Time.UTC(),
		UpdatedAt:         r.UpdatedAt.Time.UTC(),
		PublishedAt:       pubAt,
		CreateOperationID: uuidString(r.CreateOperationID),
		BodySHA256:        r.BodySha256,
		LikeCount:         r.LikeCount,
		DislikeCount:      r.DislikeCount,
	}
}

// CreateComment atomically verifies quotas, locks post and parent, assigns scoped sequence,
// and inserts a new pending_review comment. Replays return the existing comment if content matches.
func (s *Store) CreateComment(ctx context.Context, cmd application.CreateCommentCommand) (application.CommentResult, error) {
	postUUID, err := mustUUID(cmd.PostID)
	if err != nil {
		return application.CommentResult{}, domain.ErrPostNotFound
	}
	authorUUID, err := mustUUID(cmd.AuthorAccountID)
	if err != nil {
		return application.CommentResult{}, domain.ErrMissingAuthor
	}
	opUUID, err := mustUUID(cmd.OperationID)
	if err != nil {
		return application.CommentResult{}, fmt.Errorf("forum: invalid operation id: %w", err)
	}

	bodySHA := sha256Hex(cmd.BodyText)

	// Idempotency check: see if (author_account_id, create_operation_id) already exists
	existing, err := s.queries.GetCommentByOperationID(ctx, forumsql.GetCommentByOperationIDParams{
		AuthorAccountID:   authorUUID,
		CreateOperationID: opUUID,
	})
	if err == nil {
		if existing.BodySha256 == bodySHA {
			return application.CommentResult{
				Comment:  mapCommentRowToDomain(existing),
				Replayed: true,
			}, nil
		}
		return application.CommentResult{}, domain.ErrConflictingOperation
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return application.CommentResult{}, fmt.Errorf("forum: check existing comment: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return application.CommentResult{}, fmt.Errorf("forum: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	if cmd.Guard != nil {
		if err := cmd.Guard(ctx, tx); err != nil {
			return application.CommentResult{}, err
		}
	}

	qtx := s.queries.WithTx(tx)

	// 1. Quota check (if limiter configured)
	if err := checkQuota(ctx, tx, s.quotas.CommentHourly, commentQuotaSubjectHourly(cmd.AuthorAccountID)); err != nil {
		return application.CommentResult{}, err
	}
	if err := checkQuota(ctx, tx, s.quotas.CommentDaily, commentQuotaSubjectDaily(cmd.AuthorAccountID)); err != nil {
		return application.CommentResult{}, err
	}

	// 2. Lock post and verify state/comments_enabled
	postRow, err := qtx.LockPostForComment(ctx, postUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return application.CommentResult{}, domain.ErrPostNotFound
		}
		return application.CommentResult{}, fmt.Errorf("forum: lock post: %w", err)
	}
	if postRow.PublicationState != string(domain.StatePublished) || postRow.Visibility != string(domain.VisibilityVisible) {
		return application.CommentResult{}, domain.ErrPostNotCommentable
	}
	if !postRow.CommentsEnabled {
		return application.CommentResult{}, domain.ErrPostCommentsDisabled
	}

	// 3. Lock parent comment (if reply)
	var parentUUID pgtype.UUID
	var depth int16
	if cmd.ParentID != nil && *cmd.ParentID != "" {
		pUUID, err := mustUUID(*cmd.ParentID)
		if err != nil {
			return application.CommentResult{}, domain.ErrParentCommentNotFound
		}
		parentRow, err := qtx.LockParentComment(ctx, pUUID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return application.CommentResult{}, domain.ErrParentCommentNotFound
			}
			return application.CommentResult{}, fmt.Errorf("forum: lock parent comment: %w", err)
		}
		if parentRow.PostID != postUUID {
			return application.CommentResult{}, domain.ErrCrossPostParent
		}
		if parentRow.Depth != 0 {
			return application.CommentResult{}, domain.ErrInvalidCommentDepth
		}
		if parentRow.PublicationState != string(domain.StatePublished) || parentRow.Visibility != string(domain.VisibilityVisible) {
			return application.CommentResult{}, domain.ErrParentCommentNotVisible
		}
		parentUUID = pUUID
		depth = 1
	}

	// 4. Check live comment count for author across forum
	liveCount, err := qtx.CountLiveCommentsByAuthor(ctx, authorUUID)
	if err != nil {
		return application.CommentResult{}, fmt.Errorf("forum: count live comments: %w", err)
	}
	if liveCount >= application.MaxLiveCommentsPerAccount {
		return application.CommentResult{}, domain.ErrCommentLiveQuotaExceeded
	}

	// 5. Sequence assignment & bump
	assignedSeq := postRow.NextCommentSequence
	if err := qtx.BumpPostCommentSequence(ctx, postUUID); err != nil {
		return application.CommentResult{}, fmt.Errorf("forum: bump post sequence: %w", err)
	}

	// 6. Insert comment
	commentUUID := newUUIDBytes()
	now := time.Now().UTC()
	created, err := qtx.InsertComment(ctx, forumsql.InsertCommentParams{
		ID:                commentUUID,
		PostID:            postUUID,
		AuthorAccountID:   authorUUID,
		PublicAlias:       cmd.PublicAlias,
		ParentID:          parentUUID,
		Depth:             depth,
		Sequence:          assignedSeq,
		BodyText:          cmd.BodyText,
		Revision:          1,
		PublicationState:  string(domain.StatePendingReview),
		Visibility:        string(domain.VisibilityVisible),
		CreatedAt:         pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:         pgtype.Timestamptz{Time: now, Valid: true},
		PublishedAt:       pgtype.Timestamptz{},
		CreateOperationID: opUUID,
		BodySha256:        bodySHA,
	})
	if err != nil {
		return application.CommentResult{}, fmt.Errorf("forum: insert comment: %w", err)
	}

	// 7. Record change in forum_changes
	changeID := newUUIDBytes()
	if err := qtx.RecordForumChange(ctx, forumsql.RecordForumChangeParams{
		ID:             changeID,
		TargetType:     "COMMENT",
		TargetID:       commentUUID,
		Revision:       1,
		Action:         "CREATE",
		ActorKind:      "AUTHOR",
		ActorAccountID: authorUUID,
		AdminAuditRef:  "",
		PolicyVersion:  1,
		ReasonCode:     "author-submission",
		PriorState:     "",
		NewState:       string(domain.StatePendingReview),
		CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return application.CommentResult{}, fmt.Errorf("forum: record change: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return application.CommentResult{}, fmt.Errorf("forum: commit tx: %w", err)
	}

	return application.CommentResult{
		Comment:  mapCommentRowToDomain(created),
		Replayed: false,
	}, nil
}

// EditComment updates the comment text under an optimistic concurrency CAS check.
func (s *Store) EditComment(ctx context.Context, cmd application.EditCommentCommand) (*domain.Comment, error) {
	commentUUID, err := mustUUID(cmd.CommentID)
	if err != nil {
		return nil, domain.ErrCommentNotFound
	}
	authorUUID, err := mustUUID(cmd.AuthorAccountID)
	if err != nil {
		return nil, domain.ErrMissingAuthor
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("forum: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	if cmd.Guard != nil {
		if err := cmd.Guard(ctx, tx); err != nil {
			return nil, err
		}
	}

	qtx := s.queries.WithTx(tx)

	existing, err := qtx.GetCommentByIDForUpdate(ctx, commentUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrCommentNotFound
		}
		return nil, fmt.Errorf("forum: lock comment: %w", err)
	}

	if existing.PublicationState == string(domain.StateRemoved) {
		return nil, domain.ErrRemovedIsTerminal
	}
	if existing.AuthorAccountID != authorUUID {
		return nil, domain.ErrCommentAuthorMismatch
	}
	if existing.Revision != int32(cmd.ExpectedRevision) {
		return nil, domain.ErrRevisionMismatch
	}

	bodySHA := sha256Hex(cmd.BodyText)
	updated, err := qtx.UpdateCommentCAS(ctx, forumsql.UpdateCommentCASParams{
		ID:              commentUUID,
		AuthorAccountID: authorUUID,
		Revision:        int32(cmd.ExpectedRevision),
		BodyText:        cmd.BodyText,
		BodySha256:      bodySHA,
	})
	if err != nil {
		return nil, fmt.Errorf("forum: update comment: %w", err)
	}

	now := time.Now().UTC()
	changeID := newUUIDBytes()
	if err := qtx.RecordForumChange(ctx, forumsql.RecordForumChangeParams{
		ID:             changeID,
		TargetType:     "COMMENT",
		TargetID:       commentUUID,
		Revision:       updated.Revision,
		Action:         "EDIT",
		ActorKind:      "AUTHOR",
		ActorAccountID: authorUUID,
		AdminAuditRef:  "",
		PolicyVersion:  1,
		ReasonCode:     "author-edit",
		PriorState:     existing.PublicationState,
		NewState:       string(domain.StatePendingReview),
		CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return nil, fmt.Errorf("forum: record change: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("forum: commit tx: %w", err)
	}

	return mapCommentRowToDomain(updated), nil
}

// RemoveComment performs tombstone removal on an authored comment.
func (s *Store) RemoveComment(ctx context.Context, cmd application.RemoveCommentCommand) (*domain.Comment, error) {
	commentUUID, err := mustUUID(cmd.CommentID)
	if err != nil {
		return nil, domain.ErrCommentNotFound
	}
	authorUUID, err := mustUUID(cmd.AuthorAccountID)
	if err != nil {
		return nil, domain.ErrMissingAuthor
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("forum: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	if cmd.Guard != nil {
		if err := cmd.Guard(ctx, tx); err != nil {
			return nil, err
		}
	}

	qtx := s.queries.WithTx(tx)

	existing, err := qtx.GetCommentByIDForUpdate(ctx, commentUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrCommentNotFound
		}
		return nil, fmt.Errorf("forum: lock comment: %w", err)
	}

	if existing.PublicationState == string(domain.StateRemoved) {
		return nil, domain.ErrRemovedIsTerminal
	}
	if existing.AuthorAccountID != authorUUID {
		return nil, domain.ErrCommentAuthorMismatch
	}
	if existing.Revision != int32(cmd.ExpectedRevision) {
		return nil, domain.ErrRevisionMismatch
	}

	removed, err := qtx.TombstoneComment(ctx, forumsql.TombstoneCommentParams{
		ID:              commentUUID,
		AuthorAccountID: authorUUID,
		Revision:        int32(cmd.ExpectedRevision),
	})
	if err != nil {
		return nil, fmt.Errorf("forum: tombstone comment: %w", err)
	}

	now := time.Now().UTC()
	changeID := newUUIDBytes()
	if err := qtx.RecordForumChange(ctx, forumsql.RecordForumChangeParams{
		ID:             changeID,
		TargetType:     "COMMENT",
		TargetID:       commentUUID,
		Revision:       removed.Revision,
		Action:         "REMOVE",
		ActorKind:      "AUTHOR",
		ActorAccountID: authorUUID,
		AdminAuditRef:  "",
		PolicyVersion:  1,
		ReasonCode:     "author-removal",
		PriorState:     existing.PublicationState,
		NewState:       string(domain.StateRemoved),
		CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return nil, fmt.Errorf("forum: record change: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("forum: commit tx: %w", err)
	}

	return mapCommentRowToDomain(removed), nil
}

// GetCommentByID retrieves a single comment by ID.
func (s *Store) GetCommentByID(ctx context.Context, id string) (*domain.Comment, error) {
	commentUUID, err := mustUUID(id)
	if err != nil {
		return nil, domain.ErrCommentNotFound
	}

	row, err := s.queries.GetCommentByID(ctx, commentUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrCommentNotFound
		}
		return nil, fmt.Errorf("forum: get comment: %w", err)
	}

	return mapCommentRowToDomain(row), nil
}

// ListCommentsByPost retrieves visible published comments for a post.
func (s *Store) ListCommentsByPost(ctx context.Context, query application.ListPostCommentsQuery) ([]domain.Comment, error) {
	postUUID, err := mustUUID(query.PostID)
	if err != nil {
		return nil, domain.ErrPostNotFound
	}

	// Verify post/topic exists and is published+visible (suppresses comments if parent post/topic is hidden/removed/erased)
	post, err := s.queries.GetPostByID(ctx, postUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrPostNotFound
		}
		return nil, fmt.Errorf("forum: check post: %w", err)
	}
	if post.PublicationState != string(domain.StatePublished) || post.Visibility != string(domain.VisibilityVisible) {
		// Return empty slice when parent post/topic is hidden or removed, per B-BR-FOR-09 / FOR-22
		return []domain.Comment{}, nil
	}
	// Revoked source rights or an inactive topic author suppress comments too.
	if public, err := s.isPublicPost(ctx, postUUID); err != nil || !public {
		return []domain.Comment{}, err
	}

	limit := int32(query.Limit)
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var cursorSeq, cursorScore pgtype.Int8
	if query.CursorSequence != nil {
		cursorSeq = pgtype.Int8{Int64: *query.CursorSequence, Valid: true}
	}
	if query.CursorScore != nil {
		cursorScore = pgtype.Int8{Int64: *query.CursorScore, Valid: true}
	}

	var rows []forumsql.ForumComment
	switch query.Sort {
	case domain.ReplySortRecent:
		rows, err = s.queries.ListCommentsByPostRecent(ctx, forumsql.ListCommentsByPostRecentParams{
			PostID: postUUID, Limit: limit, CursorSequence: cursorSeq,
		})
	case domain.ReplySortLiked:
		rows, err = s.queries.ListCommentsByPostLiked(ctx, forumsql.ListCommentsByPostLikedParams{
			PostID: postUUID, Limit: limit, CursorScore: cursorScore, CursorSequence: cursorSeq,
		})
	case domain.ReplySortRelevant:
		rows, err = s.queries.ListCommentsByPostRelevant(ctx, forumsql.ListCommentsByPostRelevantParams{
			PostID: postUUID, Limit: limit, CursorScore: cursorScore, CursorSequence: cursorSeq,
		})
	default:
		rows, err = s.queries.ListCommentsByPost(ctx, forumsql.ListCommentsByPostParams{
			PostID: postUUID, Limit: limit, CursorSequence: cursorSeq,
		})
	}
	if err != nil {
		return nil, fmt.Errorf("forum: list comments by post: %w", err)
	}

	parentUUIDs := make([]pgtype.UUID, 0, len(rows))
	for _, r := range rows {
		parentUUIDs = append(parentUUIDs, r.ID)
	}

	replyCountsMap := make(map[string]int, len(rows))
	if len(parentUUIDs) > 0 {
		counts, err := s.queries.CountPublishedRepliesForParents(ctx, parentUUIDs)
		if err == nil {
			for _, c := range counts {
				if c.ParentID.Valid {
					replyCountsMap[uuidString(c.ParentID)] = int(c.ReplyCount)
				}
			}
		}
	}

	// B-BR-FOR-18: each reply's best answer comes with the page, so the
	// conversation reads without one request per thread.
	topReplies := make(map[string]*domain.Comment, len(rows))
	if query.WithTopReplies && len(parentUUIDs) > 0 {
		previews, err := s.queries.ListTopRepliesForParents(ctx, parentUUIDs)
		if err != nil {
			return nil, fmt.Errorf("forum: list top replies: %w", err)
		}
		for _, r := range previews {
			preview := mapCommentRowToDomain(r)
			topReplies[uuidString(r.ParentID)] = preview
		}
	}

	out := make([]domain.Comment, 0, len(rows))
	for _, r := range rows {
		c := mapCommentRowToDomain(r)
		c.ReplyCount = replyCountsMap[c.ID]
		c.TopReply = topReplies[c.ID]
		out = append(out, *c)
	}
	return out, nil
}

// ListRepliesByParent retrieves visible published replies for a parent comment.
func (s *Store) ListRepliesByParent(ctx context.Context, query application.ListCommentRepliesQuery) ([]domain.Comment, error) {
	parentUUID, err := mustUUID(query.ParentID)
	if err != nil {
		return nil, domain.ErrParentCommentNotFound
	}

	// Verify parent exists and is published+visible (suppresses replies if parent is hidden/removed)
	parent, err := s.queries.GetCommentByID(ctx, parentUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrParentCommentNotFound
		}
		return nil, fmt.Errorf("forum: check parent: %w", err)
	}
	if parent.PublicationState != string(domain.StatePublished) || parent.Visibility != string(domain.VisibilityVisible) {
		// Return empty slice when parent is hidden or removed, per B-BR-FOR-09
		return []domain.Comment{}, nil
	}
	// Replies follow their post: a hidden, removed or non-public post
	// suppresses them even while the parent comment stays visible.
	if public, err := s.isPublicPost(ctx, parent.PostID); err != nil || !public {
		return []domain.Comment{}, err
	}

	limit := int32(query.Limit)
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var cursorSeq pgtype.Int8
	if query.CursorSequence != nil {
		cursorSeq = pgtype.Int8{Int64: *query.CursorSequence, Valid: true}
	}

	rows, err := s.queries.ListRepliesByParent(ctx, forumsql.ListRepliesByParentParams{
		ParentID:       parentUUID,
		Limit:          limit,
		CursorSequence: cursorSeq,
	})
	if err != nil {
		return nil, fmt.Errorf("forum: list replies by parent: %w", err)
	}

	out := make([]domain.Comment, 0, len(rows))
	for _, r := range rows {
		out = append(out, *mapCommentRowToDomain(r))
	}
	return out, nil
}

// PublishComment approves a pending_review comment and marks it published.
func (s *Store) PublishComment(ctx context.Context, commentID string) (*domain.Comment, error) {
	return s.reviewComment(ctx, commentID, true)
}

// RejectComment rejects a pending_review comment and hides it.
func (s *Store) RejectComment(ctx context.Context, commentID string) (*domain.Comment, error) {
	return s.reviewComment(ctx, commentID, false)
}

func (s *Store) reviewComment(ctx context.Context, commentID string, approve bool) (*domain.Comment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("forum: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	auditRef := "editorial-rejection"
	if approve {
		auditRef = "editorial-approval"
	}
	reviewed, err := s.ReviewCommentTx(ctx, tx, commentID, 0, approve, auditRef)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("forum: commit tx: %w", err)
	}
	return reviewed, nil
}

// ReviewCommentTx approves or rejects a PENDING_REVIEW comment inside the
// caller's transaction. A positive expectedRevision must match the locked
// row, so an owner edit after review is never approved unseen.
func (s *Store) ReviewCommentTx(ctx context.Context, tx pgx.Tx, commentID string, expectedRevision int, approve bool, auditRef string) (*domain.Comment, error) {
	commentUUID, err := mustUUID(commentID)
	if err != nil {
		return nil, domain.ErrCommentNotFound
	}
	qtx := s.queries.WithTx(tx)

	existing, err := qtx.GetCommentByIDForUpdate(ctx, commentUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrCommentNotFound
		}
		return nil, fmt.Errorf("forum: lock comment: %w", err)
	}
	if expectedRevision > 0 && int(existing.Revision) != expectedRevision {
		return nil, domain.ErrRevisionMismatch
	}
	if existing.PublicationState != string(domain.StatePendingReview) {
		return nil, fmt.Errorf("forum: comment not in pending_review state: %s: %w", existing.PublicationState, domain.ErrInvalidTransition)
	}

	var reviewed forumsql.ForumComment
	action, reasonCode, newState := "REJECT", "editorial-reject", domain.StateRejected
	if approve {
		action, reasonCode, newState = "PUBLISH", "editorial-publish", domain.StatePublished
		reviewed, err = qtx.PublishComment(ctx, commentUUID)
	} else {
		reviewed, err = qtx.RejectComment(ctx, commentUUID)
	}
	if err != nil {
		return nil, fmt.Errorf("forum: review comment: %w", err)
	}

	if err := qtx.RecordForumChange(ctx, forumsql.RecordForumChangeParams{
		ID:             newUUIDBytes(),
		TargetType:     "COMMENT",
		TargetID:       commentUUID,
		Revision:       reviewed.Revision,
		Action:         action,
		ActorKind:      "ADMIN",
		ActorAccountID: pgtype.UUID{},
		AdminAuditRef:  auditRef,
		PolicyVersion:  1,
		ReasonCode:     reasonCode,
		PriorState:     existing.PublicationState,
		NewState:       string(newState),
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}); err != nil {
		return nil, fmt.Errorf("forum: record change: %w", err)
	}
	// Comments are premoderated, so a reply becomes visible here, not at
	// creation. Only the first publication notifies; a re-review after an
	// owner edit keeps published_at and stays silent.
	if approve && !existing.PublishedAt.Valid && s.Replies != nil {
		if err := s.notifyReply(ctx, qtx, tx, reviewed); err != nil {
			return nil, fmt.Errorf("forum: reply notice: %w", err)
		}
	}
	return mapCommentRowToDomain(reviewed), nil
}

// notifyReply hands a just-published comment to the reply port when it is
// publicly visible: the comment, its parent (for an answer) and the post
// must all be published and visible, and the post needs an account author.
func (s *Store) notifyReply(ctx context.Context, qtx *forumsql.Queries, tx pgx.Tx, c forumsql.ForumComment) error {
	if c.Visibility != string(domain.VisibilityVisible) {
		return nil
	}
	if c.ParentID.Valid {
		parent, err := qtx.GetCommentByID(ctx, c.ParentID)
		if err != nil {
			return err
		}
		if parent.PublicationState != string(domain.StatePublished) || parent.Visibility != string(domain.VisibilityVisible) {
			return nil
		}
	}
	post, err := qtx.GetPostByID(ctx, c.PostID)
	if err != nil {
		return err
	}
	if !post.AuthorAccountID.Valid || post.PublicationState != string(domain.StatePublished) || post.Visibility != string(domain.VisibilityVisible) {
		return nil
	}
	return s.Replies(ctx, tx, application.ReplyNotice{
		PostID: uuidString(post.ID), PostTitle: post.Title, PostAuthorAccountID: uuidString(post.AuthorAccountID),
		CommentID: uuidString(c.ID), CommentAuthorAccountID: uuidString(c.AuthorAccountID), AuthorName: c.PublicAlias,
	})
}

// ListCommentsPendingReview returns the oldest unreviewed comments after an
// optional (created_at, id) keyset cursor.
func (s *Store) ListCommentsPendingReview(ctx context.Context, cursorCreatedAt *time.Time, cursorID *string, limit int) ([]application.PendingComment, error) {
	params := forumsql.ListCommentsPendingReviewParams{PageLimit: int32(limit)}
	if cursorCreatedAt != nil && cursorID != nil {
		uid, err := mustUUID(*cursorID)
		if err != nil {
			return nil, domain.ErrInvalidCursor
		}
		params.CursorCreatedAt = pgtype.Timestamptz{Time: *cursorCreatedAt, Valid: true}
		params.CursorID = uid
	}
	rows, err := s.queries.ListCommentsPendingReview(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("forum: list comments pending review: %w", err)
	}
	out := make([]application.PendingComment, 0, len(rows))
	for _, r := range rows {
		item := application.PendingComment{Comment: *mapCommentRowToDomain(r.ForumComment), PostTitle: r.PostTitle}
		if r.ParentText.Valid {
			item.ParentText = &r.ParentText.String
		}
		out = append(out, item)
	}
	return out, nil
}

// ListCommentsByAccount returns all comments authored by the specified account ID,
// including unapproved (PENDING_REVIEW), published, and removed comments, sorted by ID.
func (s *Store) ListCommentsByAccount(ctx context.Context, accountID string) ([]domain.Comment, error) {
	accUUID, err := mustUUID(accountID)
	if err != nil {
		return nil, domain.ErrTargetInvalid
	}

	rows, err := s.queries.ListCommentsByAuthor(ctx, accUUID)
	if err != nil {
		return nil, fmt.Errorf("forum: list comments by author: %w", err)
	}

	out := make([]domain.Comment, 0, len(rows))
	for _, row := range rows {
		c := mapCommentRowToDomain(row)
		out = append(out, *c)
	}
	return out, nil
}

// EraseAccountBatch scrubs and tombstones at most limit topics and comments for the specified account ID.
// Returns done = true when no more unscrubbed topics or comments remain for the account.
func (s *Store) EraseAccountBatch(ctx context.Context, accountID string, limit int) (bool, int, error) {
	if limit <= 0 {
		limit = 50
	}
	accUUID, err := mustUUID(accountID)
	if err != nil {
		return false, 0, domain.ErrTargetInvalid
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, 0, fmt.Errorf("forum: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)

	now := time.Now().UTC()
	erasedCount := 0

	// 1. Scrub pending topics authored by account
	pendingTopicIDs, err := qtx.PendingEraseTopicsByAuthor(ctx, forumsql.PendingEraseTopicsByAuthorParams{
		AuthorAccountID: accUUID,
		Limit:           int32(limit),
	})
	if err != nil {
		return false, 0, fmt.Errorf("forum: pending erase topics: %w", err)
	}

	for _, tid := range pendingTopicIDs {
		scrubbed, err := qtx.ScrubTopicForErasure(ctx, tid)
		if err != nil {
			return false, 0, fmt.Errorf("forum: scrub topic: %w", err)
		}

		changeID := newUUIDBytes()
		if err := qtx.RecordForumChange(ctx, forumsql.RecordForumChangeParams{
			ID:             changeID,
			TargetType:     "POST",
			TargetID:       tid,
			Revision:       scrubbed.Revision,
			Action:         "REMOVE",
			ActorKind:      "SYSTEM",
			ActorAccountID: accUUID,
			AdminAuditRef:  "account-erasure",
			PolicyVersion:  1,
			ReasonCode:     "erasure-scrub",
			PriorState:     scrubbed.PublicationState,
			NewState:       string(domain.StateRemoved),
			CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			return false, 0, fmt.Errorf("forum: record topic erasure change: %w", err)
		}
		erasedCount++
	}

	// 2. Scrub pending comments with remaining batch budget
	remainingLimit := limit - len(pendingTopicIDs)
	if remainingLimit > 0 {
		pendingCommentIDs, err := qtx.PendingEraseCommentsByAuthor(ctx, forumsql.PendingEraseCommentsByAuthorParams{
			AuthorAccountID: accUUID,
			Limit:           int32(remainingLimit),
		})
		if err != nil {
			return false, 0, fmt.Errorf("forum: pending erase comments: %w", err)
		}

		for _, cid := range pendingCommentIDs {
			scrubbed, err := qtx.ScrubCommentForErasure(ctx, cid)
			if err != nil {
				return false, 0, fmt.Errorf("forum: scrub comment: %w", err)
			}

			changeID := newUUIDBytes()
			if err := qtx.RecordForumChange(ctx, forumsql.RecordForumChangeParams{
				ID:             changeID,
				TargetType:     "COMMENT",
				TargetID:       cid,
				Revision:       scrubbed.Revision,
				Action:         "REMOVE",
				ActorKind:      "SYSTEM",
				ActorAccountID: accUUID,
				AdminAuditRef:  "account-erasure",
				PolicyVersion:  1,
				ReasonCode:     "erasure-scrub",
				PriorState:     scrubbed.PublicationState,
				NewState:       string(domain.StateRemoved),
				CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
			}); err != nil {
				return false, 0, fmt.Errorf("forum: record comment erasure change: %w", err)
			}
			erasedCount++
		}
	}

	// 3. Scrub the reporter's free-text report detail. Moderation cases
	// never receive that text (see ReportCaseDetail).
	remainingLimit = limit - erasedCount
	if remainingLimit > 0 {
		reports, err := qtx.PendingEraseReportsByAccount(ctx, forumsql.PendingEraseReportsByAccountParams{
			AccountID: accUUID,
			Limit:     int32(remainingLimit),
		})
		if err != nil {
			return false, 0, fmt.Errorf("forum: pending erase reports: %w", err)
		}
		for _, rep := range reports {
			if err := qtx.ScrubForumReportDetail(ctx, rep.ID); err != nil {
				return false, 0, fmt.Errorf("forum: scrub report detail: %w", err)
			}
			erasedCount++
		}
	}

	hasPendingReports, err := qtx.HasPendingAccountReportErasure(ctx, accUUID)
	if err != nil {
		return false, 0, fmt.Errorf("forum: has pending report erasure: %w", err)
	}

	hasPendingTopics, err := qtx.HasPendingAuthorTopicErasure(ctx, accUUID)
	if err != nil {
		return false, 0, fmt.Errorf("forum: has pending topic erasure: %w", err)
	}

	hasPendingComments, err := qtx.HasPendingAuthorCommentErasure(ctx, accUUID)
	if err != nil {
		return false, 0, fmt.Errorf("forum: has pending comment erasure: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return false, 0, fmt.Errorf("forum: commit erasure tx: %w", err)
	}

	done := !hasPendingTopics && !hasPendingComments && !hasPendingReports
	return done, erasedCount, nil
}
