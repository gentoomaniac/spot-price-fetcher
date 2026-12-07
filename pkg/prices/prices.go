package prices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"time"
)

const DefaultBaseURL = "https://www.elprisetjustnu.se/api/v1/prices"

// ErrNotPublished means the API has no prices for the day (HTTP 404).
var ErrNotPublished = errors.New("prices not published")

type Price struct {
	Start     time.Time
	End       time.Time
	OrePerKWh float64
}

type Client struct {
	HTTP    *http.Client
	BaseURL string
}

type item struct {
	TimeStart time.Time `json:"time_start"`
	TimeEnd   time.Time `json:"time_end"`
	SEKPerKWh *float64  `json:"SEK_per_kWh"`
}

func Parse(r io.Reader) ([]Price, error) {
	var items []item
	if err := json.NewDecoder(r).Decode(&items); err != nil {
		return nil, fmt.Errorf("parsing prices: %w", err)
	}
	out := make([]Price, 0, len(items))
	for i, it := range items {
		if it.SEKPerKWh == nil || it.TimeStart.IsZero() || it.TimeEnd.IsZero() {
			return nil, fmt.Errorf("parsing prices: item %d is incomplete", i)
		}
		out = append(out, Price{it.TimeStart, it.TimeEnd, math.Round(*it.SEKPerKWh*100*1000) / 1000})
	}
	return out, nil
}

func (c *Client) FetchDay(ctx context.Context, area string, day time.Time) ([]Price, error) {
	url := fmt.Sprintf("%s/%s/%s_%s.json", c.BaseURL, day.Format("2006"), day.Format("01-02"), area)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", url, err)
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotPublished
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("fetching %s: HTTP %d", url, resp.StatusCode)
	}
	return Parse(resp.Body)
}
