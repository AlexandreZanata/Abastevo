package main

import (
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/go-chi/chi/v5"
)

// mountPrivateStorageRelay serves signed S3 requests for the owned private
// bucket through the API origin. Driver photos, evidence and their cleanup
// all reach storage this way on the owned VPS (B-BR-DRIVER-PHOTO-06).
func mountPrivateStorageRelay(router chi.Router, cfg config.Config) {
	if !cfg.PrivateStorageRelay() {
		return
	}
	proxy := httpapi.DevelopmentStorageProxy(cfg.R2.Bucket)
	if cfg.DevelopmentStorageService {
		proxy = httpapi.DevelopmentStorageServiceProxy(cfg.R2.Bucket)
	}
	router.Handle("/"+cfg.R2.Bucket+"/*", proxy)
}
