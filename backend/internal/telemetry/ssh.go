package telemetry

import (
	"context"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"oci-monitor-anything/internal/protocol"
)

var (
	ssPIDRe       = regexp.MustCompile(`pid=(\d+)`)
	sshdUserTTYRe = regexp.MustCompile(`sshd(?:-session)?:\s+([^\s@\[\]]+)@([^\s,\]]+)`)
)

func parseWOutput(raw string) []protocol.SSHSession {
	var out []protocol.SSHSession
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		var user, tty, from, loginTime string
		user = fields[0]
		// Ubuntu 24.04+ (procps-ng 4 + systemd-logind) leaves the TTY column blank for non-TTY SSH sessions
		// (e.g. `root              198.51.100.10   23:43   0.00s ...`), shifting FROM into fields[1].
		if net.ParseIP(fields[1]) != nil {
			tty = "notty"
			from = fields[1]
			loginTime = fields[2]
		} else {
			if len(fields) < 4 {
				continue
			}
			tty = fields[1]
			from = fields[2]
			loginTime = fields[3]
		}
		if from == "-" {
			from = "local"
		}
		out = append(out, protocol.SSHSession{
			User:      user,
			TTY:       tty,
			From:      from,
			LoginTime: loginTime,
		})
	}
	return out
}

func parseWhoOutput(raw string) []protocol.SSHSession {
	var out []protocol.SSHSession
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		from := ""
		if len(fields) >= 5 {
			from = strings.Trim(fields[4], "()")
		}
		out = append(out, protocol.SSHSession{
			User:      fields[0],
			TTY:       fields[1],
			LoginTime: fields[2] + " " + fields[3],
			From:      from,
		})
	}
	return out
}

// parseSSHDProcCmdline only accepts post-authentication OpenSSH session processes
// (e.g. "sshd-session: root@pts/0", "sshd-session: root@notty", "sshd: ubuntu@internal-sftp").
// Pre-authentication sockets ("sshd-session: root [priv]", "[net]", "[accepted]", "[listener]")
// are deliberately ignored so port-22 brute-force probes are never reported as active logins.
func parseSSHDProcCmdline(cmdline string) (user, tty string) {
	if strings.Contains(cmdline, "[priv]") ||
		strings.Contains(cmdline, "[net]") ||
		strings.Contains(cmdline, "[accepted]") ||
		strings.Contains(cmdline, "[listener]") {
		return "", ""
	}
	if m := sshdUserTTYRe.FindStringSubmatch(cmdline); len(m) == 3 {
		return m[1], m[2]
	}
	return "", ""
}

func parseEstablishedSSHD(raw string, lookupProc func(pid string) (user, tty, loginTime string)) []protocol.SSHSession {
	var out []protocol.SSHSession
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if !strings.Contains(line, "sshd") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		// `ss -tnpH state established` format: Recv-Q Send-Q Local Peer Process...
		peer := fields[3]
		from := peer
		if host, _, err := net.SplitHostPort(peer); err == nil {
			from = strings.Trim(host, "[]")
		}
		user, tty, loginTime := "", "", ""
		for _, pm := range ssPIDRe.FindAllStringSubmatch(line, -1) {
			if len(pm) < 2 {
				continue
			}
			u, t, lt := lookupProc(pm[1])
			if u != "" && t != "" {
				user = u
				tty = t
				if lt != "" {
					loginTime = lt
				}
				break // matched an authenticated post-auth `user@tty` process
			}
		}
		// Never report unauthenticated pre-auth TCP handshakes / brute-force probes
		if user == "" || tty == "" {
			continue
		}
		out = append(out, protocol.SSHSession{
			User:      user,
			TTY:       tty,
			From:      from,
			LoginTime: loginTime,
		})
	}
	return out
}

func lookupSSHDProc(pid string) (string, string, string) {
	b, err := os.ReadFile("/proc/" + pid + "/cmdline")
	if err != nil {
		return "", "", ""
	}
	cmd := strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
	u, tty := parseSSHDProcCmdline(cmd)
	lt := ""
	if st, err := os.Stat("/proc/" + pid); err == nil {
		lt = st.ModTime().Format("15:04")
	}
	return u, tty, lt
}

func collectActiveSSHSessions(ctx context.Context) []protocol.SSHSession {
	sessions := make([]protocol.SSHSession, 0)
	seen := make(map[string]bool)

	addUnique := func(list []protocol.SSHSession) {
		for _, s := range list {
			key := strings.ToLower(s.User) + "|" + strings.ToLower(s.TTY) + "|" + strings.ToLower(s.From)
			if seen[key] {
				continue
			}
			seen[key] = true
			sessions = append(sessions, s)
		}
	}

	// 1. `w -h` reads systemd-logind on modern Ubuntu 24.04+/Debian 13+ (where utmp was removed) as well as legacy utmp
	cctx1, cancel1 := context.WithTimeout(ctx, 3*time.Second)
	if out, err := exec.CommandContext(cctx1, "w", "-h").Output(); err == nil {
		addUnique(parseWOutput(string(out)))
	}
	cancel1()

	// 2. Fallback to `who` when `w` returned nothing (e.g. minimal/BusyBox distros)
	if len(sessions) == 0 {
		cctx2, cancel2 := context.WithTimeout(ctx, 3*time.Second)
		if out, err := exec.CommandContext(cctx2, "who").Output(); err == nil {
			addUnique(parseWhoOutput(string(out)))
		}
		cancel2()
	}

	// 3. Supplement via live `ss -tnpH state established` sshd sockets (catches Docker-hosted agents, custom SSH ports, SFTP/non-TTY)
	cctx3, cancel3 := context.WithTimeout(ctx, 3*time.Second)
	if out, err := exec.CommandContext(cctx3, "ss", "-tnpH", "state", "established").Output(); err == nil {
		for _, s := range parseEstablishedSSHD(string(out), lookupSSHDProc) {
			// Skip if Tier 1/2 already reported this user+IP session (even if TTY differs slightly)
			dup := false
			for _, existing := range sessions {
				if existing.From == s.From && (existing.TTY == s.TTY || existing.User == s.User && s.TTY == "ssh") {
					dup = true
					break
				}
			}
			if !dup {
				addUnique([]protocol.SSHSession{s})
			}
		}
	}
	cancel3()

	return sessions
}
