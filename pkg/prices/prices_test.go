package prices

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseHourly(t *testing.T) {
	got, err := Parse(strings.NewReader(string(fixture(t, "hourly.json"))))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d prices, want 3", len(got))
	}
	if got[0].OrePerKWh != 35.066 || got[2].OrePerKWh != -0.123 {
		t.Errorf("unexpected ore values: %v, %v", got[0].OrePerKWh, got[2].OrePerKWh)
	}
	if d := got[0].End.Sub(got[0].Start); d != time.Hour {
		t.Errorf("interval = %v, want 1h", d)
	}
	if _, off := got[0].Start.Zone(); off != 2*3600 {
		t.Errorf("offset = %d, want +02:00", off)
	}
}

func TestParseQuarterHour(t *testing.T) {
	got, err := Parse(strings.NewReader(string(fixture(t, "quarter.json"))))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d prices, want 4", len(got))
	}
	if d := got[1].End.Sub(got[1].Start); d != 15*time.Minute {
		t.Errorf("interval = %v, want 15m", d)
	}
	if got[1].OrePerKWh != 51.234 {
		t.Errorf("ore = %v, want 51.234", got[1].OrePerKWh)
	}
}

func TestParseErrors(t *testing.T) {
	for name, body := range map[string]string{
		"not json":      "<html>",
		"missing price": `[{"time_start":"2025-10-01T00:00:00+02:00","time_end":"2025-10-01T00:15:00+02:00"}]`,
		"missing times": `[{"SEK_per_kWh":1}]`,
		"bad time":      `[{"SEK_per_kWh":1,"time_start":"x","time_end":"y"}]`,
	} {
		if _, err := Parse(strings.NewReader(body)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestFetchDay(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		switch {
		case strings.Contains(r.URL.Path, "10-02"):
			http.NotFound(w, r)
		case strings.Contains(r.URL.Path, "10-03"):
			http.Error(w, "boom", http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "10-04"):
			_, _ = w.Write([]byte("garbage"))
		default:
			_, _ = w.Write(fixture(t, "quarter.json"))
		}
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL + "/api/v1/prices"}
	day := func(d int) time.Time { return time.Date(2025, 10, d, 0, 0, 0, 0, time.UTC) }

	got, err := c.FetchDay(context.Background(), "SE3", day(1))
	if err != nil || len(got) != 4 {
		t.Fatalf("ok case: %v, %d prices", err, len(got))
	}
	if gotPath != "/api/v1/prices/2025/10-01_SE3.json" {
		t.Errorf("path = %s", gotPath)
	}
	if _, err := c.FetchDay(context.Background(), "SE3", day(2)); !errors.Is(err, ErrNotPublished) {
		t.Errorf("404: err = %v, want ErrNotPublished", err)
	}
	if _, err := c.FetchDay(context.Background(), "SE3", day(3)); err == nil || errors.Is(err, ErrNotPublished) {
		t.Errorf("500: err = %v, want a failure", err)
	}
	if _, err := c.FetchDay(context.Background(), "SE3", day(4)); err == nil {
		t.Error("garbage body: expected error")
	}
}
