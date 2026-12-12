package metrics

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/push"
)

const DefaultJob = "electricity_fetch_prices"

type Report struct {
	Area             string
	Success          bool
	IntervalsWritten int
	P1HoursWritten   int
	// LatestEnd is nil when it could not be read from the database.
	LatestEnd *time.Time
	Now       time.Time
}

func gauge(reg *prometheus.Registry, name, help string, v float64) {
	g := prometheus.NewGauge(prometheus.GaugeOpts{Name: name, Help: help})
	g.Set(v)
	reg.MustRegister(g)
}

func ts(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func (r Report) registry() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	if r.LatestEnd != nil {
		gauge(reg, "electricity_spot_price_latest_end_timestamp_seconds", "End of the latest stored spot price interval.", ts(*r.LatestEnd))
	}
	gauge(reg, "electricity_fetch_prices_last_run_timestamp_seconds", "Unix time of the last run.", ts(r.Now))
	success := 0.0
	if r.Success {
		success = 1
		gauge(reg, "electricity_fetch_prices_last_success_timestamp_seconds", "Unix time of the last successful run.", ts(r.Now))
	}
	gauge(reg, "electricity_fetch_prices_success", "1 if the last run succeeded, else 0.", success)
	gauge(reg, "electricity_fetch_prices_intervals_written", "Intervals upserted by the last run.", float64(r.IntervalsWritten))
	gauge(reg, "electricity_fetch_p1_hours_written", "P1 meter hours upserted as consumption estimate by the last run.", float64(r.P1HoursWritten))
	return reg
}

// Push uses POST so a failed run leaves last_success from the previous success in place.
func Push(ctx context.Context, url, job string, r Report) error {
	return push.New(url, job).
		Gatherer(r.registry()).
		Grouping("area", r.Area).
		AddContext(ctx)
}
