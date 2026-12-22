package main

import (
	"net/http"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

// mountPrivateStorageRelay serves signed S3 requests for the owned private
// bucket through the API origin. Driver photos, evidence and their cleanup
// all reach storage this way on the owned VPS (B-BR-DRIVER-PHOTO-06). The
// relay checks each signature itself: the storage server is not exposed to
// unauthenticated requests.
func mountPrivateStorageRelay(router chi.Router, cfg config.Config) {
	if !cfg.PrivateStorageRelay() {
		return
	}
	r2 := *cfg.R2
	verify := func(r *http.Request) error {
		return storage.VerifyPresigned(r, r2.Bucket,
			storage.Credentials{AccessKeyID: r2.AccessKeyID, SecretAccessKey: r2.SecretAccessKey}, time.Now())
	}
	proxy := httpapi.DevelopmentStorageProxy(r2.Bucket, verify)
	if cfg.DevelopmentStorageService {
		proxy = httpapi.DevelopmentStorageServiceProxy(r2.Bucket, verify)
	}
	router.Handle("/"+r2.Bucket+"/*", proxy)
}
