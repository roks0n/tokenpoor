package engine

import (
	"sync"
	"time"
)

// The spend cache serves two invariants at once: a rejected key is
// probed exactly once per process (no retry storms against billing
// endpoints), and successful spend is refetched no faster than the
// balance cadence. Keyed by credential+origin so tests and multiple
// accounts stay isolated. In-memory only — the app stays stateless.
type spendCacheEntry struct {
	status    SpendStatus
	fetchedAt time.Time
	permanent bool
}

var spendCache = struct {
	sync.Mutex
	m map[string]spendCacheEntry
}{m: map[string]spendCacheEntry{}}

// FetchSpendCached returns the cached spend status or runs fetch.
// fetch reports permanent=true when the answer can never change for
// this key (e.g. the provider rejected it as non-admin).
func FetchSpendCached(env Env, cacheKey string, fetch func() (SpendStatus, bool, error)) *SpendStatus {
	now := env.NowFunc()()
	spendCache.Lock()
	entry, ok := spendCache.m[cacheKey]
	spendCache.Unlock()
	// Never carry last month's spend into a new UTC month, even on failure.
	if ok && !entry.permanent && entry.fetchedAt.UTC().Format("2006-01") != now.UTC().Format("2006-01") {
		ok = false
	}
	if ok && (entry.permanent || now.Sub(entry.fetchedAt) < env.BalanceRefreshInterval()) {
		s := entry.status
		return &s
	}

	status, permanent, err := fetch()
	if err != nil {
		if ok {
			// Transient failure: keep serving the last known status.
			s := entry.status
			s.StaleAsOf = entry.fetchedAt
			return &s
		}
		return &SpendStatus{Unavailable: &Unavailable{Reason: ReasonSpendFetchFailed}}
	}
	spendCache.Lock()
	spendCache.m[cacheKey] = spendCacheEntry{status: status, fetchedAt: now, permanent: permanent}
	spendCache.Unlock()
	s := status
	return &s
}
