//go:build !linux && !darwin

package antigravity

import "context"

func discoverServers(context.Context) []serverInfo {
	return nil
}
