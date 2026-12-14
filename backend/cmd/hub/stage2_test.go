package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStage2WebhooksAndMaintenanceAPI(t *testing.T) {
	h := newTestHub(t, false)

	// 1. Webhook SSRF rejection
	recBad := httptest.NewRecorder()
	h.handleWebhooks(recBad, httptest.NewRequest(http.MethodPost, "/api/webhooks",
		strings.NewReader(`{"name":"BadHook","provider":"discord","url":"http://169.254.169.254/latest"}`)), "admin")
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 SSRF rejection for metadata webhook, got %d", recBad.Code)
	}

	// 2. Maintenance window lifecycle + MTTR computation
	recM := httptest.NewRecorder()
	h.handleMaintenance(recM, httptest.NewRequest(http.MethodPost, "/api/maintenance",
		strings.NewReader(`{"scope":"all","duration_minutes":60,"reason":"Upgrade kernel"}`)), "admin")
	if recM.Code != http.StatusCreated {
		t.Fatalf("expected 201 for maintenance create, got %d: %s", recM.Code, recM.Body.String())
	}
	silenced, win := h.store.IsUnderMaintenance("oracle-id")
	if !silenced || win == nil || win.Reason != "Upgrade kernel" {
		t.Fatalf("expected node to be under maintenance, got silenced=%v win=%+v", silenced, win)
	}

	// Delete maintenance window
	recDel := httptest.NewRecorder()
	h.handleMaintenanceItem(recDel, httptest.NewRequest(http.MethodDelete, "/api/maintenance/1", nil), "admin")
	if recDel.Code != http.StatusOK {
		t.Fatalf("expected 200 on maintenance delete, got %d", recDel.Code)
	}
	if s, _ := h.store.IsUnderMaintenance("oracle-id"); s {
		t.Fatal("maintenance silence still active after DELETE")
	}

	// 3. Seed resolved alerts and verify MTTR metrics
	now := time.Now().Unix()
	_ = h.store.SeedDemoAlert("test:1", "warning", "oracle-id", "memory", "T1", "D1", now-600, now-300) // 300s
	_ = h.store.SeedDemoAlert("test:2", "critical", "oracle-id", "disk", "T2", "D2", now-500, now-400)  // 100s
	mttr := h.store.ComputeIncidentMetrics()
	if mttr.Resolved30dCount != 2 || mttr.AvgMTTRSec != 200 || mttr.LongestSec != 300 {
		t.Fatalf("unexpected MTTR metrics: %+v", mttr)
	}

	// 4. Demo mode immutability on webhooks & maintenance
	dh := newTestHub(t, true)
	recDemoHook := httptest.NewRecorder()
	dh.handleWebhooks(recDemoHook, httptest.NewRequest(http.MethodPost, "/api/webhooks",
		strings.NewReader(`{"name":"Test","provider":"ntfy","url":"https://ntfy.sh/example-topic"}`)), "admin")
	if recDemoHook.Code != http.StatusCreated {
		t.Fatalf("expected 201 simulated in demo, got %d: %s", recDemoHook.Code, recDemoHook.Body.String())
	}
	var simResp map[string]interface{}
	_ = json.Unmarshal(recDemoHook.Body.Bytes(), &simResp)
	if simResp["simulated"] != true {
		t.Fatalf("expected simulated=true in demo webhook create: %v", simResp)
	}
	if list, _ := dh.store.ListWebhooks(); len(list) != 0 {
		t.Fatalf("demo mode wrote webhook to SQLite!")
	}
}
