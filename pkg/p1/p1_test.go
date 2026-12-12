package p1

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func utc(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, time.UTC) }

func TestWindow(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 37, 0, 0, time.UTC)
	latest := utc(2026, 12, 5, 23)
	tooOld := utc(2026, 1, 1, 0)
	current := utc(2026, 12, 12, 9)

	tests := []struct {
		name     string
		latest   *time.Time
		from, to time.Time
	}{
		{"no provider data starts maxDays back", nil, utc(2026, 12, 2, 10), utc(2026, 12, 12, 10)},
		{"starts after the latest provider hour", &latest, utc(2026, 12, 6, 0), utc(2026, 12, 12, 10)},
		{"old provider data is capped by maxDays", &tooOld, utc(2026, 12, 2, 10), utc(2026, 12, 12, 10)},
		{"provider data up to the last complete hour leaves an empty window", &current, utc(2026, 12, 12, 10), utc(2026, 12, 12, 10)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			from, to := Window(now, tt.latest, 10)
			if !from.Equal(tt.from) || !to.Equal(tt.to) {
				t.Errorf("window = %v..%v, want %v..%v", from, to, tt.from, tt.to)
			}
		})
	}
}

func TestHoursSkipsGapsAndResets(t *testing.T) {
	counter := map[time.Time]float64{
		utc(2026, 12, 1, 0): 100,
		utc(2026, 12, 1, 1): 100.5,
		// 02:00 missing: hours 01 and 02 have no boundary
		utc(2026, 12, 1, 3): 101,
		utc(2026, 12, 1, 4): 2, // counter reset: hour 03 is dropped
		utc(2026, 12, 1, 5): 3.5,
	}
	got := Hours(counter, utc(2026, 12, 1, 0), utc(2026, 12, 1, 5))
	want := []Hour{{utc(2026, 12, 1, 0), 0.5}, {utc(2026, 12, 1, 4), 1.5}}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if !got[i].Start.Equal(want[i].Start) || got[i].KWh != want[i].KWh {
			t.Errorf("hour %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestHoursSkipsNonFiniteValues(t *testing.T) {
	counter := map[time.Time]float64{
		utc(2026, 12, 1, 0): 1,
		utc(2026, 12, 1, 1): math.NaN(),
		utc(2026, 12, 1, 2): 2,
		utc(2026, 12, 1, 3): math.Inf(1),
	}
	if got := Hours(counter, utc(2026, 12, 1, 0), utc(2026, 12, 1, 3)); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

// Local days have 23 or 25 hours, but the hours are UTC instants, so each is just one hour.
func TestHoursAcrossDSTDays(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Stockholm")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		day       time.Time
		wantHours int
	}{
		{time.Date(2026, 3, 29, 0, 0, 0, 0, loc), 23},
		{time.Date(2026, 10, 25, 0, 0, 0, 0, loc), 25},
	} {
		from := tt.day
		to := time.Date(tt.day.Year(), tt.day.Month(), tt.day.Day()+1, 0, 0, 0, 0, loc)
		counter := map[time.Time]float64{}
		kwh := 0.0
		for h := from; !h.After(to); h = h.Add(time.Hour) {
			counter[h.UTC()] = kwh
			kwh += 0.25
		}
		hours := Hours(counter, from.UTC(), to.UTC())
		if len(hours) != tt.wantHours {
			t.Errorf("%v: %d hours, want %d", tt.day.Format(time.DateOnly), len(hours), tt.wantHours)
		}
		for _, h := range hours {
			if h.KWh != 0.25 {
				t.Errorf("%v: kwh = %v, want 0.25", h.Start, h.KWh)
			}
		}
	}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHourlyKWh(t *testing.T) {
	from := time.Unix(1800000000, 0).UTC()
	var gotQuery map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		gotQuery = map[string]string{"path": r.URL.Path, "query": q.Get("query"), "start": q.Get("start"), "end": q.Get("end"), "step": q.Get("step")}
		_, _ = w.Write(fixture(t, "query_range.json"))
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, Selector: `m{name="P1 Meter"}`}
	got, err := c.HourlyKWh(context.Background(), from, from.Add(4*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery["path"] != "/api/v1/query_range" || gotQuery["query"] != `max(m{name="P1 Meter"})` ||
		gotQuery["start"] != "1800000000" || gotQuery["end"] != "1800014400" || gotQuery["step"] != "3600" {
		t.Errorf("request = %v", gotQuery)
	}
	// the boundary at +2h is missing, so hours 1 and 2 are dropped
	if len(got) != 2 || got[0].KWh != 0.75 || got[1].KWh != 1.5 || !got[1].Start.Equal(from.Add(3*time.Hour)) {
		t.Errorf("hours = %v", got)
	}
}

func TestHourlyKWhTrailingSlashInBaseURL(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[]}}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL + "/", Selector: "m"}
	if _, err := c.HourlyKWh(context.Background(), utc(2026, 1, 1, 0), utc(2026, 1, 1, 2)); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/query_range" {
		t.Errorf("path = %q", gotPath)
	}
}

func TestHourlyKWhErrors(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"prometheus error": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write(fixture(t, "error.json"))
		},
		"server error": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"not json":     func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hello")) },
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			defer srv.Close()
			c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, Selector: "m"}
			if _, err := c.HourlyKWh(context.Background(), utc(2026, 1, 1, 0), utc(2026, 1, 1, 2)); err == nil {
				t.Error("expected error")
			}
		})
	}
}

func TestHourlyKWhEmptyResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[]}}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, Selector: "m"}
	got, err := c.HourlyKWh(context.Background(), utc(2026, 1, 1, 0), utc(2026, 1, 1, 2))
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}
