package engine

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Backoff bounds for rate-limited (HTTP 429) endpoints. The base sits
// comfortably above the quota poll cadence so a single 429 stops the
// hammering rather than retrying on the next tick; consecutive 429s
// double the wait up to the cap.
const (
	rateLimitBase = 30 * time.Second
	rateLimitCap  = 10 * time.Minute
)

// RateLimited is returned when an endpoint is inside a 429 cooldown —
// whether this call just triggered it or a prior one is still in force.
// Like Unavailable it is a transient state, not a failure: the TUI keeps
// showing the last good data and this reports when the next attempt is
// due. tokenpoor never retries faster than that.
type RateLimited struct {
	// Endpoint is the throttled path, for diagnostics.
	Endpoint string
	RetryAt  time.Time
}

func (e *RateLimited) Error() string {
	return fmt.Sprintf("rate limited — retrying %s", e.RetryAt.Format("15:04:05"))
}

// The rate-limit registry mirrors the spend cache: package-level,
// in-memory, keyed by a stable string (origin+endpoint) so accounts and
// tests stay isolated. Nothing is persisted — the app stays stateless
// across runs, and a fresh process starts with a clean slate.
type rateLimitEntry struct {
	until    time.Time
	attempts int
}

var rateLimits = struct {
	sync.Mutex
	m map[string]rateLimitEntry
}{m: map[string]rateLimitEntry{}}

// RateLimitedUntil reports the active cooldown for key, if one is still
// in force. A cooldown that has elapsed is treated as absent so the next
// call is allowed through to probe the endpoint again.
func RateLimitedUntil(env Env, key string) (time.Time, bool) {
	now := env.NowFunc()()
	rateLimits.Lock()
	defer rateLimits.Unlock()
	entry, ok := rateLimits.m[key]
	if !ok || !now.Before(entry.until) {
		return time.Time{}, false
	}
	return entry.until, true
}

// NoteRateLimit records a 429 for key and returns the time the next
// attempt is allowed. retryAfter (from the Retry-After header, zero when
// absent) takes precedence; otherwise the wait grows exponentially with
// consecutive 429s, capped. The attempt count keeps growing until a
// success clears it, so a persistently throttled endpoint settles at the
// cap rather than flapping back to the base.
func NoteRateLimit(env Env, key string, retryAfter time.Duration) time.Time {
	now := env.NowFunc()()
	rateLimits.Lock()
	defer rateLimits.Unlock()
	entry := rateLimits.m[key]
	entry.attempts++
	wait := retryAfter
	if wait <= 0 {
		wait = rateLimitBase << (entry.attempts - 1)
		// A big shift overflows Duration to <= 0; either way, clamp.
		if wait <= 0 || wait > rateLimitCap {
			wait = rateLimitCap
		}
	}
	entry.until = now.Add(wait)
	rateLimits.m[key] = entry
	return entry.until
}

// ClearRateLimit forgets any cooldown for key after a successful call, so
// the exponential backoff resets for the next incident.
func ClearRateLimit(key string) {
	rateLimits.Lock()
	delete(rateLimits.m, key)
	rateLimits.Unlock()
}

// ParseRetryAfter reads an HTTP Retry-After header as a duration from
// now, supporting both the delta-seconds and HTTP-date forms. It returns
// 0 when the header is absent, malformed, or already in the past.
func ParseRetryAfter(h http.Header, now time.Time) time.Duration {
	v := h.Get("Retry-After")
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}
