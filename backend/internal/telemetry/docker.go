package telemetry

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"oci-monitor-anything/internal/protocol"
)

type dockerCPUSample struct {
	totalUsage  uint64
	systemUsage uint64
}

var validContainerRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

func (c *Collector) resolveDockerSock() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dockerSock != "" {
		return c.dockerSock
	}
	if dh := strings.TrimSpace(os.Getenv("DOCKER_HOST")); strings.HasPrefix(dh, "unix://") {
		c.dockerSock = strings.TrimPrefix(dh, "unix://")
	} else {
		c.dockerSock = "/var/run/docker.sock"
	}
	return c.dockerSock
}

// SetDockerSocketPath overrides the Docker Unix socket path (useful in tests).
func (c *Collector) SetDockerSocketPath(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dockerSock = path
	c.dockerClient = nil
}

func (c *Collector) getDockerClient() (*http.Client, string, bool) {
	sock := c.resolveDockerSock()
	info, err := os.Stat(sock)
	if err != nil || (info.Mode()&os.ModeSocket == 0) {
		return nil, "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dockerClient == nil {
		dialer := &net.Dialer{Timeout: 3 * time.Second}
		tr := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "unix", sock)
			},
			MaxIdleConns:    8,
			IdleConnTimeout: 30 * time.Second,
		}
		c.dockerClient = &http.Client{Transport: tr}
	}
	if c.prevDockerCPU == nil {
		c.prevDockerCPU = make(map[string]dockerCPUSample)
	}
	return c.dockerClient, sock, true
}

type dockerListEntry struct {
	ID      string   `json:"Id"`
	Names   []string `json:"Names"`
	Image   string   `json:"Image"`
	Created int64    `json:"Created"`
	State   string   `json:"State"`
	Status  string   `json:"Status"`
}

type dockerStatsPayload struct {
	CPUStats struct {
		CPUUsage struct {
			TotalUsage  uint64   `json:"total_usage"`
			PercpuUsage []uint64 `json:"percpu_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
		OnlineCPUs     uint32 `json:"online_cpus"`
	} `json:"cpu_stats"`
	PreCPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
	} `json:"precpu_stats"`
	MemoryStats struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
}

func parseDockerHealth(status string) string {
	low := strings.ToLower(status)
	switch {
	case strings.Contains(low, "(unhealthy)"):
		return "unhealthy"
	case strings.Contains(low, "(healthy)"):
		return "healthy"
	case strings.Contains(low, "(health: starting)"):
		return "starting"
	default:
		return ""
	}
}

func isSelfContainer(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return strings.HasPrefix(low, "oci-monitor-anything") || strings.HasPrefix(low, "oci-ma-")
}

// CollectContainers discovers Docker containers via /var/run/docker.sock using pure stdlib HTTP.
// Returns nil immediately with zero overhead when Docker is not installed or socket is unavailable.
func (c *Collector) CollectContainers(ctx context.Context) []protocol.ContainerInfo {
	client, _, ok := c.getDockerClient()
	if !ok {
		return nil
	}
	listCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(listCtx, http.MethodGet, "http://docker/containers/json?all=1", nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var entries []dockerListEntry
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&entries); err != nil {
		return nil
	}

	out := make([]protocol.ContainerInfo, len(entries))
	activeIDs := make(map[string]bool, len(entries))
	for i, e := range entries {
		shortID := e.ID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		name := shortID
		if len(e.Names) > 0 {
			name = strings.TrimPrefix(e.Names[0], "/")
		}
		out[i] = protocol.ContainerInfo{
			ID:         shortID,
			Name:       name,
			Image:      e.Image,
			State:      strings.ToLower(strings.TrimSpace(e.State)),
			Status:     e.Status,
			Health:     parseDockerHealth(e.Status),
			CreatedTS:  e.Created,
			CanControl: !isSelfContainer(name),
		}
		activeIDs[shortID] = true
	}

	// Fetch live CPU/RAM stats concurrently for running containers using fast one-shot=true
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i := range out {
		if out[i].State != "running" {
			continue
		}
		wg.Add(1)
		go func(idx int, fullID, shortID string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			cpuPct, memBytes, memLimit := c.fetchContainerStats(ctx, client, fullID, shortID)
			out[idx].CPUPct = cpuPct
			out[idx].MemBytes = memBytes
			out[idx].MemLimit = memLimit
		}(i, entries[i].ID, out[i].ID)
	}
	wg.Wait()

	// Prune stale CPU cache entries for removed containers
	c.mu.Lock()
	for id := range c.prevDockerCPU {
		if !activeIDs[id] {
			delete(c.prevDockerCPU, id)
		}
	}
	c.mu.Unlock()

	sort.Slice(out, func(i, j int) bool {
		ri := out[i].State == "running"
		rj := out[j].State == "running"
		if ri != rj {
			return ri
		}
		if out[i].MemBytes != out[j].MemBytes {
			return out[i].MemBytes > out[j].MemBytes
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (c *Collector) fetchContainerStats(ctx context.Context, client *http.Client, fullID, shortID string) (float64, uint64, uint64) {
	stCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	u := fmt.Sprintf("http://docker/containers/%s/stats?stream=false&one-shot=true", url.PathEscape(fullID))
	req, err := http.NewRequestWithContext(stCtx, http.MethodGet, u, nil)
	if err != nil {
		return 0, 0, 0
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, 0, 0
	}

	var st dockerStatsPayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&st); err != nil {
		return 0, 0, 0
	}

	// Memory: official docker stats formula subtracts inactive_file (cgroup v2) or cache (cgroup v1)
	mem := st.MemoryStats.Usage
	if st.MemoryStats.Stats != nil {
		if v, ok := st.MemoryStats.Stats["inactive_file"]; ok && v < mem {
			mem -= v
		} else if v, ok := st.MemoryStats.Stats["cache"]; ok && v < mem {
			mem -= v
		}
	}

	// CPU%: prefer agent-side delta across ticks (works instantaneously with one-shot=true), fallback to precpu_stats
	curTotal := st.CPUStats.CPUUsage.TotalUsage
	curSys := st.CPUStats.SystemCPUUsage
	var prevTotal, prevSys uint64

	c.mu.Lock()
	if prev, ok := c.prevDockerCPU[shortID]; ok && curTotal >= prev.totalUsage && curSys > prev.systemUsage {
		prevTotal = prev.totalUsage
		prevSys = prev.systemUsage
	} else if st.PreCPUStats.SystemCPUUsage > 0 && curTotal >= st.PreCPUStats.CPUUsage.TotalUsage && curSys > st.PreCPUStats.SystemCPUUsage {
		prevTotal = st.PreCPUStats.CPUUsage.TotalUsage
		prevSys = st.PreCPUStats.SystemCPUUsage
	}
	c.prevDockerCPU[shortID] = dockerCPUSample{totalUsage: curTotal, systemUsage: curSys}
	c.mu.Unlock()

	cpuPct := 0.0
	if prevSys > 0 && curSys > prevSys && curTotal >= prevTotal {
		cpuDelta := float64(curTotal - prevTotal)
		sysDelta := float64(curSys - prevSys)
		cpus := float64(st.CPUStats.OnlineCPUs)
		if cpus == 0 {
			cpus = float64(len(st.CPUStats.CPUUsage.PercpuUsage))
		}
		if cpus == 0 {
			cpus = 1
		}
		cpuPct = (cpuDelta / sysDelta) * cpus * 100.0
		if math.IsNaN(cpuPct) || math.IsInf(cpuPct, 0) || cpuPct < 0 {
			cpuPct = 0
		}
		cpuPct = math.Round(cpuPct*10) / 10
	}
	return cpuPct, mem, st.MemoryStats.Limit
}

// demuxDockerLogs strips Docker's 8-byte multiplexed stream headers when present,
// and falls back transparently to plain line text for TTY-enabled containers.
func demuxDockerLogs(raw []byte) string {
	if len(raw) < 8 {
		return string(raw)
	}
	// Check if raw conforms to Docker multiplexed framing: header[0] in {0,1,2} and header[1..3] == 0
	if (raw[0] == 1 || raw[0] == 2 || raw[0] == 0) && raw[1] == 0 && raw[2] == 0 && raw[3] == 0 {
		var out bytes.Buffer
		pos := 0
		validFrames := 0
		for pos+8 <= len(raw) {
			stype := raw[pos]
			if (stype != 0 && stype != 1 && stype != 2) || raw[pos+1] != 0 || raw[pos+2] != 0 || raw[pos+3] != 0 {
				break
			}
			frameLen := int(binary.BigEndian.Uint32(raw[pos+4 : pos+8]))
			pos += 8
			if frameLen < 0 || pos+frameLen > len(raw) {
				break
			}
			out.Write(raw[pos : pos+frameLen])
			pos += frameLen
			validFrames++
		}
		if validFrames > 0 && pos == len(raw) {
			return out.String()
		}
	}
	return string(raw)
}

func (c *Collector) GetContainerLogs(ctx context.Context, req protocol.RPCContainerLogsRequest) (protocol.RPCContainerLogsResponse, error) {
	name := strings.TrimSpace(req.Container)
	if !validContainerRe.MatchString(name) {
		return protocol.RPCContainerLogsResponse{}, fmt.Errorf("invalid container identifier")
	}
	client, _, ok := c.getDockerClient()
	if !ok {
		return protocol.RPCContainerLogsResponse{}, fmt.Errorf("docker socket unavailable on this host")
	}
	lines := req.Lines
	if lines <= 0 {
		lines = 100
	}
	if lines > 500 {
		lines = 500
	}

	lCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	u := fmt.Sprintf("http://docker/containers/%s/logs?stdout=1&stderr=1&timestamps=1&tail=%d", url.PathEscape(name), lines)
	httpReq, err := http.NewRequestWithContext(lCtx, http.MethodGet, u, nil)
	if err != nil {
		return protocol.RPCContainerLogsResponse{}, err
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return protocol.RPCContainerLogsResponse{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode != http.StatusOK {
		return protocol.RPCContainerLogsResponse{}, fmt.Errorf("docker logs HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	text := demuxDockerLogs(body)
	search := strings.ToLower(strings.TrimSpace(req.Search))
	var outLines []string
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 64*1024), 512*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if search != "" && !strings.Contains(strings.ToLower(line), search) {
			continue
		}
		outLines = append(outLines, line)
	}
	if outLines == nil {
		outLines = []string{}
	}
	return protocol.RPCContainerLogsResponse{
		Container: name,
		Lines:     outLines,
	}, nil
}

func (c *Collector) ControlContainer(ctx context.Context, req protocol.RPCContainerActionRequest) (protocol.RPCContainerActionResponse, error) {
	name := strings.TrimSpace(req.Container)
	if !validContainerRe.MatchString(name) {
		return protocol.RPCContainerActionResponse{}, fmt.Errorf("invalid container identifier")
	}
	if isSelfContainer(name) {
		return protocol.RPCContainerActionResponse{}, fmt.Errorf("cannot control monitoring agent/hub container itself")
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != "restart" && action != "start" && action != "stop" {
		return protocol.RPCContainerActionResponse{}, fmt.Errorf("action must be restart, start, or stop")
	}
	client, _, ok := c.getDockerClient()
	if !ok {
		return protocol.RPCContainerActionResponse{}, fmt.Errorf("docker socket unavailable on this host")
	}

	aCtx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	u := fmt.Sprintf("http://docker/containers/%s/%s", url.PathEscape(name), action)
	if action == "restart" || action == "stop" {
		u += "?t=10"
	}
	httpReq, err := http.NewRequestWithContext(aCtx, http.MethodPost, u, nil)
	if err != nil {
		return protocol.RPCContainerActionResponse{}, err
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return protocol.RPCContainerActionResponse{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotModified || resp.StatusCode == http.StatusOK {
		return protocol.RPCContainerActionResponse{
			Container: name,
			Action:    action,
			OK:        true,
			Output:    fmt.Sprintf("Container %s %s completed", name, action),
		}, nil
	}
	msg := strings.TrimSpace(string(body))
	if resp.StatusCode == http.StatusForbidden || strings.Contains(strings.ToLower(msg), "read-only") {
		return protocol.RPCContainerActionResponse{}, fmt.Errorf("docker socket is read-only — remove ':ro' from /var/run/docker.sock mount to enable container actions")
	}
	return protocol.RPCContainerActionResponse{}, fmt.Errorf("docker %s HTTP %d: %s", action, resp.StatusCode, msg)
}
