package alert

import (
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/store"
)

func TestMaintenanceWindowSilencesOutboundAlerts(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "alert-maint.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	eng := NewEngine(st, nil, false)
	var hookCalls int32
	eng.SetWebhookHook(func(evType, severity, nodeID, source, title, detail string, durationSec int64) {
		atomic.AddInt32(&hookCalls, 1)
	})

	// Put node-1 under 1h maintenance window
	now := time.Now().Unix()
	if _, err := st.CreateMaintenanceWindow("node-1", "OS kernel upgrade", now-10, now+3600, "admin"); err != nil {
		t.Fatalf("CreateMaintenanceWindow: %v", err)
	}

	// Trigger RAM critical on silenced node-1 -> recorded in DB, but ZERO outbound hooks
	eng.EvaluateTelemetry("node-1", protocol.MetricSample{NodeID: "node-1", RAMPct: 97.2}, nil)
	time.Sleep(40 * time.Millisecond)
	if atomic.LoadInt32(&hookCalls) != 0 {
		t.Fatalf("expected 0 outbound hook calls during maintenance silence, got %d", hookCalls)
	}
	alerts, _ := st.ListAlerts(10)
	if len(alerts) != 1 || alerts[0].Status != "active" {
		t.Fatalf("alert should still be recorded in timeline during maintenance: %+v", alerts)
	}

	// Trigger RAM critical on unsilenced node-2 -> MUST fire outbound hook!
	eng.EvaluateTelemetry("node-2", protocol.MetricSample{NodeID: "node-2", RAMPct: 97.2}, nil)
	time.Sleep(50 * time.Millisecond)
	if atomic.LoadInt32(&hookCalls) != 1 {
		t.Fatalf("expected 1 outbound hook call for unsilenced node-2, got %d", hookCalls)
	}
}

func TestSSHWatchdogBaselineAndNewSession(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "alert-ssh.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	eng := NewEngine(st, nil, false)
	// First frame (baseline): existing session must NOT alert
	eng.EvaluateSSH("oracle-id", []protocol.SSHSession{
		{User: "ubuntu", TTY: "pts/0", From: "1.1.1.1", LoginTime: "10:00"},
	})
	alerts, _ := st.ListAlerts(10)
	if len(alerts) != 0 {
		t.Fatalf("baseline SSH session should not trigger alert, got %d", len(alerts))
	}

	// Second frame: new remote login appears -> MUST alert with GeoIP details
	eng.EvaluateSSH("oracle-id", []protocol.SSHSession{
		{User: "ubuntu", TTY: "pts/0", From: "1.1.1.1", LoginTime: "10:00"},
		{User: "root", TTY: "pts/1", From: "8.8.8.8", LoginTime: "10:05", City: "Singapore", CountryCode: "SG", ISP: "TestISP"},
	})
	alerts, _ = st.ListAlerts(10)
	if len(alerts) != 1 || alerts[0].Source != "ssh-watchdog" || alerts[0].Status != "active" {
		t.Fatalf("expected 1 active ssh-watchdog alert, got %+v", alerts)
	}

	// Third frame: session disconnects -> auto-resolves cleanly (quietly, without second recovery webhook)
	eng.EvaluateSSH("oracle-id", []protocol.SSHSession{
		{User: "ubuntu", TTY: "pts/0", From: "1.1.1.1", LoginTime: "10:00"},
	})
	alerts, _ = st.ListAlerts(10)
	if len(alerts) != 1 || alerts[0].Status != "resolved" {
		t.Fatalf("expected ssh-watchdog alert to auto-resolve on disconnect, got %+v", alerts)
	}

	// Fourth frame: legacy pre-auth bogus session (tty="ssh") MUST be ignored
	eng.EvaluateSSH("oracle-id", []protocol.SSHSession{
		{User: "ubuntu", TTY: "pts/0", From: "1.1.1.1", LoginTime: "10:00"},
		{User: "root", TTY: "ssh", From: "203.0.113.71", LoginTime: "10:06"},
	})
	alerts, _ = st.ListAlerts(10)
	if len(alerts) != 1 {
		t.Fatalf("legacy pre-auth tty=ssh session must be ignored, got %d alerts", len(alerts))
	}

	// Fifth frame: malformed clock-string From ("23:38") MUST be ignored
	eng.EvaluateSSH("oracle-id", []protocol.SSHSession{
		{User: "ubuntu", TTY: "pts/0", From: "1.1.1.1", LoginTime: "10:00"},
		{User: "root", TTY: "203.0.113.10", From: "23:38", LoginTime: "0.00s"},
	})
	alerts, _ = st.ListAlerts(10)
	if len(alerts) != 1 {
		t.Fatalf("malformed timestamp From must be ignored, got %d alerts", len(alerts))
	}

	// Sixth frame: immediate reconnect from same IP within cooldown MUST NOT create duplicate spam alert
	eng.EvaluateSSH("oracle-id", []protocol.SSHSession{
		{User: "ubuntu", TTY: "pts/0", From: "1.1.1.1", LoginTime: "10:00"},
		{User: "root", TTY: "pts/2", From: "8.8.8.8", LoginTime: "10:07"},
	})
	alerts, _ = st.ListAlerts(10)
	if len(alerts) != 1 {
		t.Fatalf("expected cooldown to suppress burst re-alert from same IP, got %d alerts", len(alerts))
	}

	// Simulate Hub restart with stale active AND acknowledged ssh_login alerts left in SQLite -> baseline frame must auto-resolve both
	if _, _, err := st.UpsertAlert("ssh_login:oracle-sg:root:203.0.113.99", "info", "oracle-sg", "ssh-watchdog", "SSH login", "stale"); err != nil {
		t.Fatalf("UpsertAlert: %v", err)
	}
	if _, _, err := st.UpsertAlert("ssh_login:oracle-sg:root:203.0.113.98", "warning", "oracle-sg", "ssh-watchdog", "SSH login legacy", "stale ack"); err != nil {
		t.Fatalf("UpsertAlert legacy: %v", err)
	}
	engRestarted := NewEngine(st, nil, false)
	engRestarted.EvaluateSSH("oracle-sg", nil)
	alerts, _ = st.ListAlerts(10)
	for _, a := range alerts {
		if (a.RuleKey == "ssh_login:oracle-sg:root:203.0.113.99" || a.RuleKey == "ssh_login:oracle-sg:root:203.0.113.98") && a.Status != "resolved" {
			t.Fatalf("expected stale ssh_login alert %s to auto-resolve on Hub restart baseline, got %s", a.RuleKey, a.Status)
		}
	}
}

func TestForgetNodeCleansState(t *testing.T) {
	eng := NewEngine(nil, nil, false)
	eng.mu.Lock()
	eng.sshInitialized["oracle-sg"] = true
	eng.sshInitialized["oracle-id"] = true
	eng.sshActiveKeys["oracle-sg"] = map[string]protocol.SSHSession{"k1": {User: "root"}}
	eng.svcDownSince["svc_down:oracle-sg:nginx"] = time.Now()
	eng.svcDownSince["svc_down:oracle-id:nginx"] = time.Now()
	eng.dockerWasRunning["docker_down:oracle-sg:api"] = true
	eng.dockerDownSince["docker_down:oracle-sg:api"] = time.Now()
	eng.sshLastNotified["ssh_login:oracle-sg:root:1.2.3.4"] = time.Now()
	eng.sshLastNotified["ssh_login:oracle-id:root:1.2.3.4"] = time.Now()
	eng.mu.Unlock()

	eng.ForgetNode("oracle-sg")

	eng.mu.Lock()
	defer eng.mu.Unlock()
	if eng.sshInitialized["oracle-sg"] || len(eng.sshActiveKeys["oracle-sg"]) != 0 {
		t.Fatalf("expected oracle-sg ssh state removed")
	}
	if _, ok := eng.svcDownSince["svc_down:oracle-sg:nginx"]; ok {
		t.Fatalf("expected oracle-sg svcDownSince removed")
	}
	if eng.dockerWasRunning["docker_down:oracle-sg:api"] || !eng.dockerDownSince["docker_down:oracle-sg:api"].IsZero() {
		t.Fatalf("expected oracle-sg docker state removed")
	}
	if _, ok := eng.sshLastNotified["ssh_login:oracle-sg:root:1.2.3.4"]; ok {
		t.Fatalf("expected oracle-sg sshLastNotified removed")
	}
	if !eng.sshInitialized["oracle-id"] || eng.svcDownSince["svc_down:oracle-id:nginx"].IsZero() || eng.sshLastNotified["ssh_login:oracle-id:root:1.2.3.4"].IsZero() {
		t.Fatalf("expected oracle-id state untouched")
	}
}

func TestEvaluateContainersAutoResolvesOnRemove(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "docker-auto-resolve.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	eng := NewEngine(st, nil, false)
	// Seed an active docker_down alert as if container "old-api" crashed earlier
	if _, _, err := st.UpsertAlert("docker_down:oracle-id:old-api", "critical", "oracle-id", "docker", "Container issue: old-api", "exited"); err != nil {
		t.Fatalf("UpsertAlert: %v", err)
	}
	eng.mu.Lock()
	eng.dockerWasRunning["docker_down:oracle-id:old-api"] = true
	eng.dockerDownSince["docker_down:oracle-id:old-api"] = time.Now().Add(-time.Minute)
	eng.mu.Unlock()

	// Container is removed via `docker rm` / `docker compose down` -> empty container list arrives
	eng.EvaluateContainers("oracle-id", []protocol.ContainerInfo{})

	alerts, _ := st.ListAlerts(10)
	if len(alerts) != 1 || alerts[0].Status != "resolved" {
		t.Fatalf("expected removed container alert to auto-resolve, got %+v", alerts)
	}
}
