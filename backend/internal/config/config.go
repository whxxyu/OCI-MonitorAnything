package config

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	"oci-monitor-anything/internal/protocol"
)

// HubConfig centralizes all runtime Hub configuration loaded from environment variables.
type HubConfig struct {
	Bind            string
	DBPath          string
	StaticDir       string
	AppName         string
	PortalURL       string
	PanelUser       string
	PanelPassword   string
	AgentToken      string
	CookieSecure    bool
	Lang            string // "en" or "id"
	Timezone        string // IANA tz name, e.g. "UTC", "Asia/Jakarta"
	Location        *time.Location
	TGBotToken      string
	TGChatID        string
	TGBotUsername   string
	TGEnabled       bool
	TGDailyHour     int
	PeerPingTargets map[string]string // nodeID -> host:port
	OCIAPIPingHost  string
	DefaultProbes   []protocol.ProbeConfig
	HubNodeID       string
	DemoMode        bool
	DemoNodes       int
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(k)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

// LoadHub loads HubConfig from environment variables with safe open-source defaults.
func LoadHub(demoMode bool, demoNodes int) HubConfig {
	portalURL := strings.TrimRight(strings.TrimSpace(os.Getenv("PORTAL_URL")), "/")
	lang := strings.ToLower(envOr("APP_LANG", "en"))
	if lang != "id" && lang != "en" {
		lang = "en"
	}

	tzName := envOr("TIMEZONE", "UTC")
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		if strings.EqualFold(tzName, "Asia/Jakarta") || strings.EqualFold(tzName, "WIB") {
			loc = time.FixedZone("WIB", 7*3600)
			tzName = "Asia/Jakarta"
		} else {
			loc = time.UTC
			tzName = "UTC"
		}
	}

	panelPass := strings.TrimSpace(os.Getenv("PANEL_PASSWORD"))
	if panelPass == "" {
		if pf := strings.TrimSpace(os.Getenv("PANEL_PASSWORD_FILE")); pf != "" {
			if b, err := os.ReadFile(pf); err == nil {
				panelPass = strings.TrimSpace(string(b))
			}
		}
	}

	cookieSecure := envBool("COOKIE_SECURE", strings.HasPrefix(portalURL, "https://"))

	dailyHour, err := strconv.Atoi(envOr("TG_DAILY_DIGEST_HOUR", "8"))
	if err != nil || dailyHour < -1 || dailyHour > 23 {
		dailyHour = 8
	}
	if !envBool("TG_DAILY_DIGEST", true) {
		dailyHour = -1
	}

	botUser := strings.TrimPrefix(strings.TrimSpace(os.Getenv("TG_BOT_USERNAME")), "@")

	// Parse optional PEER_PING_TARGETS="node-b=1.2.3.4:443,node-c=5.6.7.8:443"
	peers := make(map[string]string)
	if rawPeers := strings.TrimSpace(os.Getenv("PEER_PING_TARGETS")); rawPeers != "" {
		for _, part := range strings.Split(rawPeers, ",") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) == 2 && strings.TrimSpace(kv[0]) != "" && strings.TrimSpace(kv[1]) != "" {
				peers[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
			}
		}
	}

	// Parse optional DEFAULT_PROBES_JSON or comma-separated DEFAULT_PROBES="Name=https://...,https://..."
	var defaultProbes []protocol.ProbeConfig
	if rawJSON := strings.TrimSpace(os.Getenv("DEFAULT_PROBES_JSON")); rawJSON != "" {
		_ = json.Unmarshal([]byte(rawJSON), &defaultProbes)
	} else if rawList := strings.TrimSpace(os.Getenv("DEFAULT_PROBES")); rawList != "" {
		for _, entry := range strings.Split(rawList, ",") {
			entry = strings.TrimSpace(entry)
			if entry == "" {
				continue
			}
			name, targetURL := "", entry
			if kv := strings.SplitN(entry, "=", 2); len(kv) == 2 && strings.HasPrefix(strings.TrimSpace(kv[1]), "http") {
				name = strings.TrimSpace(kv[0])
				targetURL = strings.TrimSpace(kv[1])
			}
			if name == "" {
				name = strings.TrimPrefix(strings.TrimPrefix(targetURL, "https://"), "http://")
				if slash := strings.Index(name, "/"); slash > 0 {
					name = name[:slash]
				}
			}
			defaultProbes = append(defaultProbes, protocol.ProbeConfig{
				Name:     name,
				URL:      targetURL,
				Category: "app",
				Enabled:  true,
			})
		}
	}

	if demoNodes < 1 {
		demoNodes = 2
	}
	if demoNodes > 10 {
		demoNodes = 10
	}

	bind := envOr("HUB_BIND", envOr("HUB_LISTEN", "127.0.0.1:9105"))

	return HubConfig{
		Bind:            bind,
		DBPath:          envOr("DB_PATH", "/var/lib/oci-monitor-anything/hub.db"),
		StaticDir:       strings.TrimSpace(os.Getenv("STATIC_DIR")),
		AppName:         envOr("APP_NAME", "OCI-MonitorAnything"),
		PortalURL:       portalURL,
		PanelUser:       envOr("PANEL_USER", "admin"),
		PanelPassword:   panelPass,
		AgentToken:      strings.TrimSpace(os.Getenv("AGENT_TOKEN")),
		CookieSecure:    cookieSecure,
		Lang:            lang,
		Timezone:        tzName,
		Location:        loc,
		TGBotToken:      strings.TrimSpace(os.Getenv("TG_BOT_TOKEN")),
		TGChatID:        strings.TrimSpace(os.Getenv("TG_CHAT_ID")),
		TGBotUsername:   botUser,
		TGEnabled:       envBool("TG_ALERTS_ENABLED", true),
		TGDailyHour:     dailyHour,
		PeerPingTargets: peers,
		OCIAPIPingHost:  strings.TrimSpace(os.Getenv("OCI_API_PING_HOST")),
		DefaultProbes:   defaultProbes,
		HubNodeID:       strings.TrimSpace(os.Getenv("HUB_NODE_ID")),
		DemoMode:        demoMode,
		DemoNodes:       demoNodes,
	}
}
