package http

import (
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
)

type draftReview app.DraftReview

func (draftReview) Credentials() orgapi.Session { return orgapi.Session{} }

func (v *draftReview) UnmarshalJSON(raw []byte) error {
	var in app.DraftReview
	if len(raw) > client.MaxBody || httpapi.DecodeJSON(raw, &in) != nil ||
		checkFields(raw, false, "draft_id", "regime", "competence", "provider_city", "service_city", "service_code") != nil {
		return orgapi.Malformed
	}
	*v = draftReview(in)
	return nil
}
