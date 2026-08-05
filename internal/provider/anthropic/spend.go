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

// Shape verified against the live endpoint 2026-08-04: per-day buckets,
// paginated via has_more/next_page. Amounts unverified against a
// non-zero month so far (org spend was 0 at verification time).
type costResponse struct {
	Data []struct {
		Results []struct {
			Currency string `json:"currency"`
			Amount   string `json:"amount"`
		} `json:"results"`
	} `json:"data"`
	HasMore  bool   `json:"has_more"`
	NextPage string `json:"next_page"`
}

func (a *account) fetchCost(ctx context.Context, base, key string) (engine.SpendStatus, bool, error) {
	now := a.env.NowFunc()()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	baseURL := base + "/v1/organizations/cost_report?starting_at=" + monthStart

	total := engine.Money{Currency: "USD"}
	page := ""
	// A month of per-day buckets spans multiple pages; 40 caps a runaway
	// server well above the 31 pages a month could legitimately need.
	for range 40 {
		url := baseURL
		if page != "" {
			url += "&page=" + page
		}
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
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			resp.Body.Close()
			// The probe: rejected once is rejected forever for this key.
			return engine.SpendStatus{Unavailable: &engine.Unavailable{Reason: engine.ReasonKeyNotAdmin}}, true, nil
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return engine.SpendStatus{}, false, fmt.Errorf("anthropic cost_report: HTTP %d", resp.StatusCode)
		}
		var cost costResponse
		err = json.NewDecoder(resp.Body).Decode(&cost)
		resp.Body.Close()
		if err != nil {
			return engine.SpendStatus{}, false, err
		}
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
		if !cost.HasMore || cost.NextPage == "" {
			return engine.SpendStatus{MonthToDate: total}, false, nil
		}
		page = cost.NextPage
	}
	return engine.SpendStatus{}, false, fmt.Errorf("anthropic cost_report: pagination did not terminate")
}
