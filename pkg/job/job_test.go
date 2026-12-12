package job

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gentoomaniac/spot-price-fetcher/pkg/p1"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/prices"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/window"
)

type fakeSource map[string]error // keyed by day; a nil entry means published

func (f fakeSource) FetchDay(_ context.Context, _ string, day time.Time) ([]prices.Price, error) {
	if err := f[day.Format(time.DateOnly)]; err != nil {
		return nil, err
	}
	return []prices.Price{{Start: day, End: day.Add(time.Hour), OrePerKWh: 1}}, nil
}

type fakeStore struct {
	upserts    []string
	latestEnd  *time.Time
	latestErr  error
	upsertErr  error
	refreshErr error
	refreshed  []string

	latestProviderHour *time.Time
	providerErr        error
	estimateErr        error
	estimates          []p1.Hour
}

func (s *fakeStore) LatestProviderHour(context.Context, string) (*time.Time, error) {
	return s.latestProviderHour, s.providerErr
}

func (s *fakeStore) UpsertEstimate(_ context.Context, _ string, hours []p1.Hour) (int, error) {
	if s.estimateErr != nil {
		return 0, s.estimateErr
	}
	s.estimates = append(s.estimates, hours...)
	return len(hours), nil
}

func (s *fakeStore) Upsert(_ context.Context, _ string, ps []prices.Price) (int, error) {
	if s.upsertErr != nil {
		return 0, s.upsertErr
	}
	s.upserts = append(s.upserts, ps[0].Start.Format(time.DateOnly))
	return len(ps), nil
}

func (s *fakeStore) Latest(context.Context, string) (*time.Time, *time.Time, error) {
	return s.latestEnd, s.latestEnd, s.latestErr
}

func (s *fakeStore) Refresh(_ context.Context, function string) error {
	s.refreshed = append(s.refreshed, function)
	return s.refreshErr
}
func (s *fakeStore) Close(context.Context) error { return nil }

func run(t *testing.T, src fakeSource, st *fakeStore) Result {
	t.Helper()
	loc, _ := time.LoadLocation(window.Zone)
	return Run(context.Background(), Config{
		Area: "SE3", BackfillDays: 1, Loc: loc, Source: src, RefreshFunction: "refresh_it",
		Now:  time.Date(2026, 12, 7, 13, 0, 0, 0, loc),
		Open: func(context.Context) (Store, error) { return st, nil },
	})
}

func TestRunSuccessWithTomorrowNotPublished(t *testing.T) {
	latest := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	st := &fakeStore{latestEnd: &latest}
	res := run(t, fakeSource{"2026-12-08": prices.ErrNotPublished}, st)
	if !res.Success() || res.IntervalsWritten != 2 {
		t.Fatalf("res = %+v", res)
	}
	if len(st.upserts) != 2 || st.upserts[0] != "2026-12-06" {
		t.Errorf("upserts = %v", st.upserts)
	}
}

func TestRunTodayNotPublishedFails(t *testing.T) {
	latest := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	res := run(t, fakeSource{"2026-12-07": prices.ErrNotPublished}, &fakeStore{latestEnd: &latest})
	if res.Success() || !errors.Is(res.Err, prices.ErrNotPublished) {
		t.Fatalf("res = %+v", res)
	}
	if res.IntervalsWritten != 2 {
		t.Errorf("other days must still be written, got %d", res.IntervalsWritten)
	}
	if res.LatestEnd == nil {
		t.Error("latest end must be read after a failed run")
	}
}

func TestRunHTTPErrorFails(t *testing.T) {
	res := run(t, fakeSource{"2026-12-08": errors.New("HTTP 500")}, &fakeStore{})
	if res.Success() {
		t.Error("expected failure")
	}
}

func TestRunDBErrors(t *testing.T) {
	if res := run(t, fakeSource{}, &fakeStore{upsertErr: errors.New("db down")}); res.Success() {
		t.Error("upsert error must fail the run")
	}
	loc, _ := time.LoadLocation(window.Zone)
	res := Run(context.Background(), Config{
		Area: "SE3", Loc: loc, Now: time.Now(),
		Open: func(context.Context) (Store, error) { return nil, errors.New("no connection") },
	})
	if res.Success() || res.LatestEnd != nil {
		t.Errorf("res = %+v", res)
	}
}

func TestRunRefreshesAfterStoring(t *testing.T) {
	st := &fakeStore{}
	if res := run(t, fakeSource{}, st); !res.Success() {
		t.Fatalf("res = %+v", res)
	}
	if len(st.refreshed) != 1 || st.refreshed[0] != "refresh_it" {
		t.Errorf("refreshed = %v", st.refreshed)
	}
}

func TestRunRefreshFailureFailsRun(t *testing.T) {
	st := &fakeStore{refreshErr: errors.New("permission denied")}
	res := run(t, fakeSource{}, st)
	if res.Success() || !errors.Is(res.Err, st.refreshErr) {
		t.Fatalf("res = %+v", res)
	}
	if res.IntervalsWritten == 0 {
		t.Errorf("stored prices must stay reported, got %d", res.IntervalsWritten)
	}
}

func TestRunRefreshesAfterPartialFailure(t *testing.T) {
	st := &fakeStore{refreshErr: errors.New("refresh broke")}
	res := run(t, fakeSource{"2026-12-08": errors.New("HTTP 500")}, st)
	if len(st.refreshed) != 1 {
		t.Errorf("refreshed = %v", st.refreshed)
	}
	if !errors.Is(res.Err, st.refreshErr) || res.Success() {
		t.Errorf("res = %+v", res)
	}
}

func TestRunSkipsRefreshWithoutWritesOrWhenDisabled(t *testing.T) {
	st := &fakeStore{}
	run(t, fakeSource{"2026-12-06": errors.New("HTTP 500"), "2026-12-07": errors.New("HTTP 500"), "2026-12-08": errors.New("HTTP 500")}, st)
	if len(st.refreshed) != 0 {
		t.Errorf("refreshed with nothing written: %v", st.refreshed)
	}

	loc, _ := time.LoadLocation(window.Zone)
	st = &fakeStore{}
	Run(context.Background(), Config{
		Area: "SE3", BackfillDays: 1, Loc: loc, Source: fakeSource{},
		Now:  time.Date(2026, 12, 7, 13, 0, 0, 0, loc),
		Open: func(context.Context) (Store, error) { return st, nil },
	})
	if len(st.refreshed) != 0 {
		t.Errorf("refreshed although disabled: %v", st.refreshed)
	}
}

type fakeP1 struct {
	from, to time.Time
	hours    []p1.Hour
	err      error
}

func (f *fakeP1) HourlyKWh(_ context.Context, from, to time.Time) ([]p1.Hour, error) {
	f.from, f.to = from, to
	return f.hours, f.err
}

func runWithP1(src fakeSource, st *fakeStore, p *fakeP1) Result {
	loc, _ := time.LoadLocation(window.Zone)
	return Run(context.Background(), Config{
		Area: "SE3", BackfillDays: 1, Loc: loc, Source: src, RefreshFunction: "refresh_it",
		P1: p, ConsumptionSource: "default", P1MaxDays: 62,
		Now:  time.Date(2026, 12, 7, 13, 30, 0, 0, loc),
		Open: func(context.Context) (Store, error) { return st, nil },
	})
}

func TestRunStoresP1HoursAfterLatestProviderHour(t *testing.T) {
	provider := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	st := &fakeStore{latestProviderHour: &provider}
	p := &fakeP1{hours: []p1.Hour{{Start: provider.Add(time.Hour), KWh: 0.4}, {Start: provider.Add(2 * time.Hour), KWh: 0.6}}}
	res := runWithP1(fakeSource{}, st, p)
	if !res.Success() || res.P1HoursWritten != 2 || len(st.estimates) != 2 {
		t.Fatalf("res = %+v, estimates = %v", res, st.estimates)
	}
	// 13:30 Stockholm is 12:30 UTC, so the last complete hour ends at 12:00
	if !p.from.Equal(provider.Add(time.Hour)) || !p.to.Equal(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("queried %v..%v", p.from, p.to)
	}
}

func TestRunRefreshesForP1HoursOnly(t *testing.T) {
	st := &fakeStore{}
	p := &fakeP1{hours: []p1.Hour{{Start: time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC), KWh: 1}}}
	res := runWithP1(fakeSource{"2026-12-06": errors.New("HTTP 500"), "2026-12-07": errors.New("HTTP 500"), "2026-12-08": errors.New("HTTP 500")}, st, p)
	if res.Success() || res.IntervalsWritten != 0 || res.P1HoursWritten != 1 {
		t.Fatalf("res = %+v", res)
	}
	if len(st.refreshed) != 1 {
		t.Errorf("refreshed = %v", st.refreshed)
	}
}

func TestRunP1ErrorFailsRunButPricesAreStored(t *testing.T) {
	p := &fakeP1{err: errors.New("prometheus down")}
	st := &fakeStore{}
	res := runWithP1(fakeSource{}, st, p)
	if res.Success() || !errors.Is(res.Err, p.err) {
		t.Fatalf("res = %+v", res)
	}
	if res.IntervalsWritten == 0 || len(st.refreshed) != 1 {
		t.Errorf("prices must be stored and refreshed: %+v, %v", res, st.refreshed)
	}
}

func TestRunPriceErrorDoesNotStopP1(t *testing.T) {
	p := &fakeP1{hours: []p1.Hour{{Start: time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC), KWh: 1}}}
	res := runWithP1(fakeSource{"2026-12-07": errors.New("HTTP 500")}, &fakeStore{}, p)
	if res.Success() || res.P1HoursWritten != 1 {
		t.Errorf("res = %+v", res)
	}
}

func TestRunP1DatabaseErrorsFailRunButNotPrices(t *testing.T) {
	for name, st := range map[string]*fakeStore{
		"provider read":  {providerErr: errors.New("read failed")},
		"estimate write": {estimateErr: errors.New("write failed")},
	} {
		t.Run(name, func(t *testing.T) {
			res := runWithP1(fakeSource{}, st, &fakeP1{hours: []p1.Hour{{Start: time.Now(), KWh: 1}}})
			if res.Success() || res.IntervalsWritten == 0 || res.P1HoursWritten != 0 {
				t.Errorf("res = %+v", res)
			}
		})
	}
}

func TestRunSkipsP1WhenNothingIsMissing(t *testing.T) {
	provider := time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC)
	p := &fakeP1{err: errors.New("must not be queried")}
	res := runWithP1(fakeSource{}, &fakeStore{latestProviderHour: &provider}, p)
	if !res.Success() || res.P1HoursWritten != 0 {
		t.Errorf("res = %+v", res)
	}
}
