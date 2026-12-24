package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// AccountExportKind builds one account data export (B-BR-EXP-04).
const AccountExportKind = "account-export-build"

// AccountExportPayload carries the request identity only.
func AccountExportPayload(exportID string) []byte {
	raw, _ := json.Marshal(map[string]any{"version": 1, "export_id": exportID})
	return raw
}

// AccountExport handles one build job; an error is retried by the queue.
type AccountExport struct {
	Build func(ctx context.Context, exportID string) error
}

// Kind implements jobs.Handler.
func (AccountExport) Kind() string { return AccountExportKind }

// Version implements jobs.Handler.
func (AccountExport) Version() int { return 1 }

// Handle parses the versioned envelope and builds one export.
func (h AccountExport) Handle(ctx context.Context, job jobs.Job) error {
	var payload struct {
		Version  int    `json:"version"`
		ExportID string `json:"export_id"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil || payload.Version != 1 || strings.TrimSpace(payload.ExportID) == "" {
		return fmt.Errorf("account export: bad payload")
	}
	return h.Build(ctx, payload.ExportID)
}
