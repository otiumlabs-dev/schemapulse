package store

import (
	"context"
	"testing"
	"time"
)

func TestMemoryStoreMonitorAndRuns(t *testing.T) {
	ctx := context.Background()
	ms := NewMemoryStore()
	now := time.Now().UTC()

	_ = ms.UpsertMonitor(ctx, Monitor{ID: "m1", CustomerID: "c1", Name: "Billing API", URL: "https://example.com", Enabled: true, CreatedAt: now})
	if _, err := ms.GetMonitor(ctx, "c2", "m1"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound for wrong owner, got %v", err)
	}
	_ = ms.AppendRunLog(ctx, RunLog{ID: "r1", MonitorID: "m1", CheckedAt: now, StatusCode: 200})
	runs, _ := ms.ListRunLogs(ctx, "m1", 10)
	if len(runs) != 1 || runs[0].StatusCode != 200 {
		t.Fatalf("unexpected runs: %+v", runs)
	}
	if err := ms.DeleteMonitor(ctx, "c1", "m1"); err != nil {
		t.Fatal(err)
	}
}
