package telemetry

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"oci-monitor-anything/internal/protocol"
)

func encodeDockerFrame(stream byte, line string) []byte {
	var buf bytes.Buffer
	hdr := make([]byte, 8)
	hdr[0] = stream
	binary.BigEndian.PutUint32(hdr[4:8], uint32(len(line)))
	buf.Write(hdr)
	buf.WriteString(line)
	return buf.Bytes()
}

func TestDockerCollectorUnixSocket(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	var statCalls atomic.Int32
	var restarted atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("/containers/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"Id":      "abcdef123456789000",
				"Names":   []string{"/n8n"},
				"Image":   "n8nio/n8n:latest",
				"Created": 1700000000,
				"State":   "running",
				"Status":  "Up 4 days (healthy)",
			},
			{
				"Id":      "112233445566778899",
				"Names":   []string{"/oci-monitor-anything-agent"},
				"Image":   "ghcr.io/whxxyu/oci-monitor-anything:latest",
				"Created": 1700000100,
				"State":   "running",
				"Status":  "Up 4 days",
			},
			{
				"Id":      "deadbeef0011223344",
				"Names":   []string{"/old-worker"},
				"Image":   "alpine:3.20",
				"Created": 1700000200,
				"State":   "exited",
				"Status":  "Exited (1) 2 minutes ago",
			},
		})
	})
	mux.HandleFunc("/containers/abcdef123456789000/stats", func(w http.ResponseWriter, r *http.Request) {
		n := uint64(statCalls.Add(1))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"cpu_stats": map[string]any{
				"cpu_usage":        map[string]any{"total_usage": n * 250_000_000},
				"system_cpu_usage": n * 2_000_000_000,
				"online_cpus":      4,
			},
			"memory_stats": map[string]any{
				"usage": 512 * 1024 * 1024,
				"limit": 24 * 1024 * 1024 * 1024,
				"stats": map[string]uint64{"inactive_file": 112 * 1024 * 1024},
			},
		})
	})
	mux.HandleFunc("/containers/112233445566778899/stats", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"cpu_stats": map[string]any{
				"cpu_usage":        map[string]any{"total_usage": 1000},
				"system_cpu_usage": 100000,
				"online_cpus":      4,
			},
			"memory_stats": map[string]any{
				"usage": 32 * 1024 * 1024,
				"limit": 24 * 1024 * 1024 * 1024,
			},
		})
	})
	mux.HandleFunc("/containers/n8n/logs", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(encodeDockerFrame(1, "2026-12-14T10:00:00Z INFO workflow started\n"))
		_, _ = w.Write(encodeDockerFrame(2, "2026-12-14T10:00:01Z ERROR webhook timeout\n"))
	})
	mux.HandleFunc("/containers/n8n/restart", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		restarted.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})

	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	col := NewCollector("test-node")
	col.SetDockerSocketPath(sock)

	// Tick 1 populates prevDockerCPU baseline, Tick 2 computes exact delta CPU%
	_ = col.CollectContainers(context.Background())
	list := col.CollectContainers(context.Background())
	if len(list) != 3 {
		t.Fatalf("expected 3 containers, got %d", len(list))
	}
	// Sorted: running by RAM desc -> n8n (400 MiB) first
	if list[0].Name != "n8n" || list[0].Health != "healthy" || !list[0].CanControl {
		t.Fatalf("unexpected first container: %+v", list[0])
	}
	if list[0].MemBytes != 400*1024*1024 {
		t.Fatalf("expected 400 MiB (usage-inactive_file), got %d", list[0].MemBytes)
	}
	if list[0].CPUPct != 50.0 {
		t.Fatalf("expected 50.0%% CPU delta (250M/2000M * 4 * 100), got %.1f%%", list[0].CPUPct)
	}
	// Self container must not be controllable
	if list[1].Name != "oci-monitor-anything-agent" || list[1].CanControl {
		t.Fatalf("expected self container CanControl=false, got %+v", list[1])
	}

	// Logs demux + search filter
	logs, err := col.GetContainerLogs(context.Background(), protocol.RPCContainerLogsRequest{
		Container: "n8n", Lines: 50, Search: "webhook",
	})
	if err != nil {
		t.Fatalf("GetContainerLogs failed: %v", err)
	}
	if len(logs.Lines) != 1 || !strings.Contains(logs.Lines[0], "ERROR webhook timeout") {
		t.Fatalf("unexpected demuxed logs: %+v", logs.Lines)
	}

	// Control restart succeeds on normal container and rejects self container
	res, err := col.ControlContainer(context.Background(), protocol.RPCContainerActionRequest{
		Container: "n8n", Action: "restart",
	})
	if err != nil || !res.OK || restarted.Load() != 1 {
		t.Fatalf("ControlContainer restart failed: res=%+v err=%v", res, err)
	}
	if _, err := col.ControlContainer(context.Background(), protocol.RPCContainerActionRequest{
		Container: "oci-monitor-anything-agent", Action: "restart",
	}); err == nil {
		t.Fatal("expected error when restarting self container")
	}
}
