package store

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"oci-monitor-anything/internal/protocol"
)

func TestDeleteProbeCleansAlertsAndResults(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "probe-delete.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	id1, err := st.CreateProbe(protocol.ProbeConfig{
		Name:     "Retired App",
		URL:      "https://retired.example.com/",
		NodeHint: "oracle-id",
		Category: "app",
	})
	if err != nil {
		t.Fatalf("CreateProbe 1: %v", err)
	}
	id2, err := st.CreateProbe(protocol.ProbeConfig{
		Name:     "Active App",
		URL:      "https://active.example.com/",
		NodeHint: "oracle-id",
		Category: "app",
	})
	if err != nil {
		t.Fatalf("CreateProbe 2: %v", err)
	}

	_ = st.InsertProbeResult(protocol.ProbeResult{ProbeID: id1, TS: time.Now().Unix(), StatusCode: 502, OK: false})
	_ = st.InsertProbeResult(protocol.ProbeResult{ProbeID: id2, TS: time.Now().Unix(), StatusCode: 200, OK: true})

	_, _, _ = st.UpsertAlert(fmt.Sprintf("probe_down:%d", id1), "critical", "oracle-id", "prober", "Down", "502")
	_, _, _ = st.UpsertAlert(fmt.Sprintf("ssl_expiry:%d", id1), "warning", "oracle-id", "prober", "SSL", "5d")
	_, _, _ = st.UpsertAlert(fmt.Sprintf("probe_down:%d", id2), "critical", "oracle-id", "prober", "Down 2", "502")

	if err := st.DeleteProbe(id1); err != nil {
		t.Fatalf("DeleteProbe: %v", err)
	}

	probes, err := st.ListProbes()
	if err != nil {
		t.Fatalf("ListProbes: %v", err)
	}
	if len(probes) != 1 || probes[0].ID != id2 {
		t.Fatalf("expected only probe %d left, got %+v", id2, probes)
	}

	var cnt1, cnt2 int
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM probe_results WHERE probe_id=?`, id1).Scan(&cnt1)
	_ = st.db.QueryRow(`SELECT COUNT(*) FROM probe_results WHERE probe_id=?`, id2).Scan(&cnt2)
	if cnt1 != 0 {
		t.Fatalf("expected probe_results for deleted probe %d removed, got %d rows", id1, cnt1)
	}
	if cnt2 != 1 {
		t.Fatalf("expected probe_results for surviving probe %d intact, got %d rows", id2, cnt2)
	}

	alerts, _ := st.ListAlerts(10)
	if len(alerts) != 1 || alerts[0].RuleKey != fmt.Sprintf("probe_down:%d", id2) {
		t.Fatalf("expected deleted probe alerts cleaned and surviving alert intact, got %+v", alerts)
	}
}

func TestAcknowledgeAlertResolvesSSHAndKeepsOutagesAcked(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "ack-ssh.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	sshRec, _, err := st.UpsertAlert("ssh_login:oracle-sg:root:203.0.113.5", "info", "oracle-sg", "ssh-watchdog", "SSH login", "IP 203.0.113.5")
	if err != nil || sshRec == nil {
		t.Fatalf("UpsertAlert ssh: %v", err)
	}
	svcRec, _, err := st.UpsertAlert("svc_down:oracle-id:nginx.service", "critical", "oracle-id", "systemd", "Service down", "failed")
	if err != nil || svcRec == nil {
		t.Fatalf("UpsertAlert svc: %v", err)
	}

	if err := st.AcknowledgeAlert(sshRec.ID); err != nil {
		t.Fatalf("AcknowledgeAlert ssh: %v", err)
	}
	if err := st.AcknowledgeAlert(svcRec.ID); err != nil {
		t.Fatalf("AcknowledgeAlert svc: %v", err)
	}

	gotSSH, _ := st.GetAlertByID(sshRec.ID)
	if gotSSH == nil || gotSSH.Status != "resolved" || gotSSH.ResolvedAt == nil {
		t.Fatalf("expected ssh-watchdog ack to resolve directly, got %+v", gotSSH)
	}
	gotSvc, _ := st.GetAlertByID(svcRec.ID)
	if gotSvc == nil || gotSvc.Status != "acknowledged" {
		t.Fatalf("expected systemd outage ack to become acknowledged, got %+v", gotSvc)
	}

	// Verify MTTR excludes ssh-watchdog sessions so long SSH/tmux work never distorts outage MTTR
	now := time.Now().Unix()
	_ = st.SeedDemoAlert("ssh_login:oracle-sg:root:203.0.113.9", "info", "oracle-sg", "ssh-watchdog", "SSH", "long tmux", now-7200, now)
	_ = st.SeedDemoAlert("probe_down:99", "critical", "oracle-id", "prober", "Endpoint down", "502", now-60, now)
	metrics := st.ComputeIncidentMetrics()
	if metrics.AvgMTTRSec != 60 {
		t.Fatalf("expected AvgMTTRSec=60 (excluding 7200s SSH session), got %d", metrics.AvgMTTRSec)
	}
	if metrics.ActiveCount != 0 {
		t.Fatalf("expected ActiveCount=0 (all active alerts acknowledged or resolved), got %d", metrics.ActiveCount)
	}
}
