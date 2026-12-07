package window

import (
	"testing"
	"time"
)

var sto = func() *time.Location {
	l, err := time.LoadLocation(Zone)
	if err != nil {
		panic(err)
	}
	return l
}()

func day(s string) Day {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, sto)
	if err != nil {
		panic(err)
	}
	return t
}

func fmtDay(d Day) string { return d.Format(time.DateOnly) }

func TestPlanBackfillWindow(t *testing.T) {
	latest := at("2026-12-07 23:45")
	r, err := Plan(Options{Now: at("2026-12-07 14:00"), Loc: sto, BackfillDays: 3, LatestStored: &latest})
	if err != nil {
		t.Fatal(err)
	}
	if fmtDay(r.From) != "2026-12-04" || fmtDay(r.To) != "2026-12-08" || fmtDay(r.Tomorrow) != "2026-12-08" {
		t.Errorf("got %s..%s tomorrow %s", fmtDay(r.From), fmtDay(r.To), fmtDay(r.Tomorrow))
	}
	if n := len(r.Days()); n != 5 {
		t.Errorf("days = %d, want 5", n)
	}
}

func TestPlanUsesStockholmDates(t *testing.T) {
	// 23:30 UTC on the 6th is already the 7th in Stockholm.
	latest := time.Date(2026, 12, 6, 23, 30, 0, 0, time.UTC)
	now := time.Date(2026, 12, 6, 23, 30, 0, 0, time.UTC)
	r, err := Plan(Options{Now: now, Loc: sto, BackfillDays: 0, LatestStored: &latest})
	if err != nil {
		t.Fatal(err)
	}
	if fmtDay(r.From) != "2026-12-07" || fmtDay(r.To) != "2026-12-08" {
		t.Errorf("got %s..%s", fmtDay(r.From), fmtDay(r.To))
	}
}

func TestPlanEmptyTable(t *testing.T) {
	r, err := Plan(Options{Now: at("2026-12-07 14:00"), Loc: sto, BackfillDays: 3})
	if err != nil {
		t.Fatal(err)
	}
	if fmtDay(r.From) != "2026-12-04" {
		t.Errorf("from = %s", fmtDay(r.From))
	}
}

func TestPlanExplicitRange(t *testing.T) {
	from, to := day("2025-10-01"), day("2025-10-03")
	latest := at("2026-12-07 23:45")
	r, err := Plan(Options{Now: at("2026-12-07 14:00"), Loc: sto, BackfillDays: 3, LatestStored: &latest, From: &from, To: &to})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Days()) != 3 || fmtDay(r.From) != "2025-10-01" {
		t.Errorf("got %s..%s", fmtDay(r.From), fmtDay(r.To))
	}
}

func TestPlanFromOnlyRunsThroughTomorrow(t *testing.T) {
	from := day("2026-12-06")
	r, err := Plan(Options{Now: at("2026-12-07 14:00"), Loc: sto, From: &from})
	if err != nil {
		t.Fatal(err)
	}
	if fmtDay(r.To) != "2026-12-08" {
		t.Errorf("to = %s", fmtDay(r.To))
	}
}

func TestPlanFromAfterTo(t *testing.T) {
	from := day("2026-12-20")
	if _, err := Plan(Options{Now: at("2026-12-07 14:00"), Loc: sto, From: &from}); err == nil {
		t.Error("expected error")
	}
}

func TestMayBeUnpublished(t *testing.T) {
	r, _ := Plan(Options{Now: at("2026-12-07 14:00"), Loc: sto, BackfillDays: 3})
	for d, want := range map[string]bool{"2026-12-06": false, "2026-12-07": false, "2026-12-08": true, "2026-12-09": true} {
		if got := r.MayBeUnpublished(day(d)); got != want {
			t.Errorf("%s: got %v, want %v", d, got, want)
		}
	}
}

func TestDaysAcrossDSTChange(t *testing.T) {
	r := Range{From: day("2026-03-27"), To: day("2026-03-30")}
	if n := len(r.Days()); n != 4 {
		t.Errorf("days = %d, want 4", n)
	}
}
