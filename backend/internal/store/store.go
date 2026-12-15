package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"oci-monitor-anything/internal/protocol"
)

type Store struct {
	db *sql.DB
}

type StoredNode struct {
	protocol.NodeMeta
	LastSeen int64  `json:"last_seen"`
	Status   string `json:"status"`
}

func Open(dbPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		return nil, fmt.Errorf("mkdir db dir: %w", err)
	}
	dsn := fmt.Sprintf("file:%s?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL&_foreign_keys=ON", dbPath)
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	_, _ = db.Exec(`PRAGMA wal_autocheckpoint=1000; PRAGMA temp_store=MEMORY;`)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	_ = os.Chmod(dbPath, 0600)
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS nodes (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	region TEXT NOT NULL DEFAULT '',
	tenancy_ocid TEXT NOT NULL DEFAULT '',
	compartment_ocid TEXT NOT NULL DEFAULT '',
	instance_ocid TEXT NOT NULL DEFAULT '',
	shape TEXT NOT NULL DEFAULT '',
	public_ip TEXT NOT NULL DEFAULT '',
	os TEXT NOT NULL DEFAULT '',
	kernel TEXT NOT NULL DEFAULT '',
	arch TEXT NOT NULL DEFAULT '',
	cpu_model TEXT NOT NULL DEFAULT '',
	cpu_cores INTEGER NOT NULL DEFAULT 0,
	ram_total_bytes INTEGER NOT NULL DEFAULT 0,
	swap_total_bytes INTEGER NOT NULL DEFAULT 0,
	disk_total_bytes INTEGER NOT NULL DEFAULT 0,
	agent_version TEXT NOT NULL DEFAULT '',
	last_seen INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS metrics (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	node_id TEXT NOT NULL,
	ts INTEGER NOT NULL,
	cpu_pct REAL NOT NULL,
	cpu_cores_json TEXT NOT NULL DEFAULT '[]',
	load1 REAL NOT NULL DEFAULT 0,
	load5 REAL NOT NULL DEFAULT 0,
	load15 REAL NOT NULL DEFAULT 0,
	ram_used INTEGER NOT NULL DEFAULT 0,
	ram_avail INTEGER NOT NULL DEFAULT 0,
	ram_total INTEGER NOT NULL DEFAULT 0,
	ram_pct REAL NOT NULL DEFAULT 0,
	swap_used INTEGER NOT NULL DEFAULT 0,
	swap_total INTEGER NOT NULL DEFAULT 0,
	disk_used INTEGER NOT NULL DEFAULT 0,
	disk_total INTEGER NOT NULL DEFAULT 0,
	disk_used_pct REAL NOT NULL DEFAULT 0,
	disk_read_bps REAL NOT NULL DEFAULT 0,
	disk_write_bps REAL NOT NULL DEFAULT 0,
	net_rx_bps REAL NOT NULL DEFAULT 0,
	net_tx_bps REAL NOT NULL DEFAULT 0,
	tcp_estab INTEGER NOT NULL DEFAULT 0,
	tcp_listen INTEGER NOT NULL DEFAULT 0,
	uptime_sec INTEGER NOT NULL DEFAULT 0,
	procs_total INTEGER NOT NULL DEFAULT 0,
	procs_running INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_metrics_node_ts ON metrics(node_id, ts);

CREATE TABLE IF NOT EXISTS finops_snapshots (
	node_id TEXT PRIMARY KEY,
	ts INTEGER NOT NULL,
	payload_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS probes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	url TEXT NOT NULL UNIQUE,
	node_hint TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT 'app',
	enabled INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS probe_results (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	probe_id INTEGER NOT NULL,
	ts INTEGER NOT NULL,
	status_code INTEGER NOT NULL DEFAULT 0,
	ok INTEGER NOT NULL DEFAULT 0,
	ttfb_ms INTEGER NOT NULL DEFAULT 0,
	ssl_days_left INTEGER,
	ssl_issuer TEXT NOT NULL DEFAULT '',
	tls_version TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	FOREIGN KEY(probe_id) REFERENCES probes(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_probe_results_probe_ts ON probe_results(probe_id, ts);

CREATE TABLE IF NOT EXISTS alerts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	rule_key TEXT NOT NULL,
	ts INTEGER NOT NULL,
	updated_ts INTEGER NOT NULL,
	severity TEXT NOT NULL,
	node_id TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	detail TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'active',
	resolved_at INTEGER,
	notified INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_alerts_rule_status ON alerts(rule_key, status);
CREATE INDEX IF NOT EXISTS idx_alerts_ts ON alerts(ts DESC);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts INTEGER NOT NULL,
	actor TEXT NOT NULL,
	ip TEXT NOT NULL,
	action TEXT NOT NULL,
	target TEXT NOT NULL,
	result TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit_logs(ts DESC);

CREATE TABLE IF NOT EXISTS sessions (
	token TEXT PRIMARY KEY,
	username TEXT NOT NULL,
	expires_at INTEGER NOT NULL,
	ip TEXT NOT NULL DEFAULT '',
	ua TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_sessions_exp ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_ts INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS push_subscriptions (
	endpoint TEXT PRIMARY KEY,
	p256dh TEXT NOT NULL,
	auth TEXT NOT NULL,
	user_agent TEXT NOT NULL DEFAULT '',
	created_ts INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS webhooks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	provider TEXT NOT NULL DEFAULT 'generic',
	url TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_ts INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS maintenance_windows (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	scope TEXT NOT NULL DEFAULT 'all',
	reason TEXT NOT NULL DEFAULT '',
	starts_at INTEGER NOT NULL,
	ends_at INTEGER NOT NULL,
	created_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_maint_ends ON maintenance_windows(ends_at);
`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	// Idempotent migrations for existing databases
	_, _ = s.db.Exec(`ALTER TABLE nodes ADD COLUMN compartment_ocid TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE nodes ADD COLUMN shape TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE alerts ADD COLUMN tg_msg_id INTEGER NOT NULL DEFAULT 0`)
	return nil
}

func (s *Store) GetSetting(key string) (string, bool) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if err != nil {
		return "", false
	}
	return v, true
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(
		`INSERT INTO settings(key, value, updated_ts) VALUES(?, ?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_ts=excluded.updated_ts`,
		key, value, time.Now().Unix(),
	)
	return err
}

func (s *Store) DeleteSetting(key string) error {
	_, err := s.db.Exec(`DELETE FROM settings WHERE key=?`, key)
	return err
}

// DeleteNode permanently removes a node and its metrics, FinOps snapshots, alerts, and tier overrides.
func (s *Store) DeleteNode(nodeID string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM metrics WHERE node_id=?`, nodeID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`DELETE FROM finops_snapshots WHERE node_id=?`, nodeID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`DELETE FROM alerts WHERE node_id=?`, nodeID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`DELETE FROM settings WHERE key=?`, "node_account_tier:"+nodeID); err != nil {
		return false, err
	}
	res, err := tx.Exec(`DELETE FROM nodes WHERE id=?`, nodeID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) SeedDefaultProbes(defaults []protocol.ProbeConfig) error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM probes`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	for _, p := range defaults {
		_, err := s.db.Exec(
			`INSERT OR IGNORE INTO probes(name, url, node_hint, category, enabled) VALUES(?, ?, ?, ?, 1)`,
			p.Name, p.URL, p.NodeHint, p.Category,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) UpsertNode(m protocol.NodeMeta, now int64) error {
	_, err := s.db.Exec(`
INSERT INTO nodes(id, name, region, tenancy_ocid, compartment_ocid, instance_ocid, shape, public_ip, os, kernel, arch, cpu_model, cpu_cores, ram_total_bytes, swap_total_bytes, disk_total_bytes, agent_version, last_seen)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET
	name=excluded.name,
	region=CASE WHEN excluded.region != '' THEN excluded.region ELSE nodes.region END,
	tenancy_ocid=CASE WHEN excluded.tenancy_ocid != '' THEN excluded.tenancy_ocid ELSE nodes.tenancy_ocid END,
	compartment_ocid=CASE WHEN excluded.compartment_ocid != '' THEN excluded.compartment_ocid ELSE nodes.compartment_ocid END,
	instance_ocid=CASE WHEN excluded.instance_ocid != '' THEN excluded.instance_ocid ELSE nodes.instance_ocid END,
	shape=CASE WHEN excluded.shape != '' THEN excluded.shape ELSE nodes.shape END,
	public_ip=CASE WHEN excluded.public_ip != '' THEN excluded.public_ip ELSE nodes.public_ip END,
	os=excluded.os,
	kernel=excluded.kernel,
	arch=excluded.arch,
	cpu_model=excluded.cpu_model,
	cpu_cores=excluded.cpu_cores,
	ram_total_bytes=excluded.ram_total_bytes,
	swap_total_bytes=excluded.swap_total_bytes,
	disk_total_bytes=excluded.disk_total_bytes,
	agent_version=excluded.agent_version,
	last_seen=excluded.last_seen
`,
		m.ID, m.Name, m.Region, m.TenancyOCID, m.CompartmentOCID, m.InstanceOCID, m.Shape, m.PublicIP,
		m.OS, m.Kernel, m.Arch, m.CPUModel, m.CPUCores,
		m.RAMTotalBytes, m.SwapTotalBytes, m.DiskTotalBytes, m.AgentVersion, now,
	)
	return err
}

func (s *Store) TouchNode(id string, now int64) error {
	_, err := s.db.Exec(`UPDATE nodes SET last_seen=? WHERE id=?`, now, id)
	return err
}

func (s *Store) ListNodes() ([]StoredNode, error) {
	rows, err := s.db.Query(`
SELECT id, name, region, tenancy_ocid, compartment_ocid, instance_ocid, shape, public_ip, os, kernel, arch, cpu_model, cpu_cores,
       ram_total_bytes, swap_total_bytes, disk_total_bytes, agent_version, last_seen
FROM nodes ORDER BY rowid ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now().Unix()
	var out []StoredNode
	for rows.Next() {
		var n StoredNode
		if err := rows.Scan(
			&n.ID, &n.Name, &n.Region, &n.TenancyOCID, &n.CompartmentOCID, &n.InstanceOCID, &n.Shape, &n.PublicIP,
			&n.OS, &n.Kernel, &n.Arch, &n.CPUModel, &n.CPUCores,
			&n.RAMTotalBytes, &n.SwapTotalBytes, &n.DiskTotalBytes, &n.AgentVersion, &n.LastSeen,
		); err != nil {
			return nil, err
		}
		if now-n.LastSeen <= 45 {
			n.Status = "online"
		} else {
			n.Status = "offline"
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) InsertMetric(m protocol.MetricSample) error {
	coresJSON, _ := json.Marshal(m.CPUCoresPct)
	_, err := s.db.Exec(`
INSERT INTO metrics(
	node_id, ts, cpu_pct, cpu_cores_json, load1, load5, load15,
	ram_used, ram_avail, ram_total, ram_pct, swap_used, swap_total,
	disk_used, disk_total, disk_used_pct, disk_read_bps, disk_write_bps,
	net_rx_bps, net_tx_bps, tcp_estab, tcp_listen, uptime_sec, procs_total, procs_running
) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.NodeID, m.TS, m.CPUPct, string(coresJSON), m.Load1, m.Load5, m.Load15,
		m.RAMUsed, m.RAMAvail, m.RAMTotal, m.RAMPct, m.SwapUsed, m.SwapTotal,
		m.DiskUsed, m.DiskTotal, m.DiskUsedPct, m.DiskReadBPS, m.DiskWriteBPS,
		m.NetRxBPS, m.NetTxBPS, m.TCPEstab, m.TCPListen, m.UptimeSec, m.ProcsTotal, m.ProcsRunning,
	)
	return err
}

func (s *Store) QueryMetrics(nodeID string, rangeStr string) ([]protocol.MetricSample, error) {
	now := time.Now().Unix()
	var windowSec int64
	var bucketSec int64
	switch rangeStr {
	case "15m":
		windowSec = 15 * 60
		bucketSec = 0
	case "1h":
		windowSec = 60 * 60
		bucketSec = 15
	case "6h":
		windowSec = 6 * 3600
		bucketSec = 90
	case "24h":
		windowSec = 24 * 3600
		bucketSec = 300
	case "7d":
		windowSec = 7 * 86400
		bucketSec = 1800
	case "30d":
		windowSec = 30 * 86400
		bucketSec = 7200
	default:
		windowSec = 3600
		bucketSec = 15
	}
	since := now - windowSec

	var rows *sql.Rows
	var err error
	if bucketSec == 0 {
		rows, err = s.db.Query(`
SELECT ts, cpu_pct, load1, load5, load15, ram_used, ram_avail, ram_total, ram_pct,
       swap_used, swap_total, disk_used, disk_total, disk_used_pct,
       disk_read_bps, disk_write_bps, net_rx_bps, net_tx_bps,
       tcp_estab, tcp_listen, uptime_sec, procs_total, procs_running
FROM metrics
WHERE node_id=? AND ts>=?
ORDER BY ts ASC`, nodeID, since)
	} else {
		rows, err = s.db.Query(`
SELECT (ts / ?) * ? AS bts,
       AVG(cpu_pct), AVG(load1), AVG(load5), AVG(load15),
       CAST(AVG(ram_used) AS INTEGER), CAST(AVG(ram_avail) AS INTEGER), MAX(ram_total), AVG(ram_pct),
       CAST(AVG(swap_used) AS INTEGER), MAX(swap_total),
       CAST(AVG(disk_used) AS INTEGER), MAX(disk_total), AVG(disk_used_pct),
       AVG(disk_read_bps), AVG(disk_write_bps), AVG(net_rx_bps), AVG(net_tx_bps),
       CAST(AVG(tcp_estab) AS INTEGER), CAST(AVG(tcp_listen) AS INTEGER),
       MAX(uptime_sec), CAST(AVG(procs_total) AS INTEGER), CAST(AVG(procs_running) AS INTEGER)
FROM metrics
WHERE node_id=? AND ts>=?
GROUP BY bts
ORDER BY bts ASC`, bucketSec, bucketSec, nodeID, since)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]protocol.MetricSample, 0, 256)
	for rows.Next() {
		var m protocol.MetricSample
		m.NodeID = nodeID
		if err := rows.Scan(
			&m.TS, &m.CPUPct, &m.Load1, &m.Load5, &m.Load15,
			&m.RAMUsed, &m.RAMAvail, &m.RAMTotal, &m.RAMPct,
			&m.SwapUsed, &m.SwapTotal, &m.DiskUsed, &m.DiskTotal, &m.DiskUsedPct,
			&m.DiskReadBPS, &m.DiskWriteBPS, &m.NetRxBPS, &m.NetTxBPS,
			&m.TCPEstab, &m.TCPListen, &m.UptimeSec, &m.ProcsTotal, &m.ProcsRunning,
		); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) SaveFinOps(snap protocol.FinOpsSnapshot) error {
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
INSERT INTO finops_snapshots(node_id, ts, payload_json) VALUES(?,?,?)
ON CONFLICT(node_id) DO UPDATE SET ts=excluded.ts, payload_json=excluded.payload_json`,
		snap.NodeID, snap.TS, string(raw),
	)
	return err
}

func (s *Store) ListFinOps() (map[string]*protocol.FinOpsSnapshot, error) {
	rows, err := s.db.Query(`SELECT node_id, payload_json FROM finops_snapshots ORDER BY node_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]*protocol.FinOpsSnapshot)
	for rows.Next() {
		var nodeID, payload string
		if err := rows.Scan(&nodeID, &payload); err != nil {
			return nil, err
		}
		var snap protocol.FinOpsSnapshot
		if err := json.Unmarshal([]byte(payload), &snap); err == nil {
			out[nodeID] = &snap
		}
	}
	return out, rows.Err()
}

func (s *Store) ListProbes() ([]protocol.ProbeConfig, error) {
	rows, err := s.db.Query(`SELECT id, name, url, node_hint, category, enabled FROM probes ORDER BY node_hint ASC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []protocol.ProbeConfig
	for rows.Next() {
		var p protocol.ProbeConfig
		var enabled int
		if err := rows.Scan(&p.ID, &p.Name, &p.URL, &p.NodeHint, &p.Category, &enabled); err != nil {
			return nil, err
		}
		p.Enabled = enabled != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CreateProbe(p protocol.ProbeConfig) (int64, error) {
	res, err := s.db.Exec(
		`INSERT INTO probes(name, url, node_hint, category, enabled) VALUES(?,?,?,?,1)`,
		p.Name, p.URL, p.NodeHint, p.Category,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpsertProbeByURL inserts a probe if its URL does not already exist; returns true if newly inserted.
func (s *Store) UpsertProbeByURL(p protocol.ProbeConfig) (bool, error) {
	res, err := s.db.Exec(
		`INSERT OR IGNORE INTO probes(name, url, node_hint, category, enabled) VALUES(?,?,?,?,1)`,
		p.Name, p.URL, p.NodeHint, p.Category,
	)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) DeleteProbe(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM probe_results WHERE probe_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`DELETE FROM alerts WHERE rule_key IN (?, ?)`,
		fmt.Sprintf("probe_down:%d", id),
		fmt.Sprintf("ssl_expiry:%d", id),
	); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM probes WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) InsertProbeResult(r protocol.ProbeResult) error {
	okInt := 0
	if r.OK {
		okInt = 1
	}
	_, err := s.db.Exec(`
INSERT INTO probe_results(probe_id, ts, status_code, ok, ttfb_ms, ssl_days_left, ssl_issuer, tls_version, error)
VALUES(?,?,?,?,?,?,?,?,?)`,
		r.ProbeID, r.TS, r.StatusCode, okInt, r.TTFBMs, r.SSLDaysLeft, r.SSLIssuer, r.TLSVersion, r.Error,
	)
	return err
}

func (s *Store) ListProbeViews() ([]protocol.ProbeView, error) {
	probes, err := s.ListProbes()
	if err != nil {
		return nil, err
	}
	since24h := time.Now().Unix() - 86400
	out := make([]protocol.ProbeView, 0, len(probes))
	for _, p := range probes {
		v := protocol.ProbeView{ProbeConfig: p, History: []protocol.ProbeResult{}}
		rows, err := s.db.Query(`
SELECT ts, status_code, ok, ttfb_ms, ssl_days_left, ssl_issuer, tls_version, error
FROM probe_results
WHERE probe_id=?
ORDER BY ts DESC LIMIT 12`, p.ID)
		if err == nil {
			for rows.Next() {
				var r protocol.ProbeResult
				var okInt int
				var sslDays sql.NullInt64
				r.ProbeID = p.ID
				if err := rows.Scan(&r.TS, &r.StatusCode, &okInt, &r.TTFBMs, &sslDays, &r.SSLIssuer, &r.TLSVersion, &r.Error); err == nil {
					r.OK = okInt != 0
					if sslDays.Valid {
						d := int(sslDays.Int64)
						r.SSLDaysLeft = &d
					}
					v.History = append(v.History, r)
				}
			}
			rows.Close()
		}
		// Reverse history so chronological ascending
		for i, j := 0, len(v.History)-1; i < j; i, j = i+1, j-1 {
			v.History[i], v.History[j] = v.History[j], v.History[i]
		}
		if len(v.History) > 0 {
			last := v.History[len(v.History)-1]
			v.Latest = &last
		}
		var total, okCnt int
		var avgMs sql.NullFloat64
		_ = s.db.QueryRow(`
SELECT COUNT(*), COALESCE(SUM(ok),0), AVG(CASE WHEN ok=1 THEN ttfb_ms END)
FROM probe_results WHERE probe_id=? AND ts>=?`, p.ID, since24h).Scan(&total, &okCnt, &avgMs)
		if total > 0 {
			v.Uptime24hPct = float64(okCnt) * 100.0 / float64(total)
		} else {
			v.Uptime24hPct = 100
		}
		if avgMs.Valid {
			v.AvgTTFBMs = avgMs.Float64
		}
		out = append(out, v)
	}
	return out, nil
}

// UpsertAlert creates or refreshes an active alert by ruleKey. Returns (alert, isNewlyCreated).
func (s *Store) UpsertAlert(ruleKey, severity, nodeID, source, title, detail string) (*protocol.AlertRecord, bool, error) {
	now := time.Now().Unix()
	var existingID int64
	var status string
	err := s.db.QueryRow(`
SELECT id, status FROM alerts
WHERE rule_key=? AND status IN ('active','acknowledged')
ORDER BY id DESC LIMIT 1`, ruleKey).Scan(&existingID, &status)
	if err == nil {
		_, err = s.db.Exec(`UPDATE alerts SET updated_ts=?, severity=?, title=?, detail=? WHERE id=?`,
			now, severity, title, detail, existingID)
		return &protocol.AlertRecord{
			ID: existingID, RuleKey: ruleKey, UpdatedTS: now, Severity: severity,
			NodeID: nodeID, Source: source, Title: title, Detail: detail, Status: status,
		}, false, err
	}
	res, err := s.db.Exec(`
INSERT INTO alerts(rule_key, ts, updated_ts, severity, node_id, source, title, detail, status, notified)
VALUES(?,?,?,?,?,?,?,?,'active',0)`,
		ruleKey, now, now, severity, nodeID, source, title, detail,
	)
	if err != nil {
		return nil, false, err
	}
	id, _ := res.LastInsertId()
	return &protocol.AlertRecord{
		ID: id, RuleKey: ruleKey, TS: now, UpdatedTS: now, Severity: severity,
		NodeID: nodeID, Source: source, Title: title, Detail: detail, Status: "active",
	}, true, nil
}

func (s *Store) MarkAlertNotified(id int64, tgMsgID int64) error {
	_, err := s.db.Exec(`UPDATE alerts SET notified=1, tg_msg_id=? WHERE id=?`, tgMsgID, id)
	return err
}

func (s *Store) GetAlertByID(id int64) (*protocol.AlertRecord, error) {
	var a protocol.AlertRecord
	var resAt sql.NullInt64
	var notif int
	err := s.db.QueryRow(`
SELECT id, rule_key, ts, updated_ts, severity, node_id, source, title, detail, status, resolved_at, notified
FROM alerts WHERE id=?`, id).Scan(
		&a.ID, &a.RuleKey, &a.TS, &a.UpdatedTS, &a.Severity, &a.NodeID, &a.Source, &a.Title, &a.Detail, &a.Status, &resAt, &notif,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if resAt.Valid {
		v := resAt.Int64
		a.ResolvedAt = &v
	}
	a.Notified = notif != 0
	return &a, nil
}

func (s *Store) ResolveAlertByRule(ruleKey string) (bool, int64, int64, *protocol.AlertRecord, error) {
	now := time.Now().Unix()
	var a protocol.AlertRecord
	var tgMsgID int64
	var notif int
	err := s.db.QueryRow(`
SELECT id, rule_key, ts, updated_ts, severity, node_id, source, title, detail, status, notified, COALESCE(tg_msg_id, 0)
FROM alerts
WHERE rule_key=? AND status IN ('active','acknowledged')
ORDER BY id DESC LIMIT 1`, ruleKey).Scan(
		&a.ID, &a.RuleKey, &a.TS, &a.UpdatedTS, &a.Severity, &a.NodeID, &a.Source, &a.Title, &a.Detail, &a.Status, &notif, &tgMsgID,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return false, 0, 0, nil, nil
		}
		return false, 0, 0, nil, err
	}
	res, err := s.db.Exec(`
UPDATE alerts SET status='resolved', resolved_at=?, updated_ts=?
WHERE rule_key=? AND status IN ('active','acknowledged')`, now, now, ruleKey)
	if err != nil {
		return false, 0, 0, nil, err
	}
	n, _ := res.RowsAffected()
	a.Status = "resolved"
	a.UpdatedTS = now
	a.ResolvedAt = &now
	a.Notified = notif != 0
	return n > 0, a.TS, tgMsgID, &a, nil
}

func (s *Store) ListActiveServiceAlertRules(nodeID string) ([]string, error) {
	rows, err := s.db.Query(`
SELECT rule_key FROM alerts
WHERE node_id=? AND source='systemd' AND status IN ('active','acknowledged')`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err == nil {
			keys = append(keys, k)
		}
	}
	return keys, rows.Err()
}

func (s *Store) ListActiveDockerAlertRules(nodeID string) ([]string, error) {
	rows, err := s.db.Query(`
SELECT rule_key FROM alerts
WHERE node_id=? AND source='docker' AND status IN ('active','acknowledged')`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err == nil {
			keys = append(keys, k)
		}
	}
	return keys, rows.Err()
}

func (s *Store) AcknowledgeAlert(id int64) error {
	now := time.Now().Unix()
	var source, ruleKey string
	if err := s.db.QueryRow(`SELECT source, rule_key FROM alerts WHERE id=?`, id).Scan(&source, &ruleKey); err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	// Informational SSH login notices are point-in-time security events: once the operator
	// confirms ("Mark as read / Ack"), resolve them directly instead of leaving them stuck active.
	if source == "ssh-watchdog" || strings.HasPrefix(ruleKey, "ssh_login:") {
		_, err := s.db.Exec(
			`UPDATE alerts SET status='resolved', resolved_at=COALESCE(resolved_at, ?), updated_ts=? WHERE id=? AND status IN ('active','acknowledged')`,
			now, now, id,
		)
		return err
	}
	_, err := s.db.Exec(`UPDATE alerts SET status='acknowledged', updated_ts=? WHERE id=? AND status='active'`, now, id)
	return err
}

func (s *Store) ClearResolvedAlerts() (int64, error) {
	res, err := s.db.Exec(`DELETE FROM alerts WHERE status='resolved'`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *Store) ListAlerts(limit int) ([]protocol.AlertRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`
SELECT id, rule_key, ts, updated_ts, severity, node_id, source, title, detail, status, resolved_at, notified
FROM alerts
ORDER BY CASE WHEN status='active' THEN 0 WHEN status='acknowledged' THEN 1 ELSE 2 END, updated_ts DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]protocol.AlertRecord, 0)
	for rows.Next() {
		var a protocol.AlertRecord
		var resAt sql.NullInt64
		var notif int
		if err := rows.Scan(&a.ID, &a.RuleKey, &a.TS, &a.UpdatedTS, &a.Severity, &a.NodeID, &a.Source, &a.Title, &a.Detail, &a.Status, &resAt, &notif); err != nil {
			return nil, err
		}
		if resAt.Valid {
			v := resAt.Int64
			a.ResolvedAt = &v
		}
		a.Notified = notif != 0
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) InsertAudit(actor, ip, action, target, result, detail string) error {
	_, err := s.db.Exec(`
INSERT INTO audit_logs(ts, actor, ip, action, target, result, detail)
VALUES(?,?,?,?,?,?,?)`,
		time.Now().Unix(), actor, ip, action, target, result, detail,
	)
	return err
}

func (s *Store) ListAudit(limit int) ([]protocol.AuditRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 120
	}
	rows, err := s.db.Query(`
SELECT id, ts, actor, ip, action, target, result, detail
FROM audit_logs ORDER BY ts DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]protocol.AuditRecord, 0)
	for rows.Next() {
		var r protocol.AuditRecord
		if err := rows.Scan(&r.ID, &r.TS, &r.Actor, &r.IP, &r.Action, &r.Target, &r.Result, &r.Detail); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CreateSession(token, username, ip, ua string, expiresAt int64) error {
	_, err := s.db.Exec(`INSERT INTO sessions(token, username, expires_at, ip, ua) VALUES(?,?,?,?,?)`,
		token, username, expiresAt, ip, ua)
	return err
}

func (s *Store) ValidateSession(token string) (string, bool) {
	var user string
	var exp int64
	err := s.db.QueryRow(`SELECT username, expires_at FROM sessions WHERE token=?`, token).Scan(&user, &exp)
	if err != nil {
		return "", false
	}
	if time.Now().Unix() > exp {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE token=?`, token)
		return "", false
	}
	return user, true
}

func (s *Store) DeleteSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token=?`, token)
	return err
}

// PruneDemoSessions removes expired sessions and caps total active rows so public demo SQLite never bloats.
func (s *Store) PruneDemoSessions(maxRows int) error {
	if maxRows < 10 {
		maxRows = 100
	}
	now := time.Now().Unix()
	if _, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, now); err != nil {
		return err
	}
	_, err := s.db.Exec(`
		DELETE FROM sessions WHERE token NOT IN (
			SELECT token FROM sessions ORDER BY expires_at DESC LIMIT ?
		)`, maxRows)
	return err
}

// PruneDemoMetrics keeps rolling demo time-series bounded so public demo SQLite never grows unbounded.
func (s *Store) PruneDemoMetrics(maxAgeSec int64) error {
	if maxAgeSec < 3600 {
		maxAgeSec = 25 * 3600
	}
	cutoff := time.Now().Unix() - maxAgeSec
	_, err := s.db.Exec(`DELETE FROM metrics WHERE ts < ?`, cutoff)
	return err
}

func (s *Store) PruneOldData() error {
	now := time.Now().Unix()
	cutoff30d := now - 30*86400
	cutoff14d := now - 14*86400
	if _, err := s.db.Exec(`DELETE FROM metrics WHERE ts < ?`, cutoff30d); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM probe_results WHERE ts < ?`, cutoff14d); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, now); err != nil {
		return err
	}
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE); PRAGMA optimize;`)
	return nil
}

func (s *Store) Checkpoint() {
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE); PRAGMA optimize;`)
}

// BackupToFile writes a consistent, compacted hot snapshot of the SQLite database using VACUUM INTO.
func (s *Store) BackupToFile(destPath string) error {
	_ = os.Remove(destPath)
	if _, err := s.db.Exec(`VACUUM INTO ?`, destPath); err != nil {
		return err
	}
	_ = os.Chmod(destPath, 0600)
	return nil
}

// PushSubscription represents a browser Web Push subscription endpoint and ECDH/auth keys.
type PushSubscription struct {
	Endpoint  string `json:"endpoint"`
	P256DH    string `json:"p256dh"`
	Auth      string `json:"auth"`
	UserAgent string `json:"user_agent,omitempty"`
	CreatedTS int64  `json:"created_ts"`
}

func (s *Store) UpsertPushSubscription(endpoint, p256dh, auth, ua string) error {
	_, err := s.db.Exec(`
INSERT INTO push_subscriptions(endpoint, p256dh, auth, user_agent, created_ts)
VALUES(?,?,?,?,?)
ON CONFLICT(endpoint) DO UPDATE SET
	p256dh=excluded.p256dh,
	auth=excluded.auth,
	user_agent=excluded.user_agent,
	created_ts=excluded.created_ts`,
		endpoint, p256dh, auth, ua, time.Now().Unix(),
	)
	return err
}

func (s *Store) DeletePushSubscription(endpoint string) error {
	_, err := s.db.Exec(`DELETE FROM push_subscriptions WHERE endpoint=?`, endpoint)
	return err
}

func (s *Store) ListPushSubscriptions() ([]PushSubscription, error) {
	rows, err := s.db.Query(`SELECT endpoint, p256dh, auth, user_agent, created_ts FROM push_subscriptions ORDER BY created_ts DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PushSubscription, 0)
	for rows.Next() {
		var ps PushSubscription
		if err := rows.Scan(&ps.Endpoint, &ps.P256DH, &ps.Auth, &ps.UserAgent, &ps.CreatedTS); err != nil {
			return nil, err
		}
		out = append(out, ps)
	}
	return out, rows.Err()
}

func (s *Store) CountPushSubscriptions() int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM push_subscriptions`).Scan(&n)
	return n
}

/* ===========================
   Webhooks (Discord / Slack / ntfy / Generic)
   =========================== */

func (s *Store) ListWebhooks() ([]protocol.WebhookConfig, error) {
	rows, err := s.db.Query(`SELECT id, name, provider, url, enabled, created_ts FROM webhooks ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]protocol.WebhookConfig, 0)
	for rows.Next() {
		var w protocol.WebhookConfig
		var en int
		if err := rows.Scan(&w.ID, &w.Name, &w.Provider, &w.URL, &en, &w.CreatedTS); err != nil {
			return nil, err
		}
		w.Enabled = en != 0
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) GetWebhook(id int64) (*protocol.WebhookConfig, error) {
	var w protocol.WebhookConfig
	var en int
	err := s.db.QueryRow(`SELECT id, name, provider, url, enabled, created_ts FROM webhooks WHERE id=?`, id).
		Scan(&w.ID, &w.Name, &w.Provider, &w.URL, &en, &w.CreatedTS)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	w.Enabled = en != 0
	return &w, nil
}

func (s *Store) CreateWebhook(w protocol.WebhookConfig) (int64, error) {
	en := 0
	if w.Enabled {
		en = 1
	}
	res, err := s.db.Exec(
		`INSERT INTO webhooks(name, provider, url, enabled, created_ts) VALUES(?,?,?,?,?)`,
		w.Name, w.Provider, w.URL, en, time.Now().Unix(),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DeleteWebhook(id int64) error {
	_, err := s.db.Exec(`DELETE FROM webhooks WHERE id=?`, id)
	return err
}

func (s *Store) SetWebhookEnabled(id int64, enabled bool) error {
	en := 0
	if enabled {
		en = 1
	}
	_, err := s.db.Exec(`UPDATE webhooks SET enabled=? WHERE id=?`, en, id)
	return err
}

/* ===========================
   Maintenance / Alert Silence Windows
   =========================== */

func (s *Store) CreateMaintenanceWindow(scope, reason string, startsAt, endsAt int64, createdBy string) (int64, error) {
	res, err := s.db.Exec(
		`INSERT INTO maintenance_windows(scope, reason, starts_at, ends_at, created_by) VALUES(?,?,?,?,?)`,
		scope, reason, startsAt, endsAt, createdBy,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DeleteMaintenanceWindow(id int64) error {
	_, err := s.db.Exec(`DELETE FROM maintenance_windows WHERE id=?`, id)
	return err
}

func (s *Store) ListActiveMaintenanceWindows() ([]protocol.MaintenanceWindow, error) {
	now := time.Now().Unix()
	_, _ = s.db.Exec(`DELETE FROM maintenance_windows WHERE ends_at < ?`, now-86400)
	rows, err := s.db.Query(`
SELECT id, scope, reason, starts_at, ends_at, created_by
FROM maintenance_windows
WHERE ends_at > ?
ORDER BY ends_at ASC`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]protocol.MaintenanceWindow, 0)
	for rows.Next() {
		var m protocol.MaintenanceWindow
		if err := rows.Scan(&m.ID, &m.Scope, &m.Reason, &m.StartsAt, &m.EndsAt, &m.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) IsUnderMaintenance(nodeID string) (bool, *protocol.MaintenanceWindow) {
	now := time.Now().Unix()
	var m protocol.MaintenanceWindow
	err := s.db.QueryRow(`
SELECT id, scope, reason, starts_at, ends_at, created_by
FROM maintenance_windows
WHERE starts_at <= ? AND ends_at > ? AND (scope = 'all' OR scope = ?)
ORDER BY ends_at DESC LIMIT 1`, now, now, nodeID).Scan(
		&m.ID, &m.Scope, &m.Reason, &m.StartsAt, &m.EndsAt, &m.CreatedBy,
	)
	if err != nil {
		return false, nil
	}
	return true, &m
}

/* ===========================
   Incident Timeline & MTTR Metrics
   =========================== */

func (s *Store) SeedDemoAlert(ruleKey, severity, nodeID, source, title, detail string, startTS, resolvedTS int64) error {
	_, err := s.db.Exec(`
INSERT INTO alerts(rule_key, ts, updated_ts, severity, node_id, source, title, detail, status, resolved_at, notified)
VALUES(?,?,?,?,?,?,?,?,'resolved',?,1)`,
		ruleKey, startTS, resolvedTS, severity, nodeID, source, title, detail, resolvedTS,
	)
	return err
}

func (s *Store) ComputeIncidentMetrics() protocol.IncidentMetrics {
	now := time.Now().Unix()
	since30d := now - 30*86400
	var out protocol.IncidentMetrics
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM alerts WHERE status='active'`).Scan(&out.ActiveCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM maintenance_windows WHERE starts_at <= ? AND ends_at > ?`, now, now).Scan(&out.ActiveSilences)

	rows, err := s.db.Query(`
SELECT ts, resolved_at, source FROM alerts
WHERE status='resolved' AND resolved_at IS NOT NULL AND resolved_at >= ts AND ts >= ?`, since30d)
	if err != nil {
		return out
	}
	defer rows.Close()
	var sumSec int64
	var mttrCount int64
	for rows.Next() {
		var startTS, resTS int64
		var src string
		if err := rows.Scan(&startTS, &resTS, &src); err == nil {
			out.Resolved30dCount++
			if src == "ssh-watchdog" {
				continue
			}
			dur := resTS - startTS
			if dur < 1 {
				dur = 1
			}
			mttrCount++
			sumSec += dur
			if dur > out.LongestSec {
				out.LongestSec = dur
			}
		}
	}
	if mttrCount > 0 {
		out.AvgMTTRSec = sumSec / mttrCount
	}
	return out
}
