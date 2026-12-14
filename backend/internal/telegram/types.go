package telegram

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/store"
)

// RuntimeConfig controls dynamic portal URL, branding, language, timezone, and daily schedule.
type RuntimeConfig struct {
	AppName      string
	PortalURL    string
	BotUsername  string
	Lang         string // "en" or "id"
	Location     *time.Location
	DailyHour    int
	DailyEnabled bool
}

var (
	cfgMu  sync.RWMutex
	curCfg = RuntimeConfig{
		AppName:      "OCI-MonitorAnything",
		Lang:         "en",
		Location:     time.UTC,
		DailyHour:    8,
		DailyEnabled: true,
	}
)

// Configure sets global runtime formatting/localization settings for Telegram views & charts.
func Configure(c RuntimeConfig) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if strings.TrimSpace(c.AppName) == "" {
		c.AppName = "OCI-MonitorAnything"
	}
	c.PortalURL = strings.TrimRight(strings.TrimSpace(c.PortalURL), "/")
	c.BotUsername = strings.TrimPrefix(strings.TrimSpace(c.BotUsername), "@")
	if c.Lang != "id" && c.Lang != "en" {
		c.Lang = "en"
	}
	if c.Location == nil {
		c.Location = time.UTC
	}
	curCfg = c
}

// GetConfig returns a snapshot of the current Telegram RuntimeConfig.
func GetConfig() RuntimeConfig {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return curCfg
}

// SetDailySchedule updates the active daily report hour & enabled flag dynamically at runtime.
func SetDailySchedule(hour int, enabled bool) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if hour >= 0 && hour <= 23 {
		curCfg.DailyHour = hour
	}
	curCfg.DailyEnabled = enabled
}

// SetAppName updates the active application display name dynamically at runtime.
func SetAppName(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	cfgMu.Lock()
	curCfg.AppName = name
	cfgMu.Unlock()
}

// SetLocation updates the active timezone location dynamically at runtime.
func SetLocation(loc *time.Location) {
	if loc == nil {
		return
	}
	cfgMu.Lock()
	curCfg.Location = loc
	cfgMu.Unlock()
}

// SetLanguage updates the active bot/alert localization ("en" or "id") dynamically at runtime.
func SetLanguage(lang string) string {
	norm := strings.ToLower(strings.TrimSpace(lang))
	switch norm {
	case "id", "indonesia", "indonesian", "indo":
		norm = "id"
	default:
		norm = "en"
	}
	cfgMu.Lock()
	curCfg.Lang = norm
	cfgMu.Unlock()
	return norm
}

// IsID reports whether Indonesian localization is active.
func IsID() bool {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return curCfg.Lang == "id"
}

// L picks between English and Indonesian copy based on configured APP_LANG.
func L(en, id string) string {
	if IsID() {
		return id
	}
	return en
}

// NowLocal returns the current time in the configured timezone.
func NowLocal() time.Time {
	c := GetConfig()
	return time.Now().In(c.Location)
}

var idMonthsShort = [12]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}
var enMonthsShort = [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

// FormatDateTime formats a timestamp in the configured timezone & language (e.g. "12 Dec 2026, 21:45 UTC").
func FormatDateTime(t time.Time, sep string) string {
	c := GetConfig()
	tl := t.In(c.Location)
	months := enMonthsShort
	if c.Lang == "id" {
		months = idMonthsShort
	}
	zone, _ := tl.Zone()
	if zone == "" {
		zone = "UTC"
	}
	return fmt.Sprintf("%02d %s %04d%s%02d:%02d %s", tl.Day(), months[tl.Month()-1], tl.Year(), sep, tl.Hour(), tl.Minute(), zone)
}

// FormatDateShort formats a calendar date cleanly in the active language.
func FormatDateShort(t time.Time) string {
	months := enMonthsShort
	if IsID() {
		months = idMonthsShort
	}
	return fmt.Sprintf("%02d %s %04d", t.Day(), months[t.Month()-1], t.Year())
}

// TZAbbr returns the current timezone abbreviation (e.g. "WIB", "UTC", "SGT").
func TZAbbr() string {
	z, _ := NowLocal().Zone()
	if z == "" {
		return "UTC"
	}
	return z
}

// RangeLabel returns a localized human-readable timeframe label.
func RangeLabel(rng string) string {
	switch rng {
	case "15m":
		return L("15 Min", "15 Menit")
	case "6h":
		return L("6 Hours", "6 Jam")
	case "24h":
		return L("24 Hours", "24 Jam")
	default:
		return L("1 Hour", "1 Jam")
	}
}

// NodeLive represents a node's in-memory live telemetry cache.
type NodeLive struct {
	Metric    *protocol.MetricSample
	SparkCPU  []float64
	SparkRAM  []float64
	Processes []protocol.ProcessInfo
	Services  []protocol.ServiceInfo
	Security  *protocol.SecuritySnapshot
	Connected bool
}

// NodeState aggregates metadata, live telemetry, and OCI FinOps for a node.
type NodeState struct {
	Meta   store.StoredNode
	Live   *NodeLive
	FinOps *protocol.FinOpsSnapshot
}

// FleetSummary holds computed executive fleet counters.
type FleetSummary struct {
	NodesTotal     int
	NodesOnline    int
	FleetAvgCPU    float64
	FleetRAMUsed   uint64
	FleetRAMTotal  uint64
	CostMTDTotal   float64
	Currency       string
	ProbesTotal    int
	ProbesHealthy  int
	AlertsActive   int
	AlertsCritical int
	HealthScore    int
}

// FleetSnapshot is the full immutable point-in-time snapshot passed to Telegram views & chart renderer.
type FleetSnapshot struct {
	TS           int64
	Summary      FleetSummary
	Interconnect protocol.InterconnectSnapshot
	Nodes        []NodeState
	Probes       []protocol.ProbeView
	Alerts       []protocol.AlertRecord
	RecentAudit  []protocol.AuditRecord
}

// DailyNodeUsage holds aggregated 24-hour resource usage computed from SQLite metrics.
type DailyNodeUsage struct {
	Samples    int
	SpanHours  float64
	CPUAvg     float64
	CPUPeak    float64
	RAMAvg     float64
	RAMPeak    float64
	NetRxBytes float64
	NetTxBytes float64
}

// Backend bridges Hub capabilities into the Telegram bot without circular imports.
type Backend interface {
	Snapshot() FleetSnapshot
	QueryMetrics(nodeID, rangeStr string) ([]protocol.MetricSample, error)
	DiskBreakdown(ctx context.Context, nodeID string) ([]protocol.DiskDirEntry, error)
	GetAlert(alertID int64) (*protocol.AlertRecord, error)
	AckAlert(alertID int64, actor string) error
	RestartService(ctx context.Context, nodeID, unit, actor string) (string, error)
	RunProbes(ctx context.Context, actor string) ([]protocol.ProbeView, error)
	SyncAllFinOps(ctx context.Context, actor string) map[string]string
	UpsertBudget(ctx context.Context, nodeID string, req protocol.RPCUpsertBudgetRequest, actor string) (protocol.RPCUpsertBudgetResponse, error)
	NginxReload(ctx context.Context, nodeID, actor string) (string, error)
	JournalVacuum(ctx context.Context, nodeID, actor string) (string, error)
	SetLanguage(lang, actor string) string
	SetDailySchedule(hour int, enabled bool, actor string)
	LogAudit(actor, ip, action, target, result, detail string)
}
