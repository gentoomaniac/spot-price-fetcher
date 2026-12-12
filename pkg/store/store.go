package store

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/gentoomaniac/spot-price-fetcher/pkg/p1"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/prices"
)

const upsertSQL = `
INSERT INTO spot_price (area, ts_start, ts_end, ore_per_kwh) VALUES ($1, $2, $3, $4)
ON CONFLICT (area, ts_start) DO UPDATE SET ts_end = excluded.ts_end, ore_per_kwh = excluded.ore_per_kwh`

const upsertEstimateSQL = `
INSERT INTO consumption_estimate (source, ts, kwh) VALUES ($1, $2, $3)
ON CONFLICT (source, ts) DO UPDATE SET kwh = excluded.kwh`

// plainIdentifier is what a refresh function name may look like; anything else is refused instead of quoted.
var plainIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ValidateFunctionName lets the caller reject a bad refresh function name before doing any work.
func ValidateFunctionName(name string) error {
	if !plainIdentifier.MatchString(name) {
		return fmt.Errorf("refresh function %q is not a plain SQL identifier", name)
	}
	return nil
}

type Store struct {
	conn *pgx.Conn
}

// Connect uses dsn (libpq PG* environment variables fill gaps); a password file wins over password.
func Connect(ctx context.Context, dsn, password, passwordFile string) (*Store, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parsing database DSN: %w", err)
	}
	switch {
	case passwordFile != "":
		b, err := os.ReadFile(passwordFile)
		if err != nil {
			return nil, fmt.Errorf("reading database password: %w", err)
		}
		cfg.Password = strings.TrimRight(string(b), "\r\n")
	case password != "":
		cfg.Password = password
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connecting to database: %w", err)
	}
	return &Store{conn: conn}, nil
}

func (s *Store) Close(ctx context.Context) error { return s.conn.Close(ctx) }

// Upsert returns the number of intervals written.
func (s *Store) Upsert(ctx context.Context, area string, ps []prices.Price) (int, error) {
	if len(ps) == 0 {
		return 0, nil
	}
	tx, err := s.conn.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	batch := &pgx.Batch{}
	for _, p := range ps {
		batch.Queue(upsertSQL, area, p.Start, p.End, p.OrePerKWh)
	}
	results := tx.SendBatch(ctx, batch)
	written := 0
	for range ps {
		tag, err := results.Exec()
		if err != nil {
			_ = results.Close()
			return 0, fmt.Errorf("upserting prices: %w", err)
		}
		written += int(tag.RowsAffected())
	}
	if err := results.Close(); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return written, nil
}

// Latest returns the newest stored interval start and end for the area, or nil times if there are none.
func (s *Store) Latest(ctx context.Context, area string) (start, end *time.Time, err error) {
	err = s.conn.QueryRow(ctx,
		`SELECT max(ts_start), max(ts_end) FROM spot_price WHERE area = $1`, area).Scan(&start, &end)
	if err != nil {
		return nil, nil, fmt.Errorf("reading latest stored price: %w", err)
	}
	return start, end, nil
}

// LatestProviderHour returns the newest hour start the grid provider exported for the source, or nil if there is none.
func (s *Store) LatestProviderHour(ctx context.Context, source string) (*time.Time, error) {
	var latest *time.Time
	err := s.conn.QueryRow(ctx, `SELECT max(ts) FROM consumption WHERE source = $1`, source).Scan(&latest)
	if err != nil {
		return nil, fmt.Errorf("reading latest provider consumption: %w", err)
	}
	return latest, nil
}

// UpsertEstimate returns the number of hours written.
func (s *Store) UpsertEstimate(ctx context.Context, source string, hours []p1.Hour) (int, error) {
	if len(hours) == 0 {
		return 0, nil
	}
	tx, err := s.conn.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	batch := &pgx.Batch{}
	for _, h := range hours {
		batch.Queue(upsertEstimateSQL, source, h.Start, h.KWh)
	}
	results := tx.SendBatch(ctx, batch)
	written := 0
	for range hours {
		tag, err := results.Exec()
		if err != nil {
			_ = results.Close()
			return 0, fmt.Errorf("upserting consumption estimate: %w", err)
		}
		written += int(tag.RowsAffected())
	}
	if err := results.Close(); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return written, nil
}

// Refresh calls the argument-less SQL function, e.g. one that refreshes materialized views.
func (s *Store) Refresh(ctx context.Context, function string) error {
	if err := ValidateFunctionName(function); err != nil {
		return err
	}
	if _, err := s.conn.Exec(ctx, "SELECT "+pgx.Identifier{function}.Sanitize()+"()"); err != nil {
		return fmt.Errorf("calling %s(): %w", function, err)
	}
	return nil
}
