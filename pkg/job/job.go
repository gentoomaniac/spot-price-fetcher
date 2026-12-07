package job

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/gentoomaniac/spot-price-fetcher/pkg/prices"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/window"
)

type Source interface {
	FetchDay(ctx context.Context, area string, day time.Time) ([]prices.Price, error)
}

type Store interface {
	Upsert(ctx context.Context, area string, ps []prices.Price) (int, error)
	Latest(ctx context.Context, area string) (start, end *time.Time, err error)
	Refresh(ctx context.Context, function string) error
	Close(ctx context.Context) error
}

type Config struct {
	Area         string
	BackfillDays int
	From, To     *window.Day
	Now          time.Time
	Loc          *time.Location
	// RefreshFunction is the SQL function to call after the prices are stored; empty skips the call.
	RefreshFunction string
	Source          Source
	Open            func(ctx context.Context) (Store, error)
}

type Result struct {
	Err              error
	IntervalsWritten int
	// LatestEnd is nil when it could not be read from the database.
	LatestEnd *time.Time
}

func (r Result) Success() bool { return r.Err == nil }

// Run collects every error instead of stopping, so one bad day does not block the others.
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

	// Committed days stay committed when another day failed, so refresh for them too;
	// a failing refresh fails the run but does not undo them.
	if res.IntervalsWritten > 0 && c.RefreshFunction != "" {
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
