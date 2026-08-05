package anthropic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
)

// spend resolves month-to-date API spend. Admin capability is classified
// by prefix where self-describing and probed at most once otherwise —
// never assumed (spec; docs/research/provider-endpoints.md).
func (a *account) spend(ctx context.Context) *engine.SpendStatus {
	key := a.env.GetenvFunc()("ANTHROPIC_ADMIN_KEY")
	if key == "" {
		return &engine.SpendStatus{Unavailable: &engine.Unavailable{Reason: engine.ReasonNoAdminKey}}
	}
	// sk-ant-api… etc. are self-describingly non-admin: no probe needed.
	if strings.HasPrefix(key, "sk-ant-") && !strings.HasPrefix(key, "sk-ant-admin") {
		return &engine.SpendStatus{Unavailable: &engine.Unavailable{Reason: engine.ReasonKeyNotAdmin}}
	}
	base := a.env.AnthropicBaseURL
	if base == "" {
		base = defaultBaseURL
	}
	return engine.FetchSpendCached(a.env, key+"|"+base, func() (engine.SpendStatus, bool, error) {
		return a.fetchCost(ctx, base, key)
	})
}

// Belief-based shape per official Admin API docs; not yet verified
// against a live admin key.
type costResponse struct {
	Data []struct {
		Results []struct {
			Currency string `json:"currency"`
			Amount   string `json:"amount"`
		} `json:"results"`
	} `json:"data"`
}

func (a *account) fetchCost(ctx context.Context, base, key string) (engine.SpendStatus, bool, error) {
	now := a.env.NowFunc()()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	url := base + "/v1/organizations/cost_report?starting_at=" + monthStart
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return engine.SpendStatus{}, false, err
	}
	req.Header.Set("x-api-key", key)
	req.Header.Set("anthropic-version", "2023-06-01")
	resp, err := a.env.Client().Do(req)
	if err != nil {
		return engine.SpendStatus{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		// The probe: rejected once is rejected forever for this key.
		return engine.SpendStatus{Unavailable: &engine.Unavailable{Reason: engine.ReasonKeyNotAdmin}}, true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return engine.SpendStatus{}, false, fmt.Errorf("anthropic cost_report: HTTP %d", resp.StatusCode)
	}
	var cost costResponse
	if err := json.NewDecoder(resp.Body).Decode(&cost); err != nil {
		return engine.SpendStatus{}, false, err
	}
	total := engine.Money{Currency: "USD"}
	for _, bucket := range cost.Data {
		for _, r := range bucket.Results {
			amount, err := strconv.ParseFloat(r.Amount, 64)
			if err != nil {
				return engine.SpendStatus{}, false, fmt.Errorf("anthropic cost_report: bad amount %q", r.Amount)
			}
			total.Amount += amount
			if r.Currency != "" {
				total.Currency = strings.ToUpper(r.Currency)
			}
		}
	}
	return engine.SpendStatus{MonthToDate: total}, false, nil
}
