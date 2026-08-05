package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
)

const defaultPlatformBaseURL = "https://api.openai.com"

// spend resolves month-to-date API spend via the org admin Costs API.
// Same probe-once, never-assume discipline as the Anthropic module.
func (a *account) spend(ctx context.Context) *engine.SpendStatus {
	key := a.env.GetenvFunc()("OPENAI_ADMIN_KEY")
	if key == "" {
		return &engine.SpendStatus{Unavailable: &engine.Unavailable{Reason: engine.ReasonNoAdminKey}}
	}
	// Project keys are self-describingly non-admin.
	if strings.HasPrefix(key, "sk-proj-") {
		return &engine.SpendStatus{Unavailable: &engine.Unavailable{Reason: engine.ReasonKeyNotAdmin}}
	}
	base := a.env.OpenAIPlatformBaseURL
	if base == "" {
		base = defaultPlatformBaseURL
	}
	return engine.FetchSpendCached(a.env, key+"|"+base, func() (engine.SpendStatus, bool, error) {
		return a.fetchCost(ctx, base, key)
	})
}

// Belief-based shape per official Costs API docs; not yet verified
// against a live admin key.
type costResponse struct {
	Data []struct {
		Results []struct {
			Amount struct {
				Value    float64 `json:"value"`
				Currency string  `json:"currency"`
			} `json:"amount"`
		} `json:"results"`
	} `json:"data"`
}

func (a *account) fetchCost(ctx context.Context, base, key string) (engine.SpendStatus, bool, error) {
	now := a.env.NowFunc()()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Unix()
	url := fmt.Sprintf("%s/v1/organization/costs?start_time=%d&limit=31", base, monthStart)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return engine.SpendStatus{}, false, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := a.env.Client().Do(req)
	if err != nil {
		return engine.SpendStatus{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return engine.SpendStatus{Unavailable: &engine.Unavailable{Reason: engine.ReasonKeyNotAdmin}}, true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return engine.SpendStatus{}, false, fmt.Errorf("openai costs: HTTP %d", resp.StatusCode)
	}
	var cost costResponse
	if err := json.NewDecoder(resp.Body).Decode(&cost); err != nil {
		return engine.SpendStatus{}, false, err
	}
	total := engine.Money{Currency: "USD"}
	for _, bucket := range cost.Data {
		for _, r := range bucket.Results {
			total.Amount += r.Amount.Value
			if r.Amount.Currency != "" {
				total.Currency = strings.ToUpper(r.Amount.Currency)
			}
		}
	}
	return engine.SpendStatus{MonthToDate: total}, false, nil
}
