package main

import (
	"net/http"
	"strings"

	documentapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/document/application"
	evidencestorage "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	evidencedomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
	helpdeskdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
	media "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgmedia/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

func requestBodyLimit(cfg config.Config) func(*http.Request) int64 {
	return func(r *http.Request) int64 {
		if r.Method == http.MethodPost && (r.URL.Path == "/v1/fiscal/webhook" || r.URL.Path == "/v1/revendas/webhook" || r.URL.Path == "/v1/pauta/webhook" || r.URL.Path == "/v1/market/pro/webhook" || r.URL.Path == "/v1/developer/billing/webhook") {
			return 1 << 20
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if r.Method == http.MethodPut && len(parts) == 4 && parts[0] == "v1" && parts[1] == "uploads" && parts[3] == "bytes" {
			return evidencedomain.MaxUploadBytes + 1
		}
		// One part of a help report attachment (B-BR-HELP-03); the extra byte
		// lets the handler name an oversized body.
		if r.Method == http.MethodPut && len(parts) == 6 && parts[0] == "v1" && parts[1] == "helpdesk" && parts[2] == "files" && parts[4] == "parts" {
			return helpdeskdomain.PartBytes + 1
		}
		// One station request document in base64 (B-BR-BO-37), only while open.
		if cfg.StationClaimsEnabled && r.Method == http.MethodPost && len(parts) == 5 && parts[0] == "v1" && parts[1] == "profile" && parts[2] == "claims" && parts[4] == "proof" {
			return maxProfileBody + 1
		}
		// The private document ingress (EMP-DOC-002) carries one bounded
		// original; the extra byte lets orgmedia prove an oversized body.
		if r.Method == http.MethodPost && len(parts) == 7 && parts[0] == "v1" && parts[1] == "orgs" && parts[3] == "documents" && parts[5] == "content" && parts[6] == "upload" {
			if limit, err := media.ByteLimit(documentapp.MediaTypeJPEG); err == nil {
				return limit + 1
			}
		}
		// Only the owned private storage relay carries evidence uploads. Keep
		// JSON, driver photo and production limits unchanged.
		preview := cfg.PrivateStorageRelay()
		if preview && r.Method == http.MethodPut && (strings.HasPrefix(r.URL.Path, "/abastevo-dev-photos/q/") || strings.HasPrefix(r.URL.Path, "/abastevo-dev-photos/f/")) {
			return evidencedomain.MaxUploadBytes
		}
		if preview && r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/abastevo-dev-photos/"+evidencestorage.HelpdeskPrefix) {
			return helpdeskdomain.MaxProcessedBytes
		}
		if preview && r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/abastevo-dev-photos/"+evidencestorage.HelpdeskPartPrefix) {
			return max(cfg.MaxBodyBytes, helpdeskdomain.PartBytes)
		}
		return cfg.MaxBodyBytes
	}
}
