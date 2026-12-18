package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/fcm"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/telemetry"
)

func weekNoticeKey(t *testing.T, project string) []byte {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	raw, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": project,
		"client_email":   "push@synthetic-project.iam.gserviceaccount.com",
		"private_key_id": "synthetic-key-id",
		"private_key":    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	return raw
}

func weekNoticeLogger(t *testing.T) (*telemetry.Logger, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	logger, err := telemetry.New(&out, "debug", telemetry.RoleWorker)
	if err != nil {
		t.Fatal(err)
	}
	return logger, &out
}

func TestWeekNoticeScheduleStaysOffWithoutAKey(t *testing.T) {
	logger, out := weekNoticeLogger(t)
	handler, schedule := weekNoticeSetup(config.Config{}, nil, logger)
	if handler != nil || schedule.Enabled || schedule.Reason == "" {
		t.Fatalf("handler %v, schedule %+v", handler, schedule)
	}
	if schedule.Name != "anp-week-notice" || schedule.Kind != "anp-week-notice" || schedule.Version != 1 || schedule.Interval != 15*time.Minute {
		t.Errorf("schedule = %+v", schedule)
	}
	if got := schedule.Build("2026-12-18T15:00"); got["version"] != 1 || got["period"] != "2026-12-18T15:00" {
		t.Errorf("payload = %v", got)
	}
	if out.Len() != 0 {
		t.Errorf("an unset key is not an issue: %s", out)
	}
}

func TestWeekNoticeSetupWarnsWithoutLeakingTheKey(t *testing.T) {
	logger, out := weekNoticeLogger(t)
	issue := config.Config{Push: config.PushConfig{Issues: []string{"ANPFUEL_FCM_SERVICE_ACCOUNT_FILE must name a readable service account JSON key"}}}
	if handler, schedule := weekNoticeSetup(issue, nil, logger); handler != nil || schedule.Enabled {
		t.Fatal("an unreadable key enabled the schedule")
	}
	noProject := weekNoticeKey(t, "")
	if handler, schedule := weekNoticeSetup(config.Config{Push: config.PushConfig{FCMServiceAccountJSON: noProject}}, nil, logger); handler != nil || schedule.Enabled {
		t.Fatal("a key without project_id enabled the schedule")
	}
	logs := out.String()
	if strings.Count(logs, "push.config_issue") != 2 {
		t.Errorf("want two warnings, got: %s", logs)
	}
	if strings.Contains(logs, "PRIVATE KEY") || strings.Contains(logs, "synthetic-key-id") {
		t.Errorf("key material in logs: %s", logs)
	}
}

func TestWeekNoticeScheduleRunsWithAUsableKey(t *testing.T) {
	logger, out := weekNoticeLogger(t)
	cfg := config.Config{Push: config.PushConfig{FCMServiceAccountJSON: weekNoticeKey(t, "abastevo-push")}}
	handler, schedule := weekNoticeSetup(cfg, nil, logger)
	if !schedule.Enabled || schedule.Reason != "" {
		t.Fatalf("schedule = %+v", schedule)
	}
	job, ok := handler.(officialjobs.WeekNotice)
	if !ok || job.Store == nil || job.Now == nil {
		t.Fatalf("handler = %#v", handler)
	}
	if client, ok := job.Sender.(*fcm.Client); !ok || client.Project != "abastevo-push" {
		t.Errorf("sender = %#v", job.Sender)
	}
	if out.Len() != 0 {
		t.Errorf("unexpected warnings: %s", out)
	}
}
