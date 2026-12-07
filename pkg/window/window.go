package window

import (
	"fmt"
	"time"
)

const Zone = "Europe/Stockholm"

// Day is a calendar date held as midnight UTC, so arithmetic and formatting ignore DST.
type Day = time.Time

func DayOf(t time.Time, loc *time.Location) Day {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

type Options struct {
	Now          time.Time
	Loc          *time.Location
	BackfillDays int
	// LatestStored is nil when the area has no rows yet.
	LatestStored *time.Time
	// From and To override the default window when set.
	From, To *Day
}

type Range struct {
	From, To Day
	// Tomorrow is the first day whose prices may legitimately be unpublished.
	Tomorrow Day
}

func Plan(o Options) (Range, error) {
	today := DayOf(o.Now, o.Loc)
	r := Range{Tomorrow: today.AddDate(0, 0, 1)}
	r.To = r.Tomorrow
	if o.To != nil {
		r.To = *o.To
	}
	switch {
	case o.From != nil:
		r.From = *o.From
	case o.LatestStored != nil:
		r.From = DayOf(*o.LatestStored, o.Loc).AddDate(0, 0, -o.BackfillDays)
	default:
		r.From = today.AddDate(0, 0, -o.BackfillDays)
	}
	if r.From.After(r.To) {
		return Range{}, fmt.Errorf("from %s is after to %s", r.From.Format(time.DateOnly), r.To.Format(time.DateOnly))
	}
	return r, nil
}

func (r Range) Days() []Day {
	var days []Day
	for d := r.From; !d.After(r.To); d = d.AddDate(0, 0, 1) {
		days = append(days, d)
	}
	return days
}

// MayBeUnpublished reports whether a 404 for day is expected rather than a failure.
func (r Range) MayBeUnpublished(day Day) bool {
	return !day.Before(r.Tomorrow)
}
