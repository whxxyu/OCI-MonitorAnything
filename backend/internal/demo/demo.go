package demo

import (
	"fmt"
	"math"
	"time"

	"oci-monitor-anything/internal/protocol"
	"oci-monitor-anything/internal/store"
)

type demoNodeSpec struct {
	ID      string
	Region  string
	IP      string
	Tenancy string
	Comp    string
	Inst    string
	CPU     float64
	RAM     float64
	DiskPct float64
	Egress  float64
	Email   string
}

var demoSpecs = []demoNodeSpec{
	{
		ID:      "oci-us-west",
		Region:  "us-phoenix-1",
		IP:      "203.0.113.10",
		Tenancy: "ocid1.tenancy.oc1..exampledemo0000000000000000000001",
		Comp:    "ocid1.tenancy.oc1..exampledemo0000000000000000000001",
		Inst:    "ocid1.instance.oc1.phx.exampledemo0000000000000001",
		CPU:     22.4,
		RAM:     31.2,
		DiskPct: 18.6,
		Egress:  142.8,
		Email:   "ops-west@example.com",
	},
	{
		ID:      "oci-eu-frankfurt",
		Region:  "eu-frankfurt-1",
		IP:      "203.0.113.20",
		Tenancy: "ocid1.tenancy.oc1..exampledemo0000000000000000000002",
		Comp:    "ocid1.tenancy.oc1..exampledemo0000000000000000000002",
		Inst:    "ocid1.instance.oc1.eu-frankfurt-1.exampledemo00002",
		CPU:     20.8,
		RAM:     24.5,
		DiskPct: 11.4,
		Egress:  68.4,
		Email:   "ops-eu@example.com",
	},
	{
		ID:      "oci-ap-tokyo",
		Region:  "ap-tokyo-1",
		IP:      "203.0.113.30",
		Tenancy: "ocid1.tenancy.oc1..exampledemo0000000000000000000003",
		Comp:    "ocid1.tenancy.oc1..exampledemo0000000000000000000003",
		Inst:    "ocid1.instance.oc1.ap-tokyo-1.exampledemo000000003",
		CPU:     24.1,
		RAM:     28.0,
		DiskPct: 14.2,
		Egress:  51.2,
		Email:   "ops-ap@example.com",
	},
	{
		ID:      "oci-ap-singapore",
		Region:  "ap-singapore-1",
		IP:      "203.0.113.40",
		Tenancy: "ocid1.tenancy.oc1..exampledemo0000000000000000000004",
		Comp:    "ocid1.tenancy.oc1..exampledemo0000000000000000000004",
		Inst:    "ocid1.instance.oc1.ap-singapore-1.exampledemo00004",
		CPU:     26.3,
		RAM:     34.8,
		DiskPct: 22.1,
		Egress:  94.6,
		Email:   "ops-sg@example.com",
	},
	{
		ID:      "oci-uk-london",
		Region:  "uk-london-1",
		IP:      "203.0.113.50",
		Tenancy: "ocid1.tenancy.oc1..exampledemo0000000000000000000005",
		Comp:    "ocid1.tenancy.oc1..exampledemo0000000000000000000005",
		Inst:    "ocid1.instance.oc1.uk-london-1.exampledemo00000005",
		CPU:     21.5,
		RAM:     26.4,
		DiskPct: 16.0,
		Egress:  77.3,
		Email:   "ops-uk@example.com",
	},
	{
		ID:      "oci-ap-sydney",
		Region:  "ap-sydney-1",
		IP:      "203.0.113.60",
		Tenancy: "ocid1.tenancy.oc1..exampledemo0000000000000000000006",
		Comp:    "ocid1.tenancy.oc1..exampledemo0000000000000000000006",
		Inst:    "ocid1.instance.oc1.ap-sydney-1.exampledemo00000006",
		CPU:     23.0,
		RAM:     29.5,
		DiskPct: 15.8,
		Egress:  44.1,
		Email:   "ops-au@example.com",
	},
	{
		ID:      "oci-ap-seoul",
		Region:  "ap-seoul-1",
		IP:      "203.0.113.70",
		Tenancy: "ocid1.tenancy.oc1..exampledemo0000000000000000000007",
		Comp:    "ocid1.tenancy.oc1..exampledemo0000000000000000000007",
		Inst:    "ocid1.instance.oc1.ap-seoul-1.exampledemo000000007",
		CPU:     25.2,
		RAM:     32.1,
		DiskPct: 19.3,
		Egress:  62.0,
		Email:   "ops-kr@example.com",
	},
	{
		ID:      "oci-ap-mumbai",
		Region:  "ap-mumbai-1",
		IP:      "203.0.113.80",
		Tenancy: "ocid1.tenancy.oc1..exampledemo0000000000000000000008",
		Comp:    "ocid1.tenancy.oc1..exampledemo0000000000000000000008",
		Inst:    "ocid1.instance.oc1.ap-mumbai-1.exampledemo00000008",
		CPU:     20.4,
		RAM:     25.0,
		DiskPct: 13.5,
		Egress:  39.8,
		Email:   "ops-in@example.com",
	},
	{
		ID:      "oci-ca-toronto",
		Region:  "ca-toronto-1",
		IP:      "203.0.113.90",
		Tenancy: "ocid1.tenancy.oc1..exampledemo0000000000000000000009",
		Comp:    "ocid1.tenancy.oc1..exampledemo0000000000000000000009",
		Inst:    "ocid1.instance.oc1.ca-toronto-1.exampledemo0000009",
		CPU:     22.9,
		RAM:     27.6,
		DiskPct: 17.4,
		Egress:  58.5,
		Email:   "ops-ca@example.com",
	},
	{
		ID:      "oci-sa-saopaulo",
		Region:  "sa-saopaulo-1",
		IP:      "203.0.113.100",
		Tenancy: "ocid1.tenancy.oc1..exampledemo0000000000000000000010",
		Comp:    "ocid1.tenancy.oc1..exampledemo0000000000000000000010",
		Inst:    "ocid1.instance.oc1.sa-saopaulo-1.exampledemo000010",
		CPU:     21.1,
		RAM:     24.8,
		DiskPct: 12.9,
		Egress:  33.4,
		Email:   "ops-sa@example.com",
	},
}

// Seed populates realistic anonymized OCI telemetry, FinOps, probes, and audit entries into SQLite for `--demo`.
func Seed(st *store.Store, nodeCount int) []protocol.NodeMeta {
	if nodeCount < 1 {
		nodeCount = 2
	}
	if nodeCount > len(demoSpecs) {
		nodeCount = len(demoSpecs)
	}
	now := time.Now().Unix()
	var metas []protocol.NodeMeta

	for i := 0; i < nodeCount; i++ {
		sp := demoSpecs[i]
		meta := protocol.NodeMeta{
			ID:              sp.ID,
			Name:            sp.ID,
			Region:          sp.Region,
			TenancyOCID:     sp.Tenancy,
			CompartmentOCID: sp.Comp,
			InstanceOCID:    sp.Inst,
			Shape:           "VM.Standard.A1.Flex",
			PublicIP:        sp.IP,
			OS:              "Ubuntu 24.04.2 LTS",
			Kernel:          "6.8.0-1018-oracle",
			Arch:            "arm64",
			CPUModel:        "Neoverse-N1",
			CPUCores:        4,
			RAMTotalBytes:   24 * 1024 * 1024 * 1024,
			SwapTotalBytes:  4 * 1024 * 1024 * 1024,
			DiskTotalBytes:  200 * 1024 * 1024 * 1024,
			AgentVersion:    "1.1.0-demo",
		}
		_ = st.UpsertNode(meta, now)
		metas = append(metas, meta)

		// Seed rolling 24h metrics: 5-min cadence for 24h..1h ago, 1-min cadence for last 1h (dense 15m & 1h charts)
		insertDemoPoint := func(ts int64, seq int) {
			wave := math.Sin(float64(seq)/9.0+float64(i)) * 4.5
			spike := 0.0
			if seq%47 == 0 {
				spike = 11.0
			}
			cpu := math.Max(15, math.Min(92, sp.CPU+wave+spike))
			ram := math.Max(18, math.Min(80, sp.RAM+math.Cos(float64(seq)/18.0)*2.1))
			ramUsed := uint64(float64(meta.RAMTotalBytes) * ram / 100.0)
			diskUsed := uint64(float64(meta.DiskTotalBytes) * sp.DiskPct / 100.0)
			_ = st.InsertMetric(protocol.MetricSample{
				NodeID:       sp.ID,
				TS:           ts,
				CPUPct:       math.Round(cpu*10) / 10,
				CPUCoresPct:  []float64{cpu + 1.2, cpu - 0.8, cpu + 0.5, cpu - 0.9},
				Load1:        math.Round((cpu/35.0)*100) / 100,
				Load5:        math.Round((cpu/38.0)*100) / 100,
				Load15:       math.Round((cpu/40.0)*100) / 100,
				RAMUsed:      ramUsed,
				RAMAvail:     meta.RAMTotalBytes - ramUsed,
				RAMTotal:     meta.RAMTotalBytes,
				RAMPct:       math.Round(ram*10) / 10,
				SwapUsed:     0,
				SwapTotal:    meta.SwapTotalBytes,
				DiskUsed:     diskUsed,
				DiskTotal:    meta.DiskTotalBytes,
				DiskUsedPct:  sp.DiskPct,
				DiskReadBPS:  (120 + math.Abs(wave)*30) * 1024,
				DiskWriteBPS: (280 + math.Abs(wave)*45) * 1024,
				NetRxBPS:     (65 + math.Abs(wave)*18) * 1024,
				NetTxBPS:     (95 + math.Abs(wave)*25) * 1024,
				TCPEstab:     64 + i*19 + int(math.Abs(wave)*3),
				TCPListen:    14 + i*2,
				UptimeSec:    int64(18*86400 + 6*3600 + i*14400),
				ProcsTotal:   248 + i*31,
				ProcsRunning: 2,
			})
		}
		for step := 288; step > 12; step-- {
			insertDemoPoint(now-int64(step*300), step)
		}
		for min := 60; min >= 0; min-- {
			insertDemoPoint(now-int64(min*60), min)
		}

		// 30-day zero-cost FinOps snapshot
		series := make([]protocol.DailyCost, 0, 30)
		today := time.Now().UTC()
		for d := 29; d >= 0; d-- {
			series = append(series, protocol.DailyCost{
				Date: today.AddDate(0, 0, -d-1).Format("2006-01-02"),
				Cost: 0,
			})
		}
		cpuP95 := 23.4 + float64(i)*1.8
		ramP95 := 31.8 - float64(i)*3.2
		amt := 0.01
		act := 0.0
		fc := 0.0
		_ = st.SaveFinOps(protocol.FinOpsSnapshot{
			NodeID:         sp.ID,
			TS:             now,
			Region:         sp.Region,
			Account:        "payg",
			AccountSource:  "limits-api",
			Currency:       "USD",
			CostYesterday:  0,
			CostMTD:        0,
			CostSeries:     series,
			IdleCPUP95:     &cpuP95,
			IdleRAMP95:     &ramP95,
			IdleSafe:       true,
			OCPUUsed:       4,
			OCPULimit:      4,
			RAMGBUsed:      24,
			RAMGBLimit:     24,
			StorageUsedGB:  200,
			StorageLimitGB: 200,
			EgressUsedGB:   sp.Egress,
			EgressLimitGB:  10240,
			IAMConfigured:  true,
			BudgetWritable: true,
			Source:         "demo",
			Status:         "ok",
			Budgets: []protocol.BudgetItem{
				{
					Name:           "oci-monitor-anything-free-guard",
					Amount:         &amt,
					Actual:         &act,
					Forecast:       &fc,
					Currency:       "USD",
					State:          "ACTIVE",
					ResetPeriod:    "MONTHLY",
					AlertRuleCount: 1,
					AlertRules: []protocol.BudgetAlertRule{
						{
							Name:          "oci-monitor-anything-spend-alert",
							Type:          "ACTUAL",
							Threshold:     0.01,
							ThresholdType: "ABSOLUTE",
							Recipients:    sp.Email,
							State:         "ACTIVE",
						},
					},
				},
			},
			Sections: []protocol.FinOpsSection{
				{
					ID:      "a1_hours",
					Title:   "A1 Compute Hours (MTD)",
					Columns: []string{"Metric", "Used", "Projected", "Free Limit"},
					Rows: []protocol.FinOpsSectionRow{
						{
							Cells:  []string{"OCPU-h", "1,120", "2,880", "3,000"},
							Status: "ok",
							Values: map[string]interface{}{"used": 1120, "projected": 2880, "limit": 3000},
						},
						{
							Cells:  []string{"GB-h", "6,720", "17,280", "18,000"},
							Status: "ok",
							Values: map[string]interface{}{"used": 6720, "projected": 17280, "limit": 18000},
						},
					},
				},
			},
		})
	}

	// Demo HTTPS probes
	demoProbes := []struct {
		Name, URL, Node, Cat string
		TTFB                 int64
		SSL                  int
	}{
		{"Control Plane", "https://monitor.example.com/api/healthz", metas[0].ID, "ops", 18, 84},
		{"API Gateway", "https://api.example.com/health", metas[0].ID, "ai", 34, 72},
		{"Web Portal", "https://app.example.com/", metas[0].ID, "app", 46, 65},
		{"Edge Proxy", "https://edge.example.com/", metas[len(metas)-1].ID, "proxy", 52, 79},
		{"Webhook Engine", "https://hooks.example.com/ping", metas[0].ID, "webhook", 61, 68},
	}
	for _, dp := range demoProbes {
		id, err := st.CreateProbe(protocol.ProbeConfig{
			Name:     dp.Name,
			URL:      dp.URL,
			NodeHint: dp.Node,
			Category: dp.Cat,
			Enabled:  true,
		})
		if err == nil {
			ssl := dp.SSL
			for k := 12; k >= 0; k-- {
				_ = st.InsertProbeResult(protocol.ProbeResult{
					ProbeID:     id,
					TS:          now - int64(k*60),
					StatusCode:  200,
					OK:          true,
					TTFBMs:      dp.TTFB + int64((k*7)%11),
					SSLDaysLeft: &ssl,
					SSLIssuer:   "Let's Encrypt R11",
					TLSVersion:  "TLS 1.3",
				})
			}
		}
	}

	_ = st.InsertAudit("admin", "203.0.113.5", "auth.login", "panel", "ok", "demo session started")
	_ = st.InsertAudit("scheduler", "local", "ops.daily_briefing", "telegram", "ok", "08:00 daily report delivered")
	_ = st.InsertAudit("admin", "203.0.113.5", "finops.budget", metas[0].ID, "ok", "guard $0.01 verified")

	// Seed 2 historical resolved demo incidents so Incident Timeline & MTTR metrics render immediately in --demo
	_ = st.SeedDemoAlert("svc_down:"+metas[0].ID+":nginx.service", "critical", metas[0].ID, "systemd",
		"Service stopped: nginx.service on "+metas[0].ID,
		"Unit nginx.service detected as failed (auto-recovered after config reload)",
		now-6*3600, now-6*3600+195)
	_ = st.SeedDemoAlert("ram_high:"+metas[len(metas)-1].ID, "warning", metas[len(metas)-1].ID, "memory",
		"High RAM usage on "+metas[len(metas)-1].ID+" (91.4%)",
		"Memory peaked at 91.4% during scheduled container backup",
		now-2*86400, now-2*86400+420)
	return metas
}

// BuildLiveSample creates realistic live cache entries for a demo node.
func BuildLiveSample(meta protocol.NodeMeta, idx int, tick int) (protocol.MetricSample, []protocol.ProcessInfo, []protocol.ServiceInfo, protocol.SecuritySnapshot) {
	sp := demoSpecs[idx%len(demoSpecs)]
	wave := math.Sin(float64(tick)/4.0+float64(idx)) * 2.4
	cpu := math.Round(math.Max(8, math.Min(92, sp.CPU+wave))*10) / 10
	ram := math.Round(math.Max(10, math.Min(88, sp.RAM+math.Cos(float64(tick)/6.0+float64(idx))*1.2))*10) / 10
	ramUsed := uint64(float64(meta.RAMTotalBytes) * ram / 100.0)
	diskPct := math.Round(math.Max(5, math.Min(85, sp.DiskPct))*10) / 10
	diskUsed := uint64(float64(meta.DiskTotalBytes) * diskPct / 100.0)

	m := protocol.MetricSample{
		NodeID:       meta.ID,
		TS:           time.Now().Unix(),
		CPUPct:       cpu,
		CPUCoresPct:  []float64{cpu + 1.0, cpu - 0.5, cpu + 0.4, cpu - 0.9},
		Load1:        math.Round((cpu/32.0)*100) / 100,
		Load5:        0.72,
		Load15:       0.68,
		RAMUsed:      ramUsed,
		RAMAvail:     meta.RAMTotalBytes - ramUsed,
		RAMTotal:     meta.RAMTotalBytes,
		RAMPct:       ram,
		SwapUsed:     0,
		SwapTotal:    meta.SwapTotalBytes,
		DiskUsed:     diskUsed,
		DiskTotal:    meta.DiskTotalBytes,
		DiskUsedPct:  math.Round(diskPct*10) / 10,
		DiskReadBPS:  (125 + math.Abs(wave)*26) * 1024,
		DiskWriteBPS: (290 + math.Abs(wave)*38) * 1024,
		NetRxBPS:     (72 + math.Abs(wave)*22) * 1024,
		NetTxBPS:     (112 + math.Abs(wave)*28) * 1024,
		TCPEstab:     72 + idx*14 + int(math.Abs(wave)*4),
		TCPListen:    14,
		UptimeSec:    int64(18*86400 + 6*3600 + tick*3),
		ProcsTotal:   264,
		ProcsRunning: 2,
	}

	procs := []protocol.ProcessInfo{
		{PID: 1042, Name: "dockerd", User: "root", Unit: "docker.service", CPUPct: 8.4, MemPct: 6.2, RSSBytes: 1520 * 1024 * 1024, State: "S"},
		{PID: 1388, Name: "postgres", User: "postgres", Unit: "postgresql.service", CPUPct: 5.2, MemPct: 9.8, RSSBytes: 2410 * 1024 * 1024, State: "S"},
		{PID: 1612, Name: "nginx", User: "www-data", Unit: "nginx.service", CPUPct: 2.1, MemPct: 1.4, RSSBytes: 340 * 1024 * 1024, State: "S"},
		{PID: 1890, Name: "redis-server", User: "redis", Unit: "redis-server.service", CPUPct: 1.6, MemPct: 2.0, RSSBytes: 490 * 1024 * 1024, State: "S"},
		{PID: 2104, Name: "oci-ma-hub", User: "root", Unit: "oci-monitor-anything-hub.service", CPUPct: 0.6, MemPct: 0.2, RSSBytes: 44 * 1024 * 1024, State: "S"},
	}

	svcs := []protocol.ServiceInfo{
		{Unit: "nginx.service", DisplayName: "Nginx Web Server", ActiveState: "active", SubState: "running", LoadState: "loaded", MemoryBytes: 340 * 1024 * 1024, MainPID: 1612, UptimeSec: m.UptimeSec, CanControl: true},
		{Unit: "docker.service", DisplayName: "Docker Engine", ActiveState: "active", SubState: "running", LoadState: "loaded", MemoryBytes: 1520 * 1024 * 1024, MainPID: 1042, UptimeSec: m.UptimeSec, CanControl: true},
		{Unit: "postgresql.service", DisplayName: "PostgreSQL", ActiveState: "active", SubState: "running", LoadState: "loaded", MemoryBytes: 2410 * 1024 * 1024, MainPID: 1388, UptimeSec: m.UptimeSec, CanControl: true},
		{Unit: "redis-server.service", DisplayName: "Redis", ActiveState: "active", SubState: "running", LoadState: "loaded", MemoryBytes: 490 * 1024 * 1024, MainPID: 1890, UptimeSec: m.UptimeSec, CanControl: true},
		{Unit: "fail2ban.service", DisplayName: "Fail2Ban IPS", ActiveState: "active", SubState: "running", LoadState: "loaded", MemoryBytes: 28 * 1024 * 1024, MainPID: 912, UptimeSec: m.UptimeSec, CanControl: true},
		{Unit: "oci-monitor-anything-agent.service", DisplayName: "OCI-MonitorAnything Agent", ActiveState: "active", SubState: "running", LoadState: "loaded", MemoryBytes: 24 * 1024 * 1024, MainPID: 2140, UptimeSec: m.UptimeSec, CanControl: false},
	}

	activeSSH := []protocol.SSHSession{}
	if idx == 0 {
		activeSSH = []protocol.SSHSession{
			{
				User:        "ubuntu",
				TTY:         "pts/0",
				LoginTime:   "19:42",
				From:        "198.51.100.24",
				Country:     "Singapore",
				CountryCode: "SG",
				City:        "Singapore",
				ISP:         "Example Transit",
			},
		}
	}

	sec := protocol.SecuritySnapshot{
		TS:             time.Now().Unix(),
		ActiveSSH:      activeSSH,
		FailedSSH24h:   14 + idx*9,
		Fail2BanStatus: "active",
		Fail2BanBanned: 3 + idx*2,
		RebootRequired: false,
		ListeningPorts: []protocol.PortInfo{
			{Proto: "tcp", Address: "0.0.0.0", Port: "443", Process: "nginx"},
			{Proto: "tcp", Address: "0.0.0.0", Port: "80", Process: "nginx"},
			{Proto: "tcp", Address: "0.0.0.0", Port: "22", Process: "sshd"},
			{Proto: "tcp", Address: "127.0.0.1", Port: "9105", Process: "oci-ma-hub"},
			{Proto: "tcp", Address: "127.0.0.1", Port: "5432", Process: "postgres"},
		},
	}

	return m, procs, svcs, sec
}

// BuildDemoContainers returns realistic simulated Docker containers for `--demo`.
func BuildDemoContainers(idx int, tick int) []protocol.ContainerInfo {
	wave := math.Abs(math.Sin(float64(tick)/5.0 + float64(idx)))
	now := time.Now().Unix()
	limit := uint64(24) * 1024 * 1024 * 1024
	return []protocol.ContainerInfo{
		{
			ID:         fmt.Sprintf("d10a%02d8f4b2c", idx+1),
			Name:       "postgres-primary",
			Image:      "postgres:16-alpine",
			State:      "running",
			Status:     "Up 18 days (healthy)",
			Health:     "healthy",
			CPUPct:     math.Round((4.2+wave*2.6)*10) / 10,
			MemBytes:   uint64(1420+idx*180) * 1024 * 1024,
			MemLimit:   limit,
			CreatedTS:  now - 18*86400,
			CanControl: true,
		},
		{
			ID:         fmt.Sprintf("e20b%02d7c9a1e", idx+1),
			Name:       "n8n-workflows",
			Image:      "n8nio/n8n:latest",
			State:      "running",
			Status:     "Up 11 days (healthy)",
			Health:     "healthy",
			CPUPct:     math.Round((2.4+wave*1.9)*10) / 10,
			MemBytes:   uint64(640+idx*75) * 1024 * 1024,
			MemLimit:   limit,
			CreatedTS:  now - 11*86400,
			CanControl: true,
		},
		{
			ID:         fmt.Sprintf("f30c%02d6d1e8a", idx+1),
			Name:       "redis-cache",
			Image:      "redis:7-alpine",
			State:      "running",
			Status:     "Up 18 days (healthy)",
			Health:     "healthy",
			CPUPct:     math.Round((0.9+wave*0.7)*10) / 10,
			MemBytes:   uint64(210+idx*30) * 1024 * 1024,
			MemLimit:   limit,
			CreatedTS:  now - 18*86400,
			CanControl: true,
		},
		{
			ID:         fmt.Sprintf("a40d%02d5e2f9b", idx+1),
			Name:       "caddy-edge",
			Image:      "caddy:2-alpine",
			State:      "running",
			Status:     "Up 18 days",
			CPUPct:     math.Round((0.6+wave*0.5)*10) / 10,
			MemBytes:   uint64(86+idx*12) * 1024 * 1024,
			MemLimit:   limit,
			CreatedTS:  now - 18*86400,
			CanControl: true,
		},
	}
}

// DiskBreakdown returns realistic anonymized directory usage for `--demo`.
func DiskBreakdown() []protocol.DiskDirEntry {
	return []protocol.DiskDirEntry{
		{Path: "/var/lib/docker", Bytes: 18 * 1024 * 1024 * 1024},
		{Path: "/var/lib/postgresql", Bytes: 7 * 1024 * 1024 * 1024},
		{Path: "/usr", Bytes: 4 * 1024 * 1024 * 1024},
		{Path: "/var/log", Bytes: 580 * 1024 * 1024},
		{Path: "/opt", Bytes: 420 * 1024 * 1024},
	}
}

// Interconnect builds realistic demo interconnect snapshot for 1 or N nodes.
func Interconnect(metas []protocol.NodeMeta) protocol.InterconnectSnapshot {
	hubID, hubReg := "", ""
	if len(metas) > 0 {
		hubID = metas[0].ID
		hubReg = metas[0].Region
	}
	ic := protocol.InterconnectSnapshot{
		TS:           time.Now().Unix(),
		HubNodeID:    hubID,
		HubRegion:    hubReg,
		OCIAPIRegion: hubReg,
		CloudflareMs: 2.8,
		OCIAPIMs:     4.2,
		Peers:        []protocol.PeerLatency{},
	}
	demoRTTs := []float64{112.4, 118.6, 164.2, 121.8, 148.5, 134.0, 212.4, 54.2, 142.0}
	for i := 1; i < len(metas); i++ {
		base := 48.0 + float64(i)*14.0
		if i-1 < len(demoRTTs) {
			base = demoRTTs[i-1]
		}
		hist := make([]float64, 16)
		for k := range hist {
			hist[k] = math.Round((base+math.Sin(float64(k)/2.5)*1.8)*10) / 10
		}
		mode := "tcp"
		if i%2 == 0 {
			mode = "wss"
		}
		peer := protocol.PeerLatency{
			NodeID:    metas[i].ID,
			Region:    metas[i].Region,
			Address:   fmt.Sprintf("%s:443", metas[i].PublicIP),
			RTTMs:     base,
			Reachable: true,
			ProbeMode: mode,
			HistoryMs: hist,
		}
		ic.Peers = append(ic.Peers, peer)
		if i == 1 {
			ic.IDToSGMs = peer.RTTMs
			ic.SGReachable = true
			ic.HistorySGMs = peer.HistoryMs
		}
	}
	return ic
}
