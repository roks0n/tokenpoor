package opencode

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
)

func (a *account) spend(ctx context.Context) *engine.SpendStatus {
	return engine.FetchSpendCached(a.env, a.base+exportPath+"|"+a.zenKey, func() (engine.SpendStatus, bool, error) {
		now := a.env.NowFunc()().UTC()
		// Exports include today. Only the 90-day range covers a full 31-day month.
		query := "?range=30d"
		if now.Day() <= 7 {
			query = "?range=7d"
		} else if now.Day() == 31 {
			query = "?range=90d"
		}
		resp, err := a.get(ctx, exportPath, query, a.zenKey)
		if err != nil {
			var denied *engine.Unavailable
			if errors.As(err, &denied) {
				return engine.SpendStatus{Unavailable: denied}, true, nil
			}
			return engine.SpendStatus{}, false, err
		}
		defer resp.Body.Close()
		total, err := workspaceSpend(resp.Body, now)
		return engine.SpendStatus{MonthToDate: total}, false, err
	})
}

// Sum the integer charges across workspace members before converting to USD.
// The export also contains other providers and zero-cost subscription rows.
func workspaceSpend(body io.Reader, now time.Time) (engine.Money, error) {
	r := csv.NewReader(body)
	header, err := r.Read()
	if err != nil {
		return engine.Money{}, err
	}
	day := slices.Index(header, "day")
	provider := slices.Index(header, "provider")
	cost := slices.Index(header, "cost_micro_cents")
	if day < 0 || provider < 0 || cost < 0 {
		return engine.Money{}, errors.New("missing usage export columns")
	}
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	var total int64
	r.ReuseRecord = true
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return engine.Money{}, err
		}
		if row[provider] != "opencode" {
			continue
		}
		date, err := time.Parse(time.DateOnly, row[day])
		if err != nil {
			return engine.Money{}, err
		}
		if date.Before(start) || date.After(now) {
			continue
		}
		amount, err := strconv.ParseInt(row[cost], 10, 64)
		if err != nil || amount < 0 || amount > math.MaxInt64-total {
			return engine.Money{}, errors.New("invalid usage export charge")
		}
		total += amount
	}
	return engine.Money{Amount: float64(total) / 100_000_000, Currency: "USD"}, nil
}
