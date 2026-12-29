package httpserver

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFiscalMachineRequestsRejectInboundCorrelationAndPrivateLogs(t *testing.T) {
	const prefix = "/v1/fiscal/organizations/"
	for _, tc := range []struct {
		name, method, path string
		status             int
		body               string
	}{
		{"matched", "POST", prefix + privateOrg + "/cash/read", 200, `{}`},
		{"unmatched", "POST", prefix + privateOrg + "/missing", 404, `{"code":"NOT_FOUND"}`},
		{"wrong verb", "GET", prefix + privateOrg + "/cash/read", 404, `{"code":"NOT_FOUND"}`},
		{"bare", "POST", "/v1/fiscal/organizations", 404, `{"code":"NOT_FOUND"}`},
		{"panic", "POST", prefix + privateOrg + "/cash/read", 503, `{"code":"UNAVAILABLE"}`},
		{"deadline", "POST", prefix + privateOrg + "/cash/read", 503, `{"code":"UNAVAILABLE"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			logger := testOptions(&logs).Logger
			router := NewRouter(logger)
			router.Use(AnswerExpired)
			router.Post(prefix+"{org_id}/cash/read", func(w http.ResponseWriter, r *http.Request) {
				logger.Warn(r.Context(), "private-probe", "private-message", "proof", r.Header.Get("Authorization"))
				switch tc.name {
				case "panic":
					panic("private-panic")
				case "deadline":
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "private, no-store")
				w.Write([]byte("{}"))
			})
			ctx := t.Context()
			if tc.name == "deadline" {
				expired, cancel := context.WithDeadline(ctx, time.Unix(1, 0))
				defer cancel()
				ctx = expired
			}
			req := httptest.NewRequestWithContext(ctx, tc.method, tc.path+"?probe=private-query", nil)
			req.Header.Set("X-Request-ID", privateOrg)
			req.Header.Set("Authorization", "Fiscal-Ed25519 private-signature")
			req.Header.Set("If-None-Match", "*")
			w := httptest.NewRecorder()
			requestID(router).ServeHTTP(w, req)
			id := w.Header().Get("X-Request-ID")
			if id == "" || id == privateOrg || !strings.Contains(logs.String(), id) {
				t.Error("expected only server-generated correlation")
			}
			for _, secret := range []string{privateOrg, "private-message", "private-probe", "private-signature", "private-query", "private-panic"} {
				if strings.Contains(logs.String(), secret) {
					t.Error("private data reached telemetry")
				}
			}
			if w.Code != tc.status || strings.TrimSpace(w.Body.String()) != tc.body || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("ETag") != "" || w.Header().Get("Cache-Control") != "private, no-store" {
				t.Errorf("unsafe machine envelope, status %d", w.Code)
			}
		})
	}
}

func TestFiscalTransportLeavesWebhookAndOtherNamespacesAlone(t *testing.T) {
	for _, path := range []string{"/v1/fiscal/webhook", "/v1/fiscal/organizations-extra", "/v1/stations"} {
		req := httptest.NewRequest("POST", path, nil)
		req.Header.Set("X-Request-ID", "ordinary-id")
		w := httptest.NewRecorder()
		requestID(http.NotFoundHandler()).ServeHTTP(w, req)
		if w.Header().Get("X-Request-ID") != "ordinary-id" {
			t.Error("changed unrelated namespace", path)
		}
	}
}
