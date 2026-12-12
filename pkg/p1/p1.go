// Package p1 turns the cumulative kWh counter of the house's P1 meter, as stored in Prometheus,
// into hourly consumption. It stands in for the grid provider's export until that arrives.
package p1

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const DefaultSelector = `homewizard_total_power_import_kwh{name="P1 Meter"}`

// Hour is the energy consumed in the hour starting at Start.
type Hour struct {
	Start time.Time
	KWh   float64
}

// Window returns the hour starts [from, to) to estimate: from the hour after the latest provider
// hour (nil when there is none), but not further back than maxDays, up to the last complete hour.
// The window is empty when from is not before to.
func Window(now time.Time, latestProviderHour *time.Time, maxDays int) (from, to time.Time) {
	to = now.UTC().Truncate(time.Hour)
	from = to.AddDate(0, 0, -maxDays)
	if latestProviderHour != nil {
		if next := latestProviderHour.UTC().Truncate(time.Hour).Add(time.Hour); next.After(from) {
			from = next
		}
	}
	return from, to
}

// Hours converts the counter values at hour boundaries into consumption for each hour in [from, to).
// Hours with a missing or non-finite boundary or a falling counter (reset, meter swap) are left out.
func Hours(counter map[time.Time]float64, from, to time.Time) []Hour {
	var hours []Hour
	for h := from; h.Before(to); h = h.Add(time.Hour) {
		start, okStart := counter[h]
		end, okEnd := counter[h.Add(time.Hour)]
		if okStart && okEnd && isFinite(start) && isFinite(end) && end >= start {
			hours = append(hours, Hour{Start: h, KWh: end - start})
		}
	}
	return hours
}

func isFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

type Client struct {
	HTTP     *http.Client
	BaseURL  string
	Selector string
}

type queryRangeResponse struct {
	Status    string `json:"status"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
	Data      struct {
		Result []struct {
			// each value is [unix seconds as number, counter as string]
			Values [][2]any `json:"values"`
		} `json:"result"`
	} `json:"data"`
}

// HourlyKWh returns the consumption of each complete hour in [from, to).
func (c *Client) HourlyKWh(ctx context.Context, from, to time.Time) ([]Hour, error) {
	query := url.Values{
		// each step yields the last sample within Prometheus' 5-minute lookback, which is fine for hourly estimates
		"query": {"max(" + c.Selector + ")"},
		"start": {strconv.FormatInt(from.Unix(), 10)},
		"end":   {strconv.FormatInt(to.Unix(), 10)},
		"step":  {strconv.Itoa(int(time.Hour / time.Second))},
	}
	endpoint := strings.TrimRight(c.BaseURL, "/") + "/api/v1/query_range?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("querying prometheus: %w", err)
	}
	defer resp.Body.Close()

	var body queryRangeResponse
	decodeErr := json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != http.StatusOK || body.Status != "success" {
		return nil, fmt.Errorf("querying prometheus: HTTP %d %s %s", resp.StatusCode, body.ErrorType, body.Error)
	}
	if decodeErr != nil {
		return nil, fmt.Errorf("parsing prometheus response: %w", decodeErr)
	}
	if len(body.Data.Result) > 1 {
		return nil, fmt.Errorf("parsing prometheus response: %d series, want 1", len(body.Data.Result))
	}

	counter := map[time.Time]float64{}
	if len(body.Data.Result) == 1 {
		for _, v := range body.Data.Result[0].Values {
			seconds, okTime := v[0].(float64)
			text, okValue := v[1].(string)
			if !okTime || !okValue {
				return nil, fmt.Errorf("parsing prometheus response: bad sample %v", v)
			}
			kwh, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return nil, fmt.Errorf("parsing prometheus response: %w", err)
			}
			counter[time.Unix(int64(seconds), 0).UTC()] = kwh
		}
	}
	return Hours(counter, from, to), nil
}
