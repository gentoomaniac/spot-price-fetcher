package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/gentoomaniac/spot-price-fetcher/pkg/p1"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/prices"
)

func TestStore(t *testing.T) {
	dsn := os.Getenv("SPOT_PRICE_FETCHER_TEST_DSN")
	if dsn == "" {
		t.Skip("SPOT_PRICE_FETCHER_TEST_DSN not set")
	}
	ctx := context.Background()
	s, err := Connect(ctx, dsn, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(ctx)

	const area = "ZZ_TEST"
	cleanup := func() { _, _ = s.conn.Exec(ctx, `DELETE FROM spot_price WHERE area = $1`, area) }
	cleanup()
	defer cleanup()

	t0 := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	ps := []prices.Price{
		{Start: t0, End: t0.Add(15 * time.Minute), OrePerKWh: 10.5},
		{Start: t0.Add(15 * time.Minute), End: t0.Add(30 * time.Minute), OrePerKWh: 11.25},
	}
	if _, start, err := s.Latest(ctx, area); err != nil || start != nil {
		t.Fatalf("empty latest: %v, %v", start, err)
	}
	if n, err := s.Upsert(ctx, area, ps); err != nil || n != 2 {
		t.Fatalf("insert: n=%d err=%v", n, err)
	}

	ps[1].OrePerKWh = 99
	if n, err := s.Upsert(ctx, area, ps); err != nil || n != 2 {
		t.Fatalf("update: n=%d err=%v", n, err)
	}
	var count int
	var ore float64
	if err := s.conn.QueryRow(ctx, `SELECT count(*), max(ore_per_kwh) FROM spot_price WHERE area = $1`, area).Scan(&count, &ore); err != nil {
		t.Fatal(err)
	}
	if count != 2 || ore != 99 {
		t.Errorf("count=%d max=%v, want 2 and 99", count, ore)
	}

	start, end, err := s.Latest(ctx, area)
	if err != nil {
		t.Fatal(err)
	}
	if !start.Equal(t0.Add(15*time.Minute)) || !end.Equal(t0.Add(30*time.Minute)) {
		t.Errorf("latest = %v / %v", start, end)
	}
}

func TestEstimate(t *testing.T) {
	dsn := os.Getenv("SPOT_PRICE_FETCHER_TEST_DSN")
	if dsn == "" {
		t.Skip("SPOT_PRICE_FETCHER_TEST_DSN not set")
	}
	ctx := context.Background()
	s, err := Connect(ctx, dsn, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(ctx)

	const source = "zz_test"
	cleanup := func() {
		_, _ = s.conn.Exec(ctx, `DELETE FROM consumption WHERE source = $1`, source)
		_, _ = s.conn.Exec(ctx, `DELETE FROM consumption_estimate WHERE source = $1`, source)
	}
	cleanup()
	defer cleanup()

	t0 := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if latest, err := s.LatestProviderHour(ctx, source); err != nil || latest != nil {
		t.Fatalf("empty latest: %v, %v", latest, err)
	}
	if _, err := s.conn.Exec(ctx, `INSERT INTO consumption (source, ts, kwh) VALUES ($1, $2, 1), ($1, $3, 2)`,
		source, t0, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if latest, err := s.LatestProviderHour(ctx, source); err != nil || !latest.Equal(t0.Add(time.Hour)) {
		t.Fatalf("latest = %v, %v", latest, err)
	}

	hours := []p1.Hour{{Start: t0, KWh: 0.5}, {Start: t0.Add(time.Hour), KWh: 0.75}}
	if n, err := s.UpsertEstimate(ctx, source, hours); err != nil || n != 2 {
		t.Fatalf("insert: n=%d err=%v", n, err)
	}
	hours[1].KWh = 9
	if n, err := s.UpsertEstimate(ctx, source, hours); err != nil || n != 2 {
		t.Fatalf("update: n=%d err=%v", n, err)
	}
	var count int
	var kwh float64
	if err := s.conn.QueryRow(ctx, `SELECT count(*), max(kwh) FROM consumption_estimate WHERE source = $1`, source).Scan(&count, &kwh); err != nil {
		t.Fatal(err)
	}
	if count != 2 || kwh != 9 {
		t.Errorf("count=%d max=%v, want 2 and 9", count, kwh)
	}
}

func TestConnectPasswordFileMissing(t *testing.T) {
	if _, err := Connect(context.Background(), "postgresql://u@127.0.0.1:1/db", "", "/nonexistent"); err == nil {
		t.Error("expected error")
	}
}

func TestRefresh(t *testing.T) {
	dsn := os.Getenv("SPOT_PRICE_FETCHER_TEST_DSN")
	if dsn == "" {
		t.Skip("SPOT_PRICE_FETCHER_TEST_DSN not set")
	}
	ctx := context.Background()
	s, err := Connect(ctx, dsn, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(ctx)

	_, err = s.conn.Exec(ctx, `
		CREATE FUNCTION test_refresh_ok() RETURNS void LANGUAGE sql AS 'SELECT';
		CREATE FUNCTION test_refresh_fails() RETURNS void LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''boom''; END'`)
	if err != nil {
		t.Fatal(err)
	}
	defer s.conn.Exec(ctx, `DROP FUNCTION test_refresh_ok(); DROP FUNCTION test_refresh_fails()`)

	if err := s.Refresh(ctx, "test_refresh_ok"); err != nil {
		t.Errorf("stub refresh: %v", err)
	}
	if err := s.Refresh(ctx, "test_refresh_fails"); err == nil {
		t.Error("a failing function must return an error")
	}
	if err := s.Refresh(ctx, "test_refresh_missing"); err == nil {
		t.Error("a missing function must return an error")
	}
	for _, bad := range []string{"", "a; DROP TABLE spot_price", "a.b", `"a"`} {
		if err := s.Refresh(ctx, bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}
