package job

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/gentoomaniac/spot-price-fetcher/pkg/p1"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/prices"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/window"
)

type Source interface {
	FetchDay(ctx context.Context, area string, day time.Time) ([]prices.Price, error)
}

type P1Source interface {
	HourlyKWh(ctx context.Context, from, to time.Time) ([]p1.Hour, error)
}

type Store interface {
	Upsert(ctx context.Context, area string, ps []prices.Price) (int, error)
	Latest(ctx context.Context, area string) (start, end *time.Time, err error)
	LatestProviderHour(ctx context.Context, source string) (*time.Time, error)
	UpsertEstimate(ctx context.Context, source string, hours []p1.Hour) (int, error)
	Refresh(ctx context.Context, function string) error
	Close(ctx context.Context) error
}

type Config struct {
	Area         string
	BackfillDays int
	From, To     *window.Day
	Now          time.Time
	Loc          *time.Location
	// RefreshFunction is the SQL function to call after the prices or estimates are stored; empty skips the call.
	RefreshFunction string
	Source          Source
	// P1 is nil when the P1 import is disabled.
	P1 P1Source
	// ConsumptionSource names the consumption the P1 estimate stands in for.
	ConsumptionSource string
	P1MaxDays         int
	Open              func(ctx context.Context) (Store, error)
}

type Result struct {
	Err              error
	IntervalsWritten int
	P1HoursWritten   int
	// LatestEnd is nil when it could not be read from the database.
	LatestEnd *time.Time
}

func (r Result) Success() bool { return r.Err == nil }

// Run collects every error instead of stopping, so one bad day does not block the others,
// and a failing price part does not block the P1 part or the other way round.
func Run(ctx context.Context, c Config) Result {
	var res Result
	store, err := c.Open(ctx)
	if err != nil {
		res.Err = err
		return res
	}
	defer func() { _ = store.Close(ctx) }()

	var errs []error
	res.IntervalsWritten, errs = fetchAll(ctx, c, store)

	if c.P1 != nil {
		var err error
		res.P1HoursWritten, err = importP1(ctx, c, store)
		if err != nil {
			errs = append(errs, err)
		}
	}

	// Committed days and hours stay committed when another part failed, so refresh for them too;
	// a failing refresh fails the run but does not undo them.
	if res.IntervalsWritten+res.P1HoursWritten > 0 && c.RefreshFunction != "" {
		if err := store.Refresh(ctx, c.RefreshFunction); err != nil {
			errs = append(errs, err)
		}
	}

	// read after the writes, and even after failures, so the metric reflects what is stored
	if _, end, err := store.Latest(ctx, c.Area); err != nil {
		errs = append(errs, err)
	} else {
		res.LatestEnd = end
	}
	res.Err = errors.Join(errs...)
	return res
}

func fetchAll(ctx context.Context, c Config, store Store) (int, []error) {
	latest, _, err := store.Latest(ctx, c.Area)
	if err != nil {
		return 0, []error{err}
	}
	rng, err := window.Plan(window.Options{
		Now: c.Now, Loc: c.Loc, BackfillDays: c.BackfillDays, LatestStored: latest, From: c.From, To: c.To,
	})
	if err != nil {
		return 0, []error{err}
	}

	var errs []error
	written := 0
	for _, day := range rng.Days() {
		ps, err := c.Source.FetchDay(ctx, c.Area, day)
		if errors.Is(err, prices.ErrNotPublished) && rng.MayBeUnpublished(day) {
			log.Info().Str("day", day.Format(time.DateOnly)).Msg("prices not published yet")
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", day.Format(time.DateOnly), err))
			continue
		}
		n, err := store.Upsert(ctx, c.Area, ps)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", day.Format(time.DateOnly), err))
			continue
		}
		written += n
		log.Debug().Str("day", day.Format(time.DateOnly)).Int("intervals", n).Msg("day stored")
	}
	return written, errs
}

// importP1 estimates the hours the grid provider has not exported yet from the P1 meter.
func importP1(ctx context.Context, c Config, store Store) (int, error) {
	latestProviderHour, err := store.LatestProviderHour(ctx, c.ConsumptionSource)
	if err != nil {
		return 0, err
	}
	from, to := p1.Window(c.Now, latestProviderHour, c.P1MaxDays)
	if !from.Before(to) {
		log.Info().Msg("no hours to estimate from the P1 meter")
		return 0, nil
	}
	hours, err := c.P1.HourlyKWh(ctx, from, to)
	if err != nil {
		return 0, err
	}
	n, err := store.UpsertEstimate(ctx, c.ConsumptionSource, hours)
	if err != nil {
		return 0, err
	}
	log.Info().Time("from", from).Time("to", to).Int("hours", n).Msg("P1 hours stored")
	return n, nil
}
