//go:build linux

package antigravity

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func discoverServers(ctx context.Context) []serverInfo {
	return discoverServersFromProc(ctx, "/proc")
}

func discoverServersFromProc(ctx context.Context, procRoot string) []serverInfo {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}

	var servers []serverInfo
	for _, entry := range entries {
		if ctx.Err() != nil {
			break
		}
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(procRoot, entry.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		args := splitNullArgs(raw)
		srv, ok := parseServerArgs(pid, args)
		if !ok {
			continue
		}
		inodes := readSocketInodes(filepath.Join(procRoot, entry.Name(), "fd"))
		srv.Ports = readListeningPorts(procRoot, entry.Name(), inodes)
		servers = append(servers, srv)
	}
	return servers
}

func splitNullArgs(raw []byte) []string {
	parts := bytes.Split(bytes.TrimRight(raw, "\x00"), []byte{0})
	args := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) > 0 {
			args = append(args, string(p))
		}
	}
	return args
}

func readSocketInodes(fdDir string) map[string]bool {
	entries, err := os.ReadDir(fdDir)
	if err != nil {
		return nil
	}
	inodes := map[string]bool{}
	for _, entry := range entries {
		target, err := os.Readlink(filepath.Join(fdDir, entry.Name()))
		if err != nil {
			continue
		}
		if strings.HasPrefix(target, "socket:[") && strings.HasSuffix(target, "]") {
			inode := target[len("socket:[") : len(target)-1]
			if inode != "" {
				inodes[inode] = true
			}
		}
	}
	return inodes
}

func readListeningPorts(procRoot, pidStr string, inodes map[string]bool) []int {
	if len(inodes) == 0 {
		return nil
	}
	portSet := map[int]bool{}
	for _, table := range []string{"tcp", "tcp6"} {
		data, err := os.ReadFile(filepath.Join(procRoot, pidStr, "net", table))
		if err != nil {
			data, err = os.ReadFile(filepath.Join(procRoot, "net", table))
			if err != nil {
				continue
			}
		}
		for _, p := range parseProcNetTCP(string(data), inodes) {
			portSet[p] = true
		}
	}
	return sortedPorts(portSet)
}
