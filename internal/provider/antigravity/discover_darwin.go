//go:build darwin

package antigravity

import (
	"context"
	"os/exec"
	"strconv"
	"time"
)

func discoverServers(ctx context.Context) []serverInfo {
	psCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	out, err := exec.CommandContext(psCtx, "ps", "-ax", "-o", "pid=,command=").Output()
	if err != nil {
		return nil
	}
	servers := parsePSOutput(string(out))
	for i := range servers {
		lsofCtx, lsofCancel := context.WithTimeout(ctx, 2*time.Second)
		lsofOut, err := exec.CommandContext(lsofCtx, "lsof", "-nP", "-a", "-p", strconv.Itoa(servers[i].PID), "-iTCP", "-sTCP:LISTEN").Output()
		lsofCancel()
		if err == nil {
			servers[i].Ports = parseLsofOutput(string(lsofOut))
		}
	}
	return servers
}
