package telemetry

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"oci-monitor-anything/internal/protocol"
)

type cpuTimes struct {
	total uint64
	idle  uint64
}

type managedUnit struct {
	Unit       string
	Name       string
	CanControl bool
	Explicit   bool
}

type Collector struct {
	nodeID string

	managedUnits         []managedUnit
	baseControllable     map[string]bool
	controllableUnits    map[string]bool
	autoDiscoverServices bool
	systemdDir           string

	mu            sync.Mutex
	prevTotal     *cpuTimes
	prevCores     map[string]cpuTimes
	prevNetTS     time.Time
	prevNetRx     uint64
	prevNetTx     uint64
	prevDiskTS    time.Time
	prevDiskRd    uint64
	prevDiskWr    uint64
	prevProcTS    time.Time
	prevProcCPU   map[int]uint64
	clkTck        float64
	uidCache      map[string]string
	dockerSock    string
	dockerClient  *http.Client
	prevDockerCPU map[string]dockerCPUSample
}

var defaultUnitList = []managedUnit{
	{Unit: "nginx.service", Name: "Nginx Web Server", CanControl: true},
	{Unit: "caddy.service", Name: "Caddy Web Server", CanControl: true},
	{Unit: "haproxy.service", Name: "HAProxy", CanControl: true},
	{Unit: "apache2.service", Name: "Apache HTTP Server", CanControl: true},
	{Unit: "docker.service", Name: "Docker Engine", CanControl: true},
	{Unit: "containerd.service", Name: "containerd", CanControl: false},
	{Unit: "postgresql.service", Name: "PostgreSQL", CanControl: true},
	{Unit: "mariadb.service", Name: "MariaDB", CanControl: true},
	{Unit: "mysql.service", Name: "MySQL", CanControl: true},
	{Unit: "redis-server.service", Name: "Redis", CanControl: true},
	{Unit: "fail2ban.service", Name: "Fail2Ban IPS", CanControl: true},
	{Unit: "tailscaled.service", Name: "Tailscale VPN", CanControl: true},
	{Unit: "cloudflared.service", Name: "Cloudflare Tunnel", CanControl: true},
	{Unit: "neveridle.service", Name: "OCI NeverIdle Guard", CanControl: true},
	{Unit: "oci-monitor-anything-hub.service", Name: "OCI-MonitorAnything Hub", CanControl: false},
	{Unit: "oci-monitor-anything-agent.service", Name: "OCI-MonitorAnything Agent", CanControl: false},
	{Unit: "unified-monitoring-agent.service", Name: "OCI Unified Agent", CanControl: false},
	{Unit: "ssh.service", Name: "OpenSSH Daemon", CanControl: false},
	{Unit: "sshd.service", Name: "OpenSSH Daemon", CanControl: false},
}

var validUnitRe = regexp.MustCompile(`^[a-zA-Z0-9@_.-]+$`)

func NewCollector(nodeID string) *Collector {
	units := make([]managedUnit, 0, len(defaultUnitList)+8)
	seen := make(map[string]bool)
	ctrl := make(map[string]bool)

	addUnit := func(u managedUnit) {
		if u.Unit == "" || !validUnitRe.MatchString(u.Unit) {
			return
		}
		if !strings.HasSuffix(u.Unit, ".service") {
			u.Unit += ".service"
		}
		if u.Name == "" {
			u.Name = strings.TrimSuffix(u.Unit, ".service")
		}
		if seen[u.Unit] {
			if u.CanControl {
				ctrl[u.Unit] = true
			}
			return
		}
		seen[u.Unit] = true
		units = append(units, u)
		if u.CanControl {
			ctrl[u.Unit] = true
		}
	}

	// Custom user units from WATCH_SERVICES="app.service:My App,worker.service:Worker:ro"
	if raw := strings.TrimSpace(os.Getenv("WATCH_SERVICES")); raw != "" {
		for _, item := range strings.Split(raw, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			parts := strings.Split(item, ":")
			unit := strings.TrimSpace(parts[0])
			name := ""
			canCtrl := true
			if len(parts) >= 2 && strings.TrimSpace(parts[1]) != "" {
				name = strings.TrimSpace(parts[1])
			}
			if len(parts) >= 3 && strings.EqualFold(strings.TrimSpace(parts[2]), "ro") {
				canCtrl = false
			}
			addUnit(managedUnit{Unit: unit, Name: name, CanControl: canCtrl, Explicit: true})
		}
	}

	for _, u := range defaultUnitList {
		addUnit(u)
	}

	baseCtrl := make(map[string]bool, len(ctrl))
	for k, v := range ctrl {
		baseCtrl[k] = v
	}

	return &Collector{
		nodeID:               nodeID,
		managedUnits:         units,
		baseControllable:     baseCtrl,
		controllableUnits:    ctrl,
		autoDiscoverServices: strings.TrimSpace(os.Getenv("AUTO_DISCOVER_SERVICES")) != "0",
		systemdDir:           "/etc/systemd/system",
		prevCores:            make(map[string]cpuTimes),
		prevProcCPU:          make(map[int]uint64),
		clkTck:               100.0,
		uidCache:             make(map[string]string),
	}
}

func (c *Collector) CollectMeta(agentVersion string) protocol.NodeMeta {
	hostname, _ := os.Hostname()
	meta := protocol.NodeMeta{
		ID:           c.nodeID,
		Name:         hostname,
		Arch:         runtime.GOARCH,
		CPUCores:     runtime.NumCPU(),
		AgentVersion: agentVersion,
	}

	// OS pretty name (prefer host-mounted os-release when running inside Docker)
	osReleasePath := "/etc/os-release"
	if _, err := os.Stat("/host/etc/os-release"); err == nil {
		osReleasePath = "/host/etc/os-release"
	}
	if data, err := os.ReadFile(osReleasePath); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				meta.OS = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
				break
			}
		}
	}
	// Kernel
	if out, err := exec.Command("uname", "-r").Output(); err == nil {
		meta.Kernel = strings.TrimSpace(string(out))
	}
	// CPU model
	meta.CPUModel = readCPUModel()

	// Memory & disk totals
	mem := readMemInfo()
	meta.RAMTotalBytes = mem.total
	meta.SwapTotalBytes = mem.swapTotal
	_, diskTotal := readDiskUsage("/")
	meta.DiskTotalBytes = diskTotal

	// OCI IMDSv2 metadata (region, instance OCID, compartment OCID, tenancy OCID, shape)
	imds := fetchIMDS()
	if imds.region != "" {
		meta.Region = imds.region
	}
	if imds.instanceID != "" {
		meta.InstanceOCID = imds.instanceID
	}
	if imds.compartmentID != "" {
		meta.CompartmentOCID = imds.compartmentID
	}
	if imds.tenantID != "" {
		meta.TenancyOCID = imds.tenantID
	}
	if imds.shape != "" {
		meta.Shape = imds.shape
	}
	if meta.TenancyOCID == "" {
		if tid := strings.TrimSpace(os.Getenv("OCI_TENANCY_ID")); tid != "" {
			meta.TenancyOCID = tid
		} else if tf := strings.TrimSpace(os.Getenv("OCI_TENANCY_FILE")); tf != "" {
			if b, err := os.ReadFile(tf); err == nil {
				meta.TenancyOCID = strings.TrimSpace(string(b))
			}
		}
	}
	if ip := os.Getenv("NODE_PUBLIC_IP"); ip != "" {
		meta.PublicIP = strings.TrimSpace(ip)
	} else {
		meta.PublicIP = detectPublicIP()
	}
	return meta
}

type imdsInfo struct {
	region        string
	instanceID    string
	compartmentID string
	tenantID      string
	shape         string
}

func fetchIMDS() imdsInfo {
	var out imdsInfo
	client := &http.Client{Timeout: 2 * time.Second}
	get := func(path string) string {
		req, err := http.NewRequest("GET", "http://169.254.169.254/opc/v2/instance/"+path, nil)
		if err != nil {
			return ""
		}
		req.Header.Set("Authorization", "Bearer Oracle")
		resp, err := client.Do(req)
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return ""
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return strings.TrimSpace(string(b))
	}
	out.region = get("canonicalRegionName")
	out.instanceID = get("id")
	out.compartmentID = get("compartmentId")
	out.tenantID = get("tenantId")
	out.shape = get("shape")
	return out
}

func detectPublicIP() string {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("https://api.ipify.org")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	return strings.TrimSpace(string(b))
}

func readCPUModel() string {
	if out, err := exec.Command("lscpu").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "Model name:") {
				return strings.TrimSpace(strings.TrimPrefix(line, "Model name:"))
			}
		}
	}
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "model name") || strings.HasPrefix(line, "Hardware") {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) == 2 {
					return strings.TrimSpace(parts[1])
				}
			}
		}
	}
	return "ARM64 Neoverse-N1"
}

type memStats struct {
	total     uint64
	avail     uint64
	used      uint64
	pct       float64
	swapTotal uint64
	swapUsed  uint64
}

func readMemInfo() memStats {
	var m memStats
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return m
	}
	defer f.Close()
	kv := make(map[string]uint64)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 {
			k := strings.TrimSuffix(fields[0], ":")
			v, _ := strconv.ParseUint(fields[1], 10, 64)
			kv[k] = v * 1024
		}
	}
	m.total = kv["MemTotal"]
	m.avail = kv["MemAvailable"]
	if m.avail == 0 {
		m.avail = kv["MemFree"] + kv["Buffers"] + kv["Cached"]
	}
	if m.total > m.avail {
		m.used = m.total - m.avail
	}
	if m.total > 0 {
		m.pct = float64(m.used) * 100.0 / float64(m.total)
	}
	m.swapTotal = kv["SwapTotal"]
	if m.swapTotal > kv["SwapFree"] {
		m.swapUsed = m.swapTotal - kv["SwapFree"]
	}
	return m
}

func readDiskUsage(path string) (used, total uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0
	}
	total = st.Blocks * uint64(st.Bsize)
	avail := st.Bavail * uint64(st.Bsize)
	free := st.Bfree * uint64(st.Bsize)
	if total > free {
		used = total - free
	}
	_ = avail
	return used, total
}

func readProcStat() (cpuTimes, map[string]cpuTimes) {
	var total cpuTimes
	cores := make(map[string]cpuTimes)
	f, err := os.Open("/proc/stat")
	if err != nil {
		return total, cores
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "cpu") {
			break
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		var sum, idle uint64
		for i := 1; i < len(fields); i++ {
			v, _ := strconv.ParseUint(fields[i], 10, 64)
			sum += v
			if i == 4 || i == 5 { // idle + iowait
				idle += v
			}
		}
		ct := cpuTimes{total: sum, idle: idle}
		if fields[0] == "cpu" {
			total = ct
		} else {
			cores[fields[0]] = ct
		}
	}
	return total, cores
}

func calcCPUPct(prev, cur cpuTimes) float64 {
	if cur.total <= prev.total {
		return 0
	}
	dt := float64(cur.total - prev.total)
	di := float64(0)
	if cur.idle >= prev.idle {
		di = float64(cur.idle - prev.idle)
	}
	pct := (dt - di) * 100.0 / dt
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct
}

func readNetBytes() (rx, tx uint64) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		idx := strings.Index(line, ":")
		if idx <= 0 {
			continue
		}
		iface := strings.TrimSpace(line[:idx])
		if iface == "lo" || strings.HasPrefix(iface, "docker") || strings.HasPrefix(iface, "veth") || strings.HasPrefix(iface, "br-") {
			continue
		}
		fields := strings.Fields(line[idx+1:])
		if len(fields) >= 9 {
			r, _ := strconv.ParseUint(fields[0], 10, 64)
			t, _ := strconv.ParseUint(fields[8], 10, 64)
			rx += r
			tx += t
		}
	}
	return rx, tx
}

var wholeDiskRe = regexp.MustCompile(`^(sd[a-z]+|vd[a-z]+|xvd[a-z]+|nvme[0-9]+n[0-9]+)$`)

func readDiskIOBytes() (rd, wr uint64) {
	f, err := os.Open("/proc/diskstats")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 {
			continue
		}
		dev := fields[2]
		if !wholeDiskRe.MatchString(dev) {
			continue
		}
		sectorsRead, _ := strconv.ParseUint(fields[5], 10, 64)
		sectorsWritten, _ := strconv.ParseUint(fields[9], 10, 64)
		rd += sectorsRead * 512
		wr += sectorsWritten * 512
	}
	return rd, wr
}

func countTCPSockets() (estab, listen int) {
	for _, p := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		first := true
		for sc.Scan() {
			if first {
				first = false
				continue
			}
			fields := strings.Fields(sc.Text())
			if len(fields) >= 4 {
				switch fields[3] {
				case "01":
					estab++
				case "0A":
					listen++
				}
			}
		}
		f.Close()
	}
	return estab, listen
}

func readLoadAvg() (l1, l5, l15 float64, running, total int) {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return
	}
	fields := strings.Fields(string(b))
	if len(fields) >= 4 {
		l1, _ = strconv.ParseFloat(fields[0], 64)
		l5, _ = strconv.ParseFloat(fields[1], 64)
		l15, _ = strconv.ParseFloat(fields[2], 64)
		parts := strings.Split(fields[3], "/")
		if len(parts) == 2 {
			running, _ = strconv.Atoi(parts[0])
			total, _ = strconv.Atoi(parts[1])
		}
	}
	return
}

func readUptime() int64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) >= 1 {
		f, _ := strconv.ParseFloat(fields[0], 64)
		return int64(f)
	}
	return 0
}

func (c *Collector) CollectMetric() protocol.MetricSample {
	now := time.Now()
	curTotal, curCores := readProcStat()
	mem := readMemInfo()
	diskUsed, diskTotal := readDiskUsage("/")
	netRx, netTx := readNetBytes()
	diskRd, diskWr := readDiskIOBytes()
	estab, listen := countTCPSockets()
	l1, l5, l15, pRun, pTot := readLoadAvg()
	uptime := readUptime()

	c.mu.Lock()
	defer c.mu.Unlock()

	var cpuPct float64
	if c.prevTotal != nil {
		cpuPct = calcCPUPct(*c.prevTotal, curTotal)
	}
	c.prevTotal = &curTotal

	coreNames := make([]string, 0, len(curCores))
	for k := range curCores {
		coreNames = append(coreNames, k)
	}
	sort.Slice(coreNames, func(i, j int) bool {
		ni, _ := strconv.Atoi(strings.TrimPrefix(coreNames[i], "cpu"))
		nj, _ := strconv.Atoi(strings.TrimPrefix(coreNames[j], "cpu"))
		return ni < nj
	})
	coresPct := make([]float64, 0, len(coreNames))
	for _, k := range coreNames {
		if prev, ok := c.prevCores[k]; ok {
			coresPct = append(coresPct, round1(calcCPUPct(prev, curCores[k])))
		} else {
			coresPct = append(coresPct, 0)
		}
		c.prevCores[k] = curCores[k]
	}

	var netRxBPS, netTxBPS float64
	if !c.prevNetTS.IsZero() {
		dt := now.Sub(c.prevNetTS).Seconds()
		if dt > 0.2 {
			if netRx >= c.prevNetRx {
				netRxBPS = float64(netRx-c.prevNetRx) / dt
			}
			if netTx >= c.prevNetTx {
				netTxBPS = float64(netTx-c.prevNetTx) / dt
			}
		}
	}
	c.prevNetTS = now
	c.prevNetRx = netRx
	c.prevNetTx = netTx

	var diskRdBPS, diskWrBPS float64
	if !c.prevDiskTS.IsZero() {
		dt := now.Sub(c.prevDiskTS).Seconds()
		if dt > 0.2 {
			if diskRd >= c.prevDiskRd {
				diskRdBPS = float64(diskRd-c.prevDiskRd) / dt
			}
			if diskWr >= c.prevDiskWr {
				diskWrBPS = float64(diskWr-c.prevDiskWr) / dt
			}
		}
	}
	c.prevDiskTS = now
	c.prevDiskRd = diskRd
	c.prevDiskWr = diskWr

	var diskPct float64
	if diskTotal > 0 {
		diskPct = float64(diskUsed) * 100.0 / float64(diskTotal)
	}

	return protocol.MetricSample{
		NodeID:       c.nodeID,
		TS:           now.Unix(),
		CPUPct:       round1(cpuPct),
		CPUCoresPct:  coresPct,
		Load1:        round2(l1),
		Load5:        round2(l5),
		Load15:       round2(l15),
		RAMUsed:      mem.used,
		RAMAvail:     mem.avail,
		RAMTotal:     mem.total,
		RAMPct:       round1(mem.pct),
		SwapUsed:     mem.swapUsed,
		SwapTotal:    mem.swapTotal,
		DiskUsed:     diskUsed,
		DiskTotal:    diskTotal,
		DiskUsedPct:  round1(diskPct),
		DiskReadBPS:  round1(diskRdBPS),
		DiskWriteBPS: round1(diskWrBPS),
		NetRxBPS:     round1(netRxBPS),
		NetTxBPS:     round1(netTxBPS),
		TCPEstab:     estab,
		TCPListen:    listen,
		UptimeSec:    uptime,
		ProcsTotal:   pTot,
		ProcsRunning: pRun,
	}
}

func (c *Collector) lookupUser(uid string) string {
	if u, ok := c.uidCache[uid]; ok {
		return u
	}
	if usr, err := user.LookupId(uid); err == nil {
		c.uidCache[uid] = usr.Username
		return usr.Username
	}
	return uid
}

func (c *Collector) CollectTopProcesses(limit int, ramTotal uint64) []protocol.ProcessInfo {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	now := time.Now()
	c.mu.Lock()
	dtSec := now.Sub(c.prevProcTS).Seconds()
	hasPrev := !c.prevProcTS.IsZero() && dtSec > 0.2
	nextCPU := make(map[int]uint64, len(entries))
	numCPU := float64(runtime.NumCPU())

	procs := make([]protocol.ProcessInfo, 0, 64)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		statBytes, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			continue
		}
		s := string(statBytes)
		lp := strings.IndexByte(s, '(')
		rp := strings.LastIndexByte(s, ')')
		if lp < 0 || rp <= lp || rp+2 >= len(s) {
			continue
		}
		comm := s[lp+1 : rp]
		rest := strings.Fields(s[rp+2:])
		if len(rest) < 22 {
			continue
		}
		state := rest[0]
		utime, _ := strconv.ParseUint(rest[11], 10, 64)
		stime, _ := strconv.ParseUint(rest[12], 10, 64)
		rssPages, _ := strconv.ParseUint(rest[21], 10, 64)
		rssBytes := rssPages * uint64(os.Getpagesize())
		totalTicks := utime + stime
		nextCPU[pid] = totalTicks

		var cpuPct float64
		if hasPrev {
			if prevTicks, ok := c.prevProcCPU[pid]; ok && totalTicks >= prevTicks {
				cpuPct = (float64(totalTicks-prevTicks) / c.clkTck) / dtSec * 100.0
				if cpuPct > numCPU*100.0 {
					cpuPct = numCPU * 100.0
				}
			}
		}

		var memPct float64
		if ramTotal > 0 {
			memPct = float64(rssBytes) * 100.0 / float64(ramTotal)
		}

		// Skip idle kernel threads with 0 RSS and 0 CPU
		if rssBytes == 0 && cpuPct < 0.05 {
			continue
		}

		procs = append(procs, protocol.ProcessInfo{
			PID:      pid,
			Name:     comm,
			CPUPct:   round1(cpuPct),
			MemPct:   round1(memPct),
			RSSBytes: rssBytes,
			State:    state,
		})
	}
	c.prevProcTS = now
	c.prevProcCPU = nextCPU
	c.mu.Unlock()

	sort.Slice(procs, func(i, j int) bool {
		if procs[i].CPUPct != procs[j].CPUPct {
			return procs[i].CPUPct > procs[j].CPUPct
		}
		return procs[i].RSSBytes > procs[j].RSSBytes
	})
	if len(procs) > limit {
		procs = procs[:limit]
	}

	// Enrich top processes with User and systemd unit
	c.mu.Lock()
	for i := range procs {
		pid := procs[i].PID
		if st, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid)); err == nil {
			for _, line := range strings.Split(string(st), "\n") {
				if strings.HasPrefix(line, "Uid:") {
					f := strings.Fields(line)
					if len(f) >= 2 {
						procs[i].User = c.lookupUser(f[1])
					}
					break
				}
			}
		}
		if cg, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid)); err == nil {
			procs[i].Unit = parseCgroupUnit(string(cg))
		}
	}
	c.mu.Unlock()
	return procs
}

func parseCgroupUnit(cg string) string {
	for _, line := range strings.Split(cg, "\n") {
		if idx := strings.LastIndex(line, "/"); idx >= 0 {
			part := strings.TrimSpace(line[idx+1:])
			if strings.HasSuffix(part, ".service") {
				return part
			}
		}
	}
	return ""
}

var autoDiscoverSkipPrefixes = []string{
	"snap.",
	"systemd-",
	"dbus-",
	"cloud-init",
	"apt-",
	"dpkg-",
	"unattended-upgrades",
	"motd",
	"getty",
	"serial-getty",
	"user@",
}

// discoverCustomSystemdUnits scans /etc/systemd/system for regular .service files
// (skipping symlinks/aliases, masked /dev/null links, template @ units, and OS noise).
func discoverCustomSystemdUnits(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".service") || strings.Contains(name, "@") {
			continue
		}
		if !validUnitRe.MatchString(name) {
			continue
		}
		low := strings.ToLower(name)
		skip := false
		for _, p := range autoDiscoverSkipPrefixes {
			if strings.HasPrefix(low, p) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (c *Collector) CollectServices(ctx context.Context) []protocol.ServiceInfo {
	args := []string{
		"show",
		"--property=Id,LoadState,UnitFileState,ActiveState,SubState,Type,MemoryCurrent,MainPID,ActiveEnterTimestamp",
	}
	type unitMeta struct {
		name       string
		ctrl       bool
		explicit   bool
		autoCustom bool
	}
	metaMap := make(map[string]unitMeta, len(c.managedUnits)+12)
	for _, u := range c.managedUnits {
		args = append(args, u.Unit)
		metaMap[u.Unit] = unitMeta{name: u.Name, ctrl: u.CanControl, explicit: u.Explicit}
	}
	if c.autoDiscoverServices && c.systemdDir != "" {
		for _, unit := range discoverCustomSystemdUnits(c.systemdDir) {
			if _, exists := metaMap[unit]; exists {
				continue
			}
			args = append(args, unit)
			metaMap[unit] = unitMeta{
				name:       strings.TrimSuffix(unit, ".service"),
				ctrl:       !strings.HasPrefix(unit, "oci-monitor-anything-"),
				autoCustom: true,
			}
		}
	}

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "systemctl", args...).Output()
	if err != nil {
		return nil
	}

	blocks := strings.Split(strings.TrimSpace(string(out)), "\n\n")
	now := time.Now()
	svcs := make([]protocol.ServiceInfo, 0, len(blocks))
	nextCtrl := make(map[string]bool, len(c.baseControllable)+8)
	for k, v := range c.baseControllable {
		nextCtrl[k] = v
	}

	for _, block := range blocks {
		kv := make(map[string]string)
		for _, line := range strings.Split(block, "\n") {
			if idx := strings.IndexByte(line, '='); idx > 0 {
				kv[line[:idx]] = line[idx+1:]
			}
		}
		unit := kv["Id"]
		if unit == "" || kv["LoadState"] == "not-found" {
			continue
		}
		meta := metaMap[unit]
		// Skip auto-discovered oneshot timers/scripts (e.g. backup/reset jobs)
		if meta.autoCustom && kv["Type"] == "oneshot" {
			continue
		}
		// Skip auto-discovered units that are installed but disabled & inactive (avoid false-positive alerts)
		if !meta.explicit && kv["ActiveState"] == "inactive" && kv["UnitFileState"] != "enabled" {
			continue
		}
		info := protocol.ServiceInfo{
			Unit:        unit,
			DisplayName: unit,
			LoadState:   kv["LoadState"],
			ActiveState: kv["ActiveState"],
			SubState:    kv["SubState"],
		}
		if meta.name != "" {
			info.DisplayName = meta.name
			info.CanControl = meta.ctrl
		}
		if info.CanControl {
			nextCtrl[unit] = true
		}
		if memStr := kv["MemoryCurrent"]; memStr != "" && memStr != "[not set]" && memStr != "infinity" {
			if v, err := strconv.ParseUint(memStr, 10, 64); err == nil && v < (1<<50) {
				info.MemoryBytes = v
			}
		}
		if pidStr := kv["MainPID"]; pidStr != "" {
			info.MainPID, _ = strconv.Atoi(pidStr)
		}
		if tsStr := kv["ActiveEnterTimestamp"]; tsStr != "" && info.ActiveState == "active" {
			if t, err := parseSystemdTime(tsStr); err == nil {
				diff := int64(now.Sub(t).Seconds())
				if diff > 0 {
					info.UptimeSec = diff
				}
			}
		}
		svcs = append(svcs, info)
	}

	c.mu.Lock()
	c.controllableUnits = nextCtrl
	c.mu.Unlock()
	return svcs
}

func parseSystemdTime(s string) (time.Time, error) {
	// Example: Sat 2026-12-12 10:15:23 WIB or UTC
	layouts := []string{
		"Mon 2006-01-02 15:04:05 MST",
		"2006-01-02 15:04:05 MST",
		"Mon 2006-01-02 15:04:05 -0700",
	}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unparsed")
}

func (c *Collector) CollectSecurity(ctx context.Context) protocol.SecuritySnapshot {
	snap := protocol.SecuritySnapshot{
		TS:             time.Now().Unix(),
		ActiveSSH:      []protocol.SSHSession{},
		ListeningPorts: []protocol.PortInfo{},
		Fail2BanStatus: "not-installed",
	}

	// Active SSH sessions: 3-tier detection (w -h [systemd-logind/utmp] -> who -> ss sshd-session [works in Docker & Ubuntu 24.04+])
	snap.ActiveSSH = collectActiveSSHSessions(ctx)

	// Listening ports via `ss -tulnpH`
	cctx2, cancel2 := context.WithTimeout(ctx, 3*time.Second)
	if out, err := exec.CommandContext(cctx2, "ss", "-tulnpH").Output(); err == nil {
		seen := make(map[string]bool)
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 5 {
				continue
			}
			proto := fields[0]
			local := fields[4]
			idx := strings.LastIndex(local, ":")
			addr, port := local, ""
			if idx >= 0 {
				addr = local[:idx]
				port = local[idx+1:]
			}
			proc := ""
			if len(fields) >= 7 {
				raw := strings.Join(fields[6:], " ")
				if m := regexp.MustCompile(`"([^"]+)"`).FindStringSubmatch(raw); len(m) == 2 {
					proc = m[1]
				}
			}
			key := proto + "|" + addr + "|" + port
			if seen[key] {
				continue
			}
			seen[key] = true
			snap.ListeningPorts = append(snap.ListeningPorts, protocol.PortInfo{
				Proto:   proto,
				Address: addr,
				Port:    port,
				Process: proc,
			})
		}
	}
	cancel2()

	// Failed SSH logins in last 24h
	cctx3, cancel3 := context.WithTimeout(ctx, 4*time.Second)
	if out, err := exec.CommandContext(cctx3, "journalctl", "-u", "ssh", "-u", "sshd", "--since", "24 hours ago", "--no-pager", "-q").Output(); err == nil {
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			l := sc.Text()
			if strings.Contains(l, "Failed password") || strings.Contains(l, "Invalid user") || strings.Contains(l, "authentication failure") {
				snap.FailedSSH24h++
			}
		}
	}
	cancel3()

	// Fail2Ban status
	if _, err := exec.LookPath("fail2ban-client"); err == nil {
		cctx4, cancel4 := context.WithTimeout(ctx, 3*time.Second)
		if out, err := exec.CommandContext(cctx4, "fail2ban-client", "status").Output(); err == nil {
			snap.Fail2BanStatus = "active"
			// Try sshd jail banned count
			for _, line := range strings.Split(string(out), "\n") {
				if strings.Contains(line, "Jail list:") {
					parts := strings.SplitN(line, ":", 2)
					if len(parts) == 2 {
						jails := strings.Split(strings.TrimSpace(parts[1]), ",")
						for _, j := range jails {
							j = strings.TrimSpace(j)
							if j == "" {
								continue
							}
							if jout, err := exec.CommandContext(cctx4, "fail2ban-client", "status", j).Output(); err == nil {
								for _, jl := range strings.Split(string(jout), "\n") {
									if strings.Contains(jl, "Currently banned:") {
										jp := strings.SplitN(jl, ":", 2)
										if len(jp) == 2 {
											n, _ := strconv.Atoi(strings.TrimSpace(jp[1]))
											snap.Fail2BanBanned += n
										}
									}
								}
							}
						}
					}
				}
			}
		} else {
			snap.Fail2BanStatus = "inactive"
		}
		cancel4()
	}

	if _, err := os.Stat("/var/run/reboot-required"); err == nil {
		snap.RebootRequired = true
	}
	return snap
}

func (c *Collector) GetUnitLogs(ctx context.Context, req protocol.RPCLogsRequest) (protocol.RPCLogsResponse, error) {
	unit := strings.TrimSpace(req.Unit)
	if unit == "" || !validUnitRe.MatchString(unit) {
		return protocol.RPCLogsResponse{}, fmt.Errorf("invalid unit name")
	}
	lines := req.Lines
	if lines <= 0 {
		lines = 100
	}
	if lines > 400 {
		lines = 400
	}
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	out, err := exec.CommandContext(cctx, "journalctl", "-u", unit, "-n", strconv.Itoa(lines), "--no-pager", "--output=short-iso").CombinedOutput()
	if err != nil && len(out) == 0 {
		return protocol.RPCLogsResponse{}, fmt.Errorf("journalctl failed: %v", err)
	}
	rawLines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	search := strings.ToLower(strings.TrimSpace(req.Search))
	filtered := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		if l == "" {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(l), search) {
			continue
		}
		filtered = append(filtered, l)
	}
	return protocol.RPCLogsResponse{Unit: unit, Lines: filtered}, nil
}

func (c *Collector) ControlService(ctx context.Context, req protocol.RPCServiceActionRequest) (protocol.RPCServiceActionResponse, error) {
	unit := strings.TrimSpace(req.Unit)
	action := strings.TrimSpace(req.Action)
	c.mu.Lock()
	allowed := c.controllableUnits[unit]
	c.mu.Unlock()
	if !allowed {
		return protocol.RPCServiceActionResponse{}, fmt.Errorf("service %q is not in controllable allowlist", unit)
	}
	if action != "restart" && action != "reload" {
		return protocol.RPCServiceActionResponse{}, fmt.Errorf("unsupported action %q", action)
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "systemctl", action, unit).CombinedOutput()
	res := protocol.RPCServiceActionResponse{
		Unit:   unit,
		Action: action,
		OK:     err == nil,
		Output: strings.TrimSpace(string(out)),
	}
	svcs := c.CollectServices(ctx)
	for i := range svcs {
		if svcs[i].Unit == unit {
			res.Service = &svcs[i]
			break
		}
	}
	if err != nil {
		return res, fmt.Errorf("systemctl %s %s failed: %v %s", action, unit, err, res.Output)
	}
	return res, nil
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10.0
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100.0
}

func (c *Collector) DiskBreakdown(ctx context.Context) (protocol.RPCDiskBreakdownResponse, error) {
	targets := []string{"/root", "/usr", "/opt", "/var/lib", "/var/cache", "/var/log", "/home", "/etc", "/tmp", "/snap"}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		dirs = make([]protocol.DiskDirEntry, 0, len(targets))
	)
	for _, p := range targets {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		wg.Add(1)
		go func(dirPath string) {
			defer wg.Done()
			out, _ := exec.CommandContext(cctx, "du", "-skx", dirPath).Output()
			f := strings.Fields(strings.TrimSpace(string(out)))
			if len(f) < 1 {
				return
			}
			kb, err := strconv.ParseUint(f[0], 10, 64)
			if err != nil {
				return
			}
			mu.Lock()
			dirs = append(dirs, protocol.DiskDirEntry{Path: dirPath, Bytes: kb * 1024})
			mu.Unlock()
		}(p)
	}
	wg.Wait()

	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Bytes > dirs[j].Bytes })
	return protocol.RPCDiskBreakdownResponse{
		NodeID: c.nodeID,
		TS:     time.Now().Unix(),
		Dirs:   dirs,
	}, nil
}

func (c *Collector) NginxTestAndReload(ctx context.Context) protocol.RPCRunbookResponse {
	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	testOut, err := exec.CommandContext(cctx, "nginx", "-t").CombinedOutput()
	if err != nil {
		return protocol.RPCRunbookResponse{
			OK:     false,
			Action: "nginx_reload",
			Output: strings.TrimSpace(string(testOut)),
		}
	}
	relOut, err := exec.CommandContext(cctx, "systemctl", "reload", "nginx").CombinedOutput()
	if err != nil {
		return protocol.RPCRunbookResponse{
			OK:     false,
			Action: "nginx_reload",
			Output: strings.TrimSpace(string(relOut)),
		}
	}
	return protocol.RPCRunbookResponse{
		OK:     true,
		Action: "nginx_reload",
		Output: "nginx -t OK & nginx reloaded cleanly",
	}
}

var (
	journalFreedRe = regexp.MustCompile(`(?i)freed\s+([0-9]+(?:\.[0-9]+)?)\s*([KMGT]?B?)`)
	journalUsageRe = regexp.MustCompile(`(?i)take up\s+([0-9]+(?:\.[0-9]+)?\s*[KMGT]?B?)`)
)

func parseByteUnit(numStr, unit string) float64 {
	v, err := strconv.ParseFloat(numStr, 64)
	if err != nil || v <= 0 {
		return 0
	}
	switch strings.ToUpper(strings.TrimSpace(unit)) {
	case "K", "KB":
		return v * 1024
	case "M", "MB":
		return v * 1024 * 1024
	case "G", "GB":
		return v * 1024 * 1024 * 1024
	case "T", "TB":
		return v * 1024 * 1024 * 1024 * 1024
	default:
		return v
	}
}

func fmtShortBytes(b float64) string {
	switch {
	case b >= 1024*1024*1024:
		return fmt.Sprintf("%.1fG", b/(1024*1024*1024))
	case b >= 1024*1024:
		return fmt.Sprintf("%.1fM", b/(1024*1024))
	case b >= 1024:
		return fmt.Sprintf("%.1fK", b/1024)
	default:
		return fmt.Sprintf("%.0fB", b)
	}
}

func summarizeJournalVacuum(vacuumOut, diskUsageOut string) string {
	var totalFreed float64
	for _, m := range journalFreedRe.FindAllStringSubmatch(vacuumOut, -1) {
		if len(m) >= 3 {
			totalFreed += parseByteUnit(m[1], m[2])
		}
	}
	curSize := ""
	if m := journalUsageRe.FindStringSubmatch(diskUsageOut); len(m) >= 2 {
		curSize = strings.ReplaceAll(strings.TrimSpace(m[1]), " ", "")
	}
	if totalFreed > 0 {
		if curSize != "" {
			return fmt.Sprintf("Freed %s of archived journals (current size: %s)", fmtShortBytes(totalFreed), curSize)
		}
		return fmt.Sprintf("Freed %s of archived journals", fmtShortBytes(totalFreed))
	}
	if curSize != "" {
		return fmt.Sprintf("Already under 200M limit (current size: %s, freed 0B)", curSize)
	}
	return "Already under 200M limit (freed 0B)"
}

func (c *Collector) JournalVacuum(ctx context.Context) protocol.RPCRunbookResponse {
	// Rotate active journal first (best-effort) so oversized active files can be archived and trimmed.
	rctx, rcancel := context.WithTimeout(ctx, 5*time.Second)
	_ = exec.CommandContext(rctx, "journalctl", "--rotate").Run()
	rcancel()

	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "journalctl", "--vacuum-size=200M").CombinedOutput()
	raw := strings.TrimSpace(string(out))
	if err != nil {
		return protocol.RPCRunbookResponse{
			OK:     false,
			Action: "journal_vacuum",
			Output: raw,
		}
	}
	uctx, ucancel := context.WithTimeout(ctx, 5*time.Second)
	usageOut, _ := exec.CommandContext(uctx, "journalctl", "--disk-usage").CombinedOutput()
	ucancel()

	return protocol.RPCRunbookResponse{
		OK:     true,
		Action: "journal_vacuum",
		Output: summarizeJournalVacuum(raw, string(usageOut)),
	}
}
