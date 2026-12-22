// Package antigravity discovers a local Google Antigravity installation
// and fetches per-model quota windows from the running Antigravity
// language server's Connect-RPC API. See docs/research/antigravity-provider.md.
package antigravity

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
)

const (
	getUserStatusPath            = "/exa.language_server_pb.LanguageServerService/GetUserStatus"
	retrieveUserQuotaSummaryPath = "/exa.language_server_pb.LanguageServerService/RetrieveUserQuotaSummary"
	getCommandModelConfigsPath   = "/exa.language_server_pb.LanguageServerService/GetCommandModelConfigs"
)

var (
	rpcRequestBody   = []byte(`{"metadata":{"ideName":"antigravity","extensionName":"antigravity","ideVersion":"unknown","locale":"en"}}`)
	quotaSummaryBody = []byte(`{}`)
)

// localLoopbackClient talks exclusively to the local Antigravity
// language server on 127.0.0.1, which uses a dynamically generated
// self-signed TLS certificate.
var localLoopbackClient = &http.Client{
	Timeout: 3 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	},
}

type Provider struct {
	// runCLI overrides `agy -p /usage --output-format json` in unit tests.
	runCLI func(ctx context.Context) ([]byte, error)
	// probe overrides OS language-server discovery in unit tests.
	probe func(ctx context.Context) []serverInfo
}

func primaryLocations(env engine.Env) []string {
	return []string{
		filepath.Join(env.CredentialRoot, ".gemini", "antigravity"),
		filepath.Join(env.CredentialRoot, ".gemini", "antigravity-cli"),
	}
}

func allStateDirs(env engine.Env) []string {
	dirs := primaryLocations(env)
	extra := []string{
		filepath.Join(env.CredentialRoot, ".config", "Antigravity"),
		filepath.Join(env.CredentialRoot, ".config", "Antigravity IDE"),
		filepath.Join(env.CredentialRoot, "Library", "Application Support", "Antigravity"),
		filepath.Join(env.CredentialRoot, "Library", "Application Support", "Antigravity IDE"),
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range append(dirs, extra...) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range env.ExtraCredentials["antigravity"] {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func (Provider) Locations(env engine.Env) []string {
	return primaryLocations(env)
}

func (p Provider) Discover(env engine.Env) []engine.Account {
	for _, dir := range allStateDirs(env) {
		if _, err := os.Stat(dir); err == nil {
			return []engine.Account{&account{
				env:    env,
				id:     "antigravity:local",
				runCLI: p.runCLI,
				probe:  p.probe,
			}}
		}
	}
	return nil
}

type account struct {
	env    engine.Env
	id     string
	runCLI func(ctx context.Context) ([]byte, error)
	probe  func(ctx context.Context) []serverInfo
}

func (a *account) ID() string { return a.id }

type quotaInfo struct {
	RemainingFraction *float64 `json:"remainingFraction"`
	ResetTime         string   `json:"resetTime"`
	IsExhausted       bool     `json:"isExhausted"`
}

type modelConfig struct {
	Label        string `json:"label"`
	ModelOrAlias struct {
		Model string `json:"model"`
	} `json:"modelOrAlias"`
	QuotaInfo *quotaInfo `json:"quotaInfo"`
}

type userStatusResponse struct {
	UserStatus *struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		UserTier *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"userTier"`
		PlanStatus *struct {
			PlanInfo *struct {
				PlanName        string `json:"planName"`
				PlanDisplayName string `json:"planDisplayName"`
			} `json:"planInfo"`
		} `json:"planStatus"`
		CascadeModelConfigData *struct {
			ClientModelConfigs []modelConfig `json:"clientModelConfigs"`
		} `json:"cascadeModelConfigData"`
	} `json:"userStatus"`
}

type commandModelConfigsResponse struct {
	ClientModelConfigs []modelConfig `json:"clientModelConfigs"`
}

type quotaBucket struct {
	BucketID          string   `json:"bucketId"`
	DisplayName       string   `json:"displayName"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remainingFraction"`
	ResetTime         string   `json:"resetTime"`
	IsExhausted       bool     `json:"isExhausted"`
}

type quotaGroup struct {
	DisplayName string        `json:"displayName"`
	Buckets     []quotaBucket `json:"buckets"`
}

type quotaSummaryResponse struct {
	Response *struct {
		Groups []quotaGroup `json:"groups"`
	} `json:"response"`
	Groups []quotaGroup `json:"groups"`
}

// cliUsageResponse models `agy -p /usage --output-format json` (observed
// on agy 1.5.16, docs/research/antigravity-provider.md).
type cliUsageResponse struct {
	Status   string `json:"status"`
	Response string `json:"response"`
	Command  *struct {
		Name string `json:"name"`
		Data *struct {
			Groups []cliQuotaGroup `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

type cliQuotaGroup struct {
	Name    string           `json:"name"`
	Buckets []cliQuotaBucket `json:"buckets"`
}

type cliQuotaBucket struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

func (a *account) Fetch(ctx context.Context) (engine.Snapshot, error) {
	if a.env.AntigravityBaseURL != "" {
		csrf := a.env.GetenvFunc()("ANTIGRAVITY_CSRF_TOKEN")
		return a.fetchFromBase(ctx, a.env.Client(), strings.TrimRight(a.env.AntigravityBaseURL, "/"), csrf)
	}

	// Primary path: official non-interactive `agy -p /usage --output-format json`
	// (burns zero tokens, handles agy 1.2.2+ CSRF-protected local servers,
	// and works even when no agy TUI session is currently open).
	snap, err := a.fetchFromCLI(ctx)
	if err == nil {
		return snap, nil
	}
	if !errors.Is(err, exec.ErrNotFound) {
		var unavail *engine.Unavailable
		if errors.As(err, &unavail) {
			return engine.Snapshot{}, err
		}
		// If `agy` is installed and failed, still allow an IDE language
		// server (with explicit --csrf_token) to answer if one is running.
		if ideSnap, ideErr := a.fetchFromLanguageServer(ctx); ideErr == nil {
			return ideSnap, nil
		}
		return engine.Snapshot{}, err
	}

	return a.fetchFromLanguageServer(ctx)
}

func (a *account) fetchFromCLI(ctx context.Context) (engine.Snapshot, error) {
	run := a.runCLI
	if run == nil {
		run = runAgyUsageCLI
	}
	out, err := run(ctx)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return engine.Snapshot{}, err
		}
		detail := cliErrorDetail(err, out)
		if looksUnauthenticated(detail) {
			return engine.Snapshot{}, &engine.Unavailable{Reason: engine.ReasonTokenExpired, CLI: "agy"}
		}
		return engine.Snapshot{}, fmt.Errorf("agy /usage: %s", detail)
	}

	var parsed cliUsageResponse
	if err := json.Unmarshal(out, &parsed); err != nil {
		return engine.Snapshot{}, fmt.Errorf("agy /usage: invalid JSON: %w", err)
	}
	if parsed.Status != "" && !strings.EqualFold(parsed.Status, "SUCCESS") {
		if looksUnauthenticated(parsed.Response) {
			return engine.Snapshot{}, &engine.Unavailable{Reason: engine.ReasonTokenExpired, CLI: "agy"}
		}
		return engine.Snapshot{}, fmt.Errorf("agy /usage: status %s", parsed.Status)
	}

	var groups []quotaGroup
	if parsed.Command != nil && parsed.Command.Data != nil {
		for _, g := range parsed.Command.Data.Groups {
			qg := quotaGroup{DisplayName: g.Name}
			for _, b := range g.Buckets {
				qg.Buckets = append(qg.Buckets, quotaBucket{
					BucketID:          b.ID,
					DisplayName:       b.Name,
					Window:            b.Window,
					RemainingFraction: b.RemainingFraction,
					ResetTime:         b.ResetTime,
				})
			}
			groups = append(groups, qg)
		}
	}
	windows := buildSummaryWindows(groups)
	if len(windows) == 0 {
		return engine.Snapshot{}, &engine.Unavailable{Reason: engine.ReasonNoUsageAPI}
	}
	return engine.Snapshot{
		ProviderID: "antigravity",
		Windows:    windows,
		FetchedAt:  a.env.NowFunc()(),
	}, nil
}

func runAgyUsageCLI(ctx context.Context) ([]byte, error) {
	bin, err := exec.LookPath("agy")
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, "-p", "/usage", "--output-format", "json")
	return cmd.Output()
}

func cliErrorDetail(err error, stdout []byte) string {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if s := strings.TrimSpace(string(exitErr.Stderr)); s != "" {
			return s
		}
	}
	if s := strings.TrimSpace(string(stdout)); s != "" {
		return s
	}
	return err.Error()
}

func looksUnauthenticated(msg string) bool {
	lower := strings.ToLower(msg)
	for _, needle := range []string{"not logged in", "unauthenticated", "sign in", "re-auth", "token expired", "unauthorized", "login required"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func (a *account) fetchFromLanguageServer(ctx context.Context) (engine.Snapshot, error) {
	probe := a.probe
	if probe == nil {
		probe = discoverServers
	}
	servers := probe(ctx)
	if len(servers) == 0 {
		return engine.Snapshot{}, &engine.Unavailable{Reason: engine.ReasonNotRunning, CLI: "agy"}
	}

	client := a.env.HTTPClient
	if client == nil {
		client = localLoopbackClient
	}

	var (
		lastErr     error
		priorityErr error
		triedAny    bool
	)
	for _, srv := range servers {
		for _, base := range candidateEndpoints(srv) {
			triedAny = true
			snap, err := a.fetchFromBase(ctx, client, base, srv.CSRFToken)
			if err == nil {
				return snap, nil
			}
			var limited *engine.RateLimited
			if errors.As(err, &limited) && priorityErr == nil {
				priorityErr = err
			}
			var unavail *engine.Unavailable
			if errors.As(err, &unavail) && unavail.Reason == engine.ReasonTokenExpired && priorityErr == nil {
				priorityErr = err
			}
			lastErr = err
		}
	}
	if !triedAny {
		return engine.Snapshot{}, &engine.Unavailable{Reason: engine.ReasonNotRunning, CLI: "agy"}
	}
	if priorityErr != nil {
		return engine.Snapshot{}, priorityErr
	}
	return engine.Snapshot{}, lastErr
}

func (a *account) fetchFromBase(ctx context.Context, client *http.Client, baseURL, csrfToken string) (engine.Snapshot, error) {
	var statusResp userStatusResponse
	statusCode, err := a.postRPC(ctx, client, baseURL, getUserStatusPath, csrfToken, rpcRequestBody, &statusResp)
	if err != nil {
		// Fall back to other RPC methods if GetUserStatus isn't implemented
		// on this server version.
		if statusCode != http.StatusNotFound && statusCode != http.StatusNotImplemented {
			return engine.Snapshot{}, err
		}
	}

	snap := engine.Snapshot{
		ProviderID: "antigravity",
		FetchedAt:  a.env.NowFunc()(),
	}
	if us := statusResp.UserStatus; us != nil {
		snap.AccountLabel = firstNonEmpty(us.Email, us.Name)
		snap.Plan = extractPlan(us)
		if us.CascadeModelConfigData != nil {
			snap.Windows = buildWindows(us.CascadeModelConfigData.ClientModelConfigs)
		}
	}

	if len(snap.Windows) == 0 {
		var summaryResp quotaSummaryResponse
		if _, serr := a.postRPC(ctx, client, baseURL, retrieveUserQuotaSummaryPath, csrfToken, quotaSummaryBody, &summaryResp); serr == nil {
			groups := summaryResp.Groups
			if summaryResp.Response != nil && len(summaryResp.Response.Groups) > 0 {
				groups = summaryResp.Response.Groups
			}
			snap.Windows = buildSummaryWindows(groups)
		}
	}

	if len(snap.Windows) == 0 {
		var fallbackResp commandModelConfigsResponse
		if _, ferr := a.postRPC(ctx, client, baseURL, getCommandModelConfigsPath, csrfToken, rpcRequestBody, &fallbackResp); ferr != nil {
			if err != nil {
				return engine.Snapshot{}, err
			}
			return engine.Snapshot{}, ferr
		}
		snap.Windows = buildWindows(fallbackResp.ClientModelConfigs)
	}

	if len(snap.Windows) == 0 {
		return engine.Snapshot{}, &engine.Unavailable{Reason: engine.ReasonNoUsageAPI}
	}
	return snap, nil
}

func (a *account) postRPC(ctx context.Context, client *http.Client, baseURL, path, csrfToken string, body []byte, out any) (int, error) {
	gate := baseURL + path
	if until, blocked := engine.RateLimitedUntil(a.env, gate); blocked {
		return http.StatusTooManyRequests, &engine.RateLimited{Endpoint: "antigravity " + path, RetryAt: until}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, gate, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	if csrfToken != "" {
		req.Header.Set("X-Codeium-Csrf-Token", csrfToken)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return resp.StatusCode, &engine.Unavailable{Reason: engine.ReasonTokenExpired, CLI: "agy"}
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		retryAt := engine.NoteRateLimit(a.env, gate, engine.ParseRetryAfter(resp.Header, a.env.NowFunc()()))
		return resp.StatusCode, &engine.RateLimited{Endpoint: "antigravity " + path, RetryAt: retryAt}
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("antigravity %s: HTTP %d", path, resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return resp.StatusCode, err
	}
	engine.ClearRateLimit(gate)
	return resp.StatusCode, nil
}

func extractPlan(us *struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	UserTier *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"userTier"`
	PlanStatus *struct {
		PlanInfo *struct {
			PlanName        string `json:"planName"`
			PlanDisplayName string `json:"planDisplayName"`
		} `json:"planInfo"`
	} `json:"planStatus"`
	CascadeModelConfigData *struct {
		ClientModelConfigs []modelConfig `json:"clientModelConfigs"`
	} `json:"cascadeModelConfigData"`
}) string {
	var tierName, tierID, planDisplay, planName string
	if us.UserTier != nil {
		tierName = us.UserTier.Name
		tierID = us.UserTier.ID
	}
	if us.PlanStatus != nil && us.PlanStatus.PlanInfo != nil {
		planDisplay = us.PlanStatus.PlanInfo.PlanDisplayName
		planName = us.PlanStatus.PlanInfo.PlanName
	}
	// userTier.name is authoritative (planInfo.planName can report a generic
	// "Pro" even on Google AI Ultra subscriptions).
	return firstNonEmpty(tierName, planDisplay, planName, tierID)
}

func buildWindows(configs []modelConfig) []engine.Window {
	var windows []engine.Window
	indexByKey := map[string]int{}

	for _, cfg := range configs {
		if cfg.QuotaInfo == nil {
			continue
		}
		used, ok := usedPercent(cfg.QuotaInfo)
		if !ok {
			continue
		}
		rawLabel := firstNonEmpty(strings.TrimSpace(cfg.Label), strings.TrimSpace(cfg.ModelOrAlias.Model))
		if rawLabel == "" {
			continue
		}
		label := normalizeModelLabel(rawLabel)
		key := strings.ToLower(label)
		resetsAt := parseResetTime(cfg.QuotaInfo.ResetTime)
		w := engine.Window{
			Label:    label,
			Percent:  used,
			ResetsAt: resetsAt,
			Severity: severity(used),
		}
		if idx, exists := indexByKey[key]; exists {
			prev := windows[idx]
			if w.Percent > prev.Percent || (w.Percent == prev.Percent && earlierNonZero(w.ResetsAt, prev.ResetsAt)) {
				w.Label = prev.Label
				windows[idx] = w
			}
			continue
		}
		indexByKey[key] = len(windows)
		windows = append(windows, w)
	}
	return windows
}

func buildSummaryWindows(groups []quotaGroup) []engine.Window {
	var windows []engine.Window
	for _, g := range groups {
		groupName := shortenGroupName(g.DisplayName)
		for _, b := range g.Buckets {
			used, ok := usedPercent(&quotaInfo{
				RemainingFraction: b.RemainingFraction,
				ResetTime:         b.ResetTime,
				IsExhausted:       b.IsExhausted,
			})
			if !ok {
				continue
			}
			winName := firstNonEmpty(b.Window, b.DisplayName, b.BucketID)
			label := winName
			if groupName != "" && winName != "" {
				label = groupName + " (" + winName + ")"
			} else if groupName != "" {
				label = groupName
			}
			windows = append(windows, engine.Window{
				Label:    label,
				Percent:  used,
				ResetsAt: parseResetTime(b.ResetTime),
				Severity: severity(used),
			})
		}
	}
	return windows
}

func shortenGroupName(name string) string {
	s := strings.TrimSpace(name)
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "claude") && strings.Contains(lower, "gpt"):
		return "Claude/GPT"
	case strings.HasSuffix(lower, " models"):
		return strings.TrimSpace(s[:len(s)-len(" models")])
	}
	return s
}

func usedPercent(q *quotaInfo) (float64, bool) {
	if q.RemainingFraction != nil {
		used := (1.0 - *q.RemainingFraction) * 100
		if used < 0 {
			used = 0
		}
		if used > 100 {
			used = 100
		}
		// Round to 0.1% to avoid IEEE-754 artifacts like 19.999999999999996.
		return math.Round(used*10) / 10, true
	}
	// Proto3 JSON omits zero-valued float fields, so an exhausted bucket
	// often arrives with remainingFraction absent alongside resetTime or
	// isExhausted=true.
	if q.IsExhausted || strings.TrimSpace(q.ResetTime) != "" {
		return 100, true
	}
	return 0, false
}

var modeSuffixes = []string{
	"(high)",
	"(low)",
	"(medium)",
	"(thinking)",
}

// normalizeModelLabel strips trailing effort/thinking qualifiers so
// variants that share one model quota pool (e.g. "Gemini 3.1 Pro (High)"
// and "Gemini 3.1 Pro (Low)") collapse into a single window row.
func normalizeModelLabel(label string) string {
	s := strings.TrimSpace(label)
	for {
		lower := strings.ToLower(s)
		trimmed := false
		for _, suffix := range modeSuffixes {
			if strings.HasSuffix(lower, suffix) {
				s = strings.TrimSpace(s[:len(s)-len(suffix)])
				trimmed = true
				break
			}
		}
		if !trimmed {
			break
		}
	}
	if s == "" {
		return strings.TrimSpace(label)
	}
	return s
}

func parseResetTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Time{}
}

func earlierNonZero(a, b time.Time) bool {
	if a.IsZero() {
		return false
	}
	if b.IsZero() {
		return true
	}
	return a.Before(b)
}

func severity(used float64) string {
	if used >= 100 {
		return "exceeded"
	}
	return "normal"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
