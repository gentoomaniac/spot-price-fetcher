package job

import (
	"context"
	"errors"
	"testing"
	"time"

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
