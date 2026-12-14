package protocol

import "encoding/json"

type NodeMeta struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Region          string `json:"region"`
	TenancyOCID     string `json:"tenancy_ocid"`
	CompartmentOCID string `json:"compartment_ocid,omitempty"`
	InstanceOCID    string `json:"instance_ocid"`
	Shape           string `json:"shape,omitempty"`
	PublicIP        string `json:"public_ip"`
	OS              string `json:"os"`
	Kernel          string `json:"kernel"`
	Arch            string `json:"arch"`
	CPUModel        string `json:"cpu_model"`
	CPUCores        int    `json:"cpu_cores"`
	RAMTotalBytes   uint64 `json:"ram_total_bytes"`
	SwapTotalBytes  uint64 `json:"swap_total_bytes"`
	DiskTotalBytes  uint64 `json:"disk_total_bytes"`
	AgentVersion    string `json:"agent_version"`
}

type MetricSample struct {
	NodeID       string    `json:"node_id"`
	TS           int64     `json:"ts"`
	CPUPct       float64   `json:"cpu_pct"`
	CPUCoresPct  []float64 `json:"cpu_cores_pct"`
	Load1        float64   `json:"load1"`
	Load5        float64   `json:"load5"`
	Load15       float64   `json:"load15"`
	RAMUsed      uint64    `json:"ram_used"`
	RAMAvail     uint64    `json:"ram_avail"`
	RAMTotal     uint64    `json:"ram_total"`
	RAMPct       float64   `json:"ram_pct"`
	SwapUsed     uint64    `json:"swap_used"`
	SwapTotal    uint64    `json:"swap_total"`
	DiskUsed     uint64    `json:"disk_used"`
	DiskTotal    uint64    `json:"disk_total"`
	DiskUsedPct  float64   `json:"disk_used_pct"`
	DiskReadBPS  float64   `json:"disk_read_bps"`
	DiskWriteBPS float64   `json:"disk_write_bps"`
	NetRxBPS     float64   `json:"net_rx_bps"`
	NetTxBPS     float64   `json:"net_tx_bps"`
	TCPEstab     int       `json:"tcp_estab"`
	TCPListen    int       `json:"tcp_listen"`
	UptimeSec    int64     `json:"uptime_sec"`
	ProcsTotal   int       `json:"procs_total"`
	ProcsRunning int       `json:"procs_running"`
}

type ProcessInfo struct {
	PID      int     `json:"pid"`
	Name     string  `json:"name"`
	User     string  `json:"user"`
	Unit     string  `json:"unit"`
	CPUPct   float64 `json:"cpu_pct"`
	MemPct   float64 `json:"mem_pct"`
	RSSBytes uint64  `json:"rss_bytes"`
	State    string  `json:"state"`
}

type ServiceInfo struct {
	Unit        string `json:"unit"`
	DisplayName string `json:"display_name"`
	ActiveState string `json:"active_state"`
	SubState    string `json:"sub_state"`
	LoadState   string `json:"load_state"`
	MemoryBytes uint64 `json:"memory_bytes"`
	MainPID     int    `json:"main_pid"`
	UptimeSec   int64  `json:"uptime_sec"`
	CanControl  bool   `json:"can_control"`
}

type ContainerInfo struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Image      string  `json:"image"`
	State      string  `json:"state"`            // running | restarting | paused | exited | dead | created
	Status     string  `json:"status"`           // e.g. "Up 3 days (healthy)"
	Health     string  `json:"health,omitempty"` // healthy | unhealthy | starting
	CPUPct     float64 `json:"cpu_pct"`
	MemBytes   uint64  `json:"mem_bytes"`
	MemLimit   uint64  `json:"mem_limit"`
	CreatedTS  int64   `json:"created_ts"`
	CanControl bool    `json:"can_control"`
}

type SSHSession struct {
	User        string `json:"user"`
	TTY         string `json:"tty"`
	LoginTime   string `json:"login_time"`
	From        string `json:"from"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
	City        string `json:"city,omitempty"`
	ISP         string `json:"isp,omitempty"`
}

type PortInfo struct {
	Proto   string `json:"proto"`
	Address string `json:"address"`
	Port    string `json:"port"`
	Process string `json:"process"`
}

type SecuritySnapshot struct {
	TS             int64        `json:"ts"`
	ActiveSSH      []SSHSession `json:"active_ssh"`
	ListeningPorts []PortInfo   `json:"listening_ports"`
	FailedSSH24h   int          `json:"failed_ssh_24h"`
	Fail2BanStatus string       `json:"fail2ban_status"`
	Fail2BanBanned int          `json:"fail2ban_banned"`
	RebootRequired bool         `json:"reboot_required"`
}

type TelemetryPush struct {
	Meta       *NodeMeta         `json:"meta,omitempty"`
	Metric     MetricSample      `json:"metric"`
	Processes  []ProcessInfo     `json:"processes,omitempty"`
	Services   []ServiceInfo     `json:"services,omitempty"`
	Containers []ContainerInfo   `json:"containers,omitempty"`
	Security   *SecuritySnapshot `json:"security,omitempty"`
}

type DailyCost struct {
	Date string  `json:"date"`
	Cost float64 `json:"cost"`
}

type BudgetAlertRule struct {
	Name          string  `json:"name"`
	Type          string  `json:"type"`
	Threshold     float64 `json:"threshold"`
	ThresholdType string  `json:"threshold_type"`
	Recipients    string  `json:"recipients"`
	State         string  `json:"state"`
}

type BudgetItem struct {
	Name           string            `json:"name"`
	Amount         *float64          `json:"amount"`
	Actual         *float64          `json:"actual"`
	Forecast       *float64          `json:"forecast"`
	Currency       string            `json:"currency"`
	State          string            `json:"state,omitempty"`
	ResetPeriod    string            `json:"reset_period,omitempty"`
	AlertRuleCount int               `json:"alert_rule_count,omitempty"`
	AlertRules     []BudgetAlertRule `json:"alert_rules,omitempty"`
}

type FinOpsSectionRow struct {
	Cells  []string               `json:"cells"`
	Status string                 `json:"status"`
	Values map[string]interface{} `json:"values"`
}

type FinOpsSection struct {
	ID      string             `json:"id"`
	Title   string             `json:"title"`
	Columns []string           `json:"columns"`
	Rows    []FinOpsSectionRow `json:"rows"`
	Note    string             `json:"note"`
}

type CompartmentInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Instances int    `json:"instances"`
	Volumes   int    `json:"volumes"`
}

type OrphanVolume struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Type               string `json:"type"` // "block" | "boot"
	SizeGB             int64  `json:"size_gb"`
	AvailabilityDomain string `json:"availability_domain,omitempty"`
	CompartmentName    string `json:"compartment_name,omitempty"`
	CreatedAt          string `json:"created_at,omitempty"`
}

type OCILimitItem struct {
	Service   string  `json:"service"`
	Name      string  `json:"name"`
	LimitName string  `json:"limit_name"`
	Used      float64 `json:"used"`
	Limit     float64 `json:"limit"`
	Available float64 `json:"available"`
	Unit      string  `json:"unit"`
}

type FinOpsSnapshot struct {
	NodeID         string            `json:"node_id"`
	TS             int64             `json:"ts"`
	Region         string            `json:"region"`
	Account        string            `json:"account"`
	AccountSource  string            `json:"account_source,omitempty"` // "manual" | "limits-api" | "auto-capacity" | "auto-regions" | "auto-spend" | "auto-default"
	Currency       string            `json:"currency"`
	CostYesterday  float64           `json:"cost_yesterday"`
	CostMTD        float64           `json:"cost_mtd"`
	CostSeries     []DailyCost       `json:"cost_series"`
	Budgets        []BudgetItem      `json:"budgets"`
	Sections       []FinOpsSection   `json:"sections"`
	Compartments   []CompartmentInfo `json:"compartments,omitempty"`
	OrphanVolumes  []OrphanVolume    `json:"orphan_volumes,omitempty"`
	ServiceLimits  []OCILimitItem    `json:"service_limits,omitempty"`
	IdleCPUP95     *float64          `json:"idle_cpu_p95"`
	IdleRAMP95     *float64          `json:"idle_ram_p95"`
	IdleSafe       bool              `json:"idle_safe"`
	OCPUUsed       float64           `json:"ocpu_used"`
	OCPULimit      float64           `json:"ocpu_limit"`
	RAMGBUsed      float64           `json:"ram_gb_used"`
	RAMGBLimit     float64           `json:"ram_gb_limit"`
	StorageUsedGB  float64           `json:"storage_used_gb"`
	StorageLimitGB float64           `json:"storage_limit_gb"`
	EgressUsedGB   float64           `json:"egress_used_gb"`
	EgressLimitGB  float64           `json:"egress_limit_gb"`
	Alerts         []string          `json:"alerts"`
	Errors         []string          `json:"errors"`
	Status         string            `json:"status"`
	ErrorMsg       string            `json:"error_msg,omitempty"`
	IAMConfigured  bool              `json:"iam_configured"`
	BudgetWritable bool              `json:"budget_writable"`
	Source         string            `json:"source,omitempty"` // "oci-sdk" | "demo" | "no-iam"
}

type RPCUpsertBudgetRequest struct {
	Name     string  `json:"name,omitempty"`
	Amount   float64 `json:"amount"`
	Email    string  `json:"email"`
	RuleType string  `json:"rule_type,omitempty"` // ACTUAL | FORECAST
}

type RPCUpsertBudgetResponse struct {
	OK      bool        `json:"ok"`
	Budget  *BudgetItem `json:"budget,omitempty"`
	Message string      `json:"message"`
}

type WSMessage struct {
	Type    string          `json:"type"`
	ReqID   string          `json:"req_id,omitempty"`
	Action  string          `json:"action,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Error   string          `json:"error,omitempty"`
}

type RPCLogsRequest struct {
	Unit   string `json:"unit"`
	Lines  int    `json:"lines"`
	Search string `json:"search,omitempty"`
}

type RPCLogsResponse struct {
	Unit  string   `json:"unit"`
	Lines []string `json:"lines"`
}

type RPCServiceActionRequest struct {
	Unit   string `json:"unit"`
	Action string `json:"action"` // restart | reload
}

type RPCServiceActionResponse struct {
	Unit    string       `json:"unit"`
	Action  string       `json:"action"`
	OK      bool         `json:"ok"`
	Output  string       `json:"output"`
	Service *ServiceInfo `json:"service,omitempty"`
}

type RPCContainerLogsRequest struct {
	Container string `json:"container"`
	Lines     int    `json:"lines"`
	Search    string `json:"search,omitempty"`
}

type RPCContainerLogsResponse struct {
	Container string   `json:"container"`
	Lines     []string `json:"lines"`
}

type RPCContainerActionRequest struct {
	Container string `json:"container"`
	Action    string `json:"action"` // restart | start | stop
}

type RPCContainerActionResponse struct {
	Container string `json:"container"`
	Action    string `json:"action"`
	OK        bool   `json:"ok"`
	Output    string `json:"output"`
}

type ProbeConfig struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	NodeHint string `json:"node_hint"`
	Category string `json:"category"`
	Enabled  bool   `json:"enabled"`
}

type ProbeResult struct {
	ProbeID     int64  `json:"probe_id"`
	TS          int64  `json:"ts"`
	StatusCode  int    `json:"status_code"`
	OK          bool   `json:"ok"`
	TTFBMs      int64  `json:"ttfb_ms"`
	SSLDaysLeft *int   `json:"ssl_days_left"`
	SSLIssuer   string `json:"ssl_issuer"`
	TLSVersion  string `json:"tls_version"`
	Error       string `json:"error,omitempty"`
}

type ProbeView struct {
	ProbeConfig
	Latest       *ProbeResult  `json:"latest,omitempty"`
	Uptime24hPct float64       `json:"uptime_24h_pct"`
	AvgTTFBMs    float64       `json:"avg_ttfb_ms"`
	History      []ProbeResult `json:"history"`
}

type AlertRecord struct {
	ID         int64  `json:"id"`
	RuleKey    string `json:"rule_key"`
	TS         int64  `json:"ts"`
	UpdatedTS  int64  `json:"updated_ts"`
	Severity   string `json:"severity"` // info | warning | critical
	NodeID     string `json:"node_id"`
	Source     string `json:"source"`
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	Status     string `json:"status"` // active | acknowledged | resolved
	ResolvedAt *int64 `json:"resolved_at,omitempty"`
	Notified   bool   `json:"notified"`
}

type AuditRecord struct {
	ID     int64  `json:"id"`
	TS     int64  `json:"ts"`
	Actor  string `json:"actor"`
	IP     string `json:"ip"`
	Action string `json:"action"`
	Target string `json:"target"`
	Result string `json:"result"`
	Detail string `json:"detail,omitempty"`
}

type DiskDirEntry struct {
	Path  string `json:"path"`
	Bytes uint64 `json:"bytes"`
}

type RPCDiskBreakdownResponse struct {
	NodeID string         `json:"node_id"`
	TS     int64          `json:"ts"`
	Dirs   []DiskDirEntry `json:"dirs"`
}

type RPCRunbookResponse struct {
	OK     bool   `json:"ok"`
	Action string `json:"action"`
	Output string `json:"output"`
}

type PeerLatency struct {
	NodeID    string    `json:"node_id"`
	Region    string    `json:"region"`
	Address   string    `json:"address"`
	RTTMs     float64   `json:"rtt_ms"`
	Reachable bool      `json:"reachable"`
	ProbeMode string    `json:"probe_mode,omitempty"` // "tcp" | "wss" | "offline"
	HistoryMs []float64 `json:"history_ms"`
}

type InterconnectSnapshot struct {
	TS           int64         `json:"ts"`
	HubNodeID    string        `json:"hub_node_id,omitempty"`
	HubRegion    string        `json:"hub_region,omitempty"`
	OCIAPIRegion string        `json:"oci_api_region,omitempty"`
	IDToSGMs     float64       `json:"id_to_sg_ms"`
	CloudflareMs float64       `json:"cloudflare_ms"`
	OCIAPIMs     float64       `json:"oci_api_ms"`
	SGReachable  bool          `json:"sg_reachable"`
	HistorySGMs  []float64     `json:"history_sg_ms"`
	Peers        []PeerLatency `json:"peers"`
}

type AppConfigPublic struct {
	AppName            string `json:"app_name"`
	PortalURL          string `json:"portal_url"`
	BotUsername        string `json:"bot_username"`
	DefaultLang        string `json:"default_lang"`
	Timezone           string `json:"timezone"`
	DailyDigestHour    int    `json:"daily_digest_hour"`
	DailyDigestEnabled bool   `json:"daily_digest_enabled"`
	TelegramConfigured bool   `json:"telegram_configured"`
	TelegramEnabled    bool   `json:"telegram_enabled"`
	DemoMode           bool   `json:"demo_mode"`
	Version            string `json:"version"`
	Commit             string `json:"commit,omitempty"`
	LatestVersion      string `json:"latest_version,omitempty"`
	UpdateAvailable    bool   `json:"update_available,omitempty"`
	ReleaseURL         string `json:"release_url,omitempty"`
}

type WebhookConfig struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Provider  string `json:"provider"` // "discord" | "slack" | "ntfy" | "generic"
	URL       string `json:"url"`
	Enabled   bool   `json:"enabled"`
	CreatedTS int64  `json:"created_ts"`
}

type MaintenanceWindow struct {
	ID        int64  `json:"id"`
	Scope     string `json:"scope"` // "all" or node_id
	Reason    string `json:"reason"`
	StartsAt  int64  `json:"starts_at"`
	EndsAt    int64  `json:"ends_at"`
	CreatedBy string `json:"created_by"`
}

type IncidentMetrics struct {
	ActiveCount      int   `json:"active_count"`
	Resolved30dCount int   `json:"resolved_30d_count"`
	AvgMTTRSec       int64 `json:"avg_mttr_sec"`
	LongestSec       int64 `json:"longest_sec"`
	ActiveSilences   int   `json:"active_silences"`
}
