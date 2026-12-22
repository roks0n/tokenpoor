package antigravity

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type serverInfo struct {
	PID           int
	CSRFToken     string
	ExtensionPort int
	Ports         []int
}

// parseServerArgs checks whether argv describes an Antigravity IDE
// language_server process and extracts its CSRF token and extension port.
// Standalone `agy` CLI processes (v1.2.2+) enforce a private in-memory
// CSRF token on their loopback ports and are queried via `agy -p /usage`
// instead of local RPC probing.
func parseServerArgs(pid int, args []string) (serverInfo, bool) {
	if len(args) == 0 {
		return serverInfo{}, false
	}
	base := strings.ToLower(filepath.Base(args[0]))
	if !strings.HasPrefix(base, "language_server") {
		return serverInfo{}, false
	}

	var (
		csrfToken     string
		extCSRFToken  string
		extensionPort int
		isAntigravity = strings.Contains(strings.ToLower(args[0]), "antigravity")
	)

	for i := 1; i < len(args); i++ {
		flag, val, hasVal := splitFlag(args, &i)
		switch flag {
		case "--app_data_dir":
			if hasVal && strings.Contains(strings.ToLower(val), "antigravity") {
				isAntigravity = true
			}
		case "--csrf_token":
			if hasVal {
				csrfToken = val
			}
		case "--extension_server_csrf_token":
			if hasVal {
				extCSRFToken = val
			}
		case "--extension_server_port":
			if hasVal {
				if p, err := strconv.Atoi(val); err == nil && p > 0 && p <= 65535 {
					extensionPort = p
				}
			}
		}
		if !isAntigravity && strings.Contains(strings.ToLower(args[i]), "antigravity") {
			isAntigravity = true
		}
	}
	if !isAntigravity {
		return serverInfo{}, false
	}
	if csrfToken == "" {
		csrfToken = extCSRFToken
	}
	return serverInfo{
		PID:           pid,
		CSRFToken:     csrfToken,
		ExtensionPort: extensionPort,
	}, true
}

func splitFlag(args []string, i *int) (flag, val string, hasVal bool) {
	arg := args[*i]
	if !strings.HasPrefix(arg, "--") {
		return "", "", false
	}
	if k, v, ok := strings.Cut(arg, "="); ok {
		return k, v, true
	}
	if *i+1 < len(args) && !strings.HasPrefix(args[*i+1], "--") {
		*i++
		return arg, args[*i], true
	}
	return arg, "", false
}

// candidateEndpoints orders the loopback base URLs to probe for a
// discovered language server: HTTPS-first on discovered listening ports,
// then HTTP-first on --extension_server_port.
func candidateEndpoints(s serverInfo) []string {
	seen := map[string]bool{}
	var out []string
	add := func(scheme string, port int) {
		if port <= 0 || port > 65535 {
			return
		}
		u := fmt.Sprintf("%s://127.0.0.1:%d", scheme, port)
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	for _, p := range s.Ports {
		if p == s.ExtensionPort {
			continue
		}
		add("https", p)
		add("http", p)
	}
	if s.ExtensionPort > 0 {
		add("http", s.ExtensionPort)
		add("https", s.ExtensionPort)
	}
	return out
}

// parseProcNetTCP parses Linux /proc/net/tcp or /proc/net/tcp6 content
// and returns sorted listening loopback/wildcard ports whose socket
// inodes appear in inodes.
func parseProcNetTCP(data string, inodes map[string]bool) []int {
	if len(inodes) == 0 {
		return nil
	}
	portSet := map[int]bool{}
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		// Columns: sl local_address rem_address st tx:rx tr:tm retrnsmt uid timeout inode ...
		if len(fields) < 10 {
			continue
		}
		if fields[3] != "0A" { // TCP_LISTEN
			continue
		}
		if !inodes[fields[9]] {
			continue
		}
		ipHex, portHex, ok := strings.Cut(fields[1], ":")
		if !ok || !isLoopbackOrWildcardHex(ipHex) {
			continue
		}
		port64, err := strconv.ParseInt(portHex, 16, 32)
		if err != nil || port64 <= 0 || port64 > 65535 {
			continue
		}
		portSet[int(port64)] = true
	}
	return sortedPorts(portSet)
}

func isLoopbackOrWildcardHex(ipHex string) bool {
	switch strings.ToUpper(ipHex) {
	case "0100007F", // 127.0.0.1 (little-endian)
		"7F000001",                         // 127.0.0.1 (big-endian)
		"00000000",                         // 0.0.0.0
		"00000000000000000000000001000000", // ::1 (Linux little-endian 32-bit words)
		"00000000000000000000000000000001", // ::1 (big-endian)
		"00000000000000000000000000000000", // ::
		"0000000000000000FFFF00000100007F", // ::ffff:127.0.0.1 (little-endian)
		"00000000000000000000FFFF7F000001": // ::ffff:127.0.0.1 (big-endian)
		return true
	}
	return false
}

// parsePSOutput parses `ps -ax -o pid=,command=` lines into matching
// Antigravity language servers. Handles unquoted macOS app paths that
// contain spaces (e.g. "/Applications/Antigravity IDE.app/...").
func parsePSOutput(output string) []serverInfo {
	var servers []serverInfo
	for _, line := range strings.Split(output, "\n") {
		pid, args, ok := parsePSLine(line)
		if !ok {
			continue
		}
		if srv, matched := parseServerArgs(pid, args); matched {
			servers = append(servers, srv)
		}
	}
	return servers
}

func parsePSLine(line string) (int, []string, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return 0, nil, false
	}
	sep := strings.IndexAny(line, " \t")
	if sep < 0 {
		return 0, nil, false
	}
	pid, err := strconv.Atoi(line[:sep])
	if err != nil || pid <= 0 {
		return 0, nil, false
	}
	cmd := strings.TrimSpace(line[sep:])
	lower := strings.ToLower(cmd)
	lsIdx := strings.Index(lower, "language_server")
	if lsIdx < 0 {
		return 0, nil, false
	}
	// Preserve any spaces in the executable path before "language_server".
	restStart := strings.IndexAny(cmd[lsIdx:], " \t")
	if restStart < 0 {
		return pid, []string{cmd}, true
	}
	exe := cmd[:lsIdx+restStart]
	args := append([]string{exe}, strings.Fields(cmd[lsIdx+restStart:])...)
	return pid, args, true
}

// parseLsofOutput extracts sorted loopback/wildcard listening TCP ports
// from `lsof -nP -a -p <pid> -iTCP -sTCP:LISTEN`.
func parseLsofOutput(output string) []int {
	portSet := map[int]bool{}
	for _, line := range strings.Split(output, "\n") {
		if !strings.Contains(line, "(LISTEN)") {
			continue
		}
		fields := strings.Fields(line)
		for _, f := range fields {
			if f == "(LISTEN)" || !strings.Contains(f, ":") {
				continue
			}
			idx := strings.LastIndex(f, ":")
			host := strings.ToLower(f[:idx])
			portStr := f[idx+1:]
			switch host {
			case "127.0.0.1", "[::1]", "::1", "localhost", "*":
			default:
				continue
			}
			if p, err := strconv.Atoi(portStr); err == nil && p > 0 && p <= 65535 {
				portSet[p] = true
			}
		}
	}
	return sortedPorts(portSet)
}

func sortedPorts(portSet map[int]bool) []int {
	if len(portSet) == 0 {
		return nil
	}
	ports := make([]int, 0, len(portSet))
	for p := range portSet {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports
}
