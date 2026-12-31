package monitor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/otiumlabs-dev/otium-serverless-kit/pkg/safehttp"
	"github.com/otiumlabs-dev/schemapulse-backend/internal/store"
)

func TestRunnerDetectsBreakingChangeAndDispatchesAlert(t *testing.T) {
	apiResp := `{"id":"ord_1","total":42,"currency":"USD"}`
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(apiResp))
	}))
	defer apiSrv.Close()

	var alertPayload map[string]any
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&alertPayload)
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	ms := store.NewMemoryStore()
	mon := store.Monitor{
		ID:           "mon_1",
		CustomerID:   "cust_1",
		Name:         "Orders API",
		URL:          apiSrv.URL,
		WebhookURL:   hookSrv.URL,
		Enabled:      true,
		BaselineJSON: `{"id":"ord_1","total":42,"currency":"USD","status":"paid"}`,
		CreatedAt:    time.Now().UTC(),
	}
	_ = ms.UpsertMonitor(context.Background(), mon)

	runner := NewRunner(safehttp.NewClient(safehttp.WithAllowPrivateForTesting()))
	entry, err := runner.Check(context.Background(), ms, mon)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if entry.BreakingCount != 1 {
		t.Fatalf("expected 1 breaking change, got %d (%s)", entry.BreakingCount, entry.Summary)
	}
	if !entry.AlertSent || alertPayload["text"] == "" {
		t.Fatalf("expected webhook alert to be sent, got alertSent=%v payload=%+v", entry.AlertSent, alertPayload)
	}
}
