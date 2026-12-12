package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
)

type received struct {
	method, path string
	values       map[string]float64
}

func pushTo(t *testing.T, job string, r Report) received {
	t.Helper()
	var got received
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		got.method, got.path = req.Method, req.URL.Path
		got.values = map[string]float64{}
		dec := expfmt.NewDecoder(req.Body, expfmt.ResponseFormat(req.Header))
		for {
			var mf dto.MetricFamily
			if err := dec.Decode(&mf); err != nil {
				break
			}
			got.values[mf.GetName()] = mf.GetMetric()[0].GetGauge().GetValue()
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	if err := Push(context.Background(), srv.URL, job, r); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestPushSuccess(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	end := time.Unix(1_800_086_400, 0)
	got := pushTo(t, DefaultJob, Report{Area: "SE3", Success: true, IntervalsWritten: 96, P1HoursWritten: 7, LatestEnd: &end, Now: now})
	if got.method != http.MethodPost {
		t.Errorf("method = %s, want POST", got.method)
	}
	if got.path != "/metrics/job/electricity_fetch_prices/area/SE3" {
		t.Errorf("path = %s", got.path)
	}
	want := map[string]float64{
		"electricity_spot_price_latest_end_timestamp_seconds":     1_800_086_400,
		"electricity_fetch_prices_last_run_timestamp_seconds":     1_800_000_000,
		"electricity_fetch_prices_last_success_timestamp_seconds": 1_800_000_000,
		"electricity_fetch_prices_success":                        1,
		"electricity_fetch_prices_intervals_written":              96,
		"electricity_fetch_p1_hours_written":                      7,
	}
	if len(got.values) != len(want) {
		t.Errorf("got %v", got.values)
	}
	for k, v := range want {
		if got.values[k] != v {
			t.Errorf("%s = %v, want %v", k, got.values[k], v)
		}
	}
}

func TestPushFailureOmitsLastSuccess(t *testing.T) {
	end := time.Unix(1_800_086_400, 0)
	got := pushTo(t, "test_job", Report{Area: "SE3", IntervalsWritten: 0, LatestEnd: &end, Now: time.Unix(1_800_000_000, 0)})
	if got.method != http.MethodPost || got.path != "/metrics/job/test_job/area/SE3" {
		t.Errorf("%s %s", got.method, got.path)
	}
	if _, ok := got.values["electricity_fetch_prices_last_success_timestamp_seconds"]; ok {
		t.Error("last_success must not be pushed on failure")
	}
	if v, ok := got.values["electricity_fetch_prices_success"]; !ok || v != 0 {
		t.Errorf("success = %v, %v", v, ok)
	}
	if got.values["electricity_spot_price_latest_end_timestamp_seconds"] != 1_800_086_400 {
		t.Error("latest end must be pushed on failure")
	}
}

func TestPushWithoutLatestEnd(t *testing.T) {
	got := pushTo(t, DefaultJob, Report{Area: "SE3", Now: time.Unix(1, 0)})
	if _, ok := got.values["electricity_spot_price_latest_end_timestamp_seconds"]; ok {
		t.Error("latest end must be omitted when unknown")
	}
}

func TestPushError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	if err := Push(context.Background(), srv.URL, DefaultJob, Report{Area: "SE3", Now: time.Now()}); err == nil {
		t.Error("expected error")
	}
}
