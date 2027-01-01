package http

import (
	"bytes"
	"context"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

// journalRead has no filter: the answer names no document to filter by.
type journalRead struct{}

func (v *journalRead) UnmarshalJSON(raw []byte) error {
	type plain journalRead
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) || httpapi.DecodeJSON(raw, (*plain)(v)) != nil {
		return orgapi.Malformed
	}
	return nil
}

func (journalRead) Credentials() orgapi.Session { return orgapi.Session{} }

func registerJournal(router chi.Router, service app.JournalViewer, gateway orgapi.Gateway, auth access.Authorization) error {
	return register(router, "journal/read", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, _ journalRead) (any, error) {
		return service.JournalStatus(ctx, p)
	})
}
