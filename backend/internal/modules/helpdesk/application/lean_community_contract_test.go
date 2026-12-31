package application_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanStore answers every read with a file in the given state and accepts
// every report.
type leanStore struct {
	application.Store
	state domain.FileState
	held  time.Time
}

func (s *leanStore) FileByID(_ context.Context, id string) (application.StoredFile, error) {
	file := application.StoredFile{FinalKey: "final", ThumbnailKey: "small", ThumbnailBytes: 3,
		Declared: domain.MaxPictureBytes, HeldUntil: s.held}
	file.ID, file.Kind, file.State, file.Bytes = id, domain.Picture, s.state, 5
	return file, nil
}

func (s *leanStore) OwnerFile(ctx context.Context, _, id string) (application.StoredFile, error) {
	return s.FileByID(ctx, id)
}

func (s *leanStore) ReserveFile(ctx context.Context, n application.NewFile) (application.StoredFile, error) {
	return s.FileByID(ctx, n.ID)
}

func (s *leanStore) CreateReport(context.Context, application.NewReport) (application.Report, error) {
	return application.Report{}, nil
}

func leanID(n int) string { return fmt.Sprintf("0000000a-0000-4000-8000-%012d", n) }

func TestLeanCommunityAddress(t *testing.T) {
	type in struct {
		Issued, Used string
		SameFile     bool `json:"same_file"`
		SameDetail   bool `json:"same_detail"`
		Now          int64
		State        domain.FileState
	}
	made := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	leancontract.Replay(t, "community/helpdesk-address", func(c in) string {
		now := made
		store := &leanStore{state: domain.Ready, held: made.Add(24 * time.Hour)}
		service := &application.Service{Store: store, Secret: []byte(strings.Repeat("synthetic", 4)),
			NewID: func() (string, error) { return leanID(1), nil }, Clock: func() time.Time { return now }}
		var address string
		switch c.Issued {
		case "part":
			store.state = domain.Reserved
			upload, err := service.Reserve(t.Context(), leanID(9), application.Declaration{ClientToken: leanID(8),
				Kind: string(domain.Picture), Bytes: domain.MaxPictureBytes, SHA256: strings.Repeat("a", 64)})
			if err != nil || len(upload.Parts) != 3 {
				t.Fatal(upload, err)
			}
			address = upload.Parts[1].URL
		case "file":
			link, err := service.Link(t.Context(), leanID(9), leanID(1))
			if err != nil {
				t.Fatal(err)
			}
			address = link.URL
		case "small-copy":
			address = service.ThumbnailAddress(leanID(1))
		case "support":
			address = service.AdminLink(leanID(1), "member:1").URL
		}
		parsed, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		expires, token := parsed.Query().Get("expires"), parsed.Query().Get("token")
		now, store.state = made.Add(time.Duration(c.Now)*time.Second), c.State
		file, detail := leanID(1), 1
		if !c.SameFile {
			file = leanID(2)
		}
		if !c.SameDetail {
			detail = 2
		}
		switch c.Used {
		case "part":
			_, err = service.Part(t.Context(), file, strconv.Itoa(detail), expires, token)
		case "file":
			_, err = service.Content(t.Context(), file, expires, token)
		case "small-copy":
			_, err = service.ThumbnailContent(t.Context(), file, expires, token)
		case "support":
			_, err = service.AdminContent(t.Context(), file, "member:"+strconv.Itoa(detail), expires, token)
		}
		switch {
		case err == nil:
			return "opened"
		case errors.Is(err, application.ErrForbidden):
			return "forbidden"
		case errors.Is(err, application.ErrConflict):
			return "conflict"
		case errors.Is(err, application.ErrNotFound):
			return "missing"
		default:
			return err.Error()
		}
	})
}

func TestLeanCommunityAttached(t *testing.T) {
	type in struct{ Files []int }
	service := &application.Service{Store: &leanStore{}, NewID: func() (string, error) { return leanID(1), nil }}
	leancontract.Replay(t, "community/helpdesk-attached", func(c in) bool {
		files := make([]string, 0, len(c.Files))
		for at, n := range c.Files {
			id := leanID(n)
			if at%2 == 1 {
				id = strings.ToUpper(id)
			}
			files = append(files, id)
		}
		_, err := service.CreateReport(t.Context(), leanID(9), application.ReportInput{ClientToken: leanID(8),
			Category: string(domain.Other), Subject: "synthetic", Body: "synthetic", FileIDs: files})
		return err == nil
	})
}

// leanCuts records the dates that one sweep gives to the store.
type leanCuts struct {
	Uploaded   int64 `json:"uploaded_before"`
	Files      int64 `json:"files_closed_before"`
	Text       int64 `json:"text_closed_before"`
	Unfinished int64 `json:"unfinished_before"`
}

type leanSweepStore struct {
	application.SweepStore
	cuts leanCuts
}

func (s *leanSweepStore) CloseQuiet(context.Context, time.Time, int) (int64, error) { return 0, nil }

func (s *leanSweepStore) RemoveFiles(_ context.Context, uploaded, closed time.Time, _ int) (int64, error) {
	s.cuts.Uploaded, s.cuts.Files = uploaded.Unix(), closed.Unix()
	return 0, nil
}

func (s *leanSweepStore) DeleteReports(_ context.Context, closed time.Time, _ int) (int64, error) {
	s.cuts.Text = closed.Unix()
	return 0, nil
}

func (s *leanSweepStore) ExpireUploads(
	_ context.Context, created time.Time, _ int,
) ([]application.ExpiredUpload, error) {
	s.cuts.Unfinished = created.Unix()
	return nil, nil
}

func (s *leanSweepStore) DeleteExpiredAccess(context.Context, time.Time) error { return nil }

func TestLeanCommunityRetention(t *testing.T) {
	type in struct{ Now int64 }
	leancontract.Replay(t, "community/helpdesk-retention", func(c in) leanCuts {
		store := &leanSweepStore{}
		sweeper := application.Sweeper{Store: store, Clock: func() time.Time { return time.Unix(c.Now, 0) }}
		if err := sweeper.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		return store.cuts
	})
}
