# spot-price-fetcher

Loads Nord Pool day-ahead spot prices from [elprisetjustnu.se](https://www.elprisetjustnu.se/elpris-api)
into the `spot_price` table of the electricity PostgreSQL database and reports every run to a
Prometheus pushgateway. Built from the go-template (kong, zerolog).

The table belongs to the electricity repo; this program neither creates nor migrates it.

## What a run does

* Fetches `https://www.elprisetjustnu.se/api/v1/prices/{YYYY}/{MM}-{DD}_{AREA}.json` per day
  (hourly before 2025-10-01, 15-minute since) and upserts into
  `spot_price(area, ts_start, ts_end, ore_per_kwh)` on `(area, ts_start)`. Prices are stored as öre/kWh.
* Default window, in Europe/Stockholm dates: from the latest stored day minus `--backfill-days`
  (default 3, heals gaps and corrections) through tomorrow. With an empty table it starts
  `--backfill-days` before today; use `--from` for the initial load.
* `--from YYYY-MM-DD` / `--to YYYY-MM-DD` override the window for manual backfills.
* A 404 for tomorrow is normal before about 13:00 CET and is skipped. A 404 for today or
  earlier, any other HTTP, parse or database error fails the run (exit 1). All days are still
  attempted. A failing metrics push is logged only and does not change the exit code.
* A 200 response with `[]` counts as success with 0 intervals; the stale-price alert still catches
  that through `latest_end`.
* Info logs need `-vv`; errors are always logged.

## Configuration

| Flag | Env | Default |
| --- | --- | --- |
| `--area` | `SPOT_PRICE_FETCHER_AREA` | `SE3` |
| `--backfill-days` | `SPOT_PRICE_FETCHER_BACKFILL_DAYS` | `3` |
| `--db-dsn` | `SPOT_PRICE_FETCHER_DB_DSN` | empty (libpq `PG*` variables fill gaps) |
| `--db-password-file` | `SPOT_PRICE_FETCHER_DB_PASSWORD_FILE` | |
| `--db-password` | `SPOT_PRICE_FETCHER_DB_PASSWORD`, `PGPASSWORD` | |
| `--pushgateway-url` | `SPOT_PRICE_FETCHER_PUSHGATEWAY_URL` | empty (push disabled) |
| `--http-timeout` | `SPOT_PRICE_FETCHER_HTTP_TIMEOUT` | `30s` |

The password file wins over `--db-password`. Prefer the file or the environment: a flag value shows in the process list. `--metrics-job` and `--api-url` exist (hidden) for testing.

## Running from a systemd timer

Not shipped here; the units are set up through Puppet. A timer needs:

* Command, with the password in a file readable by the service user:

  ```
  spot-price-fetcher -vv \
    --db-dsn postgresql://electricity@db-host:5432/electricity \
    --db-password-file /etc/spot-price-fetcher/db-password \
    --pushgateway-url https://pushgateway.srv.gentoomaniac.net
  ```

  or the same through the `SPOT_PRICE_FETCHER_*` environment variables.
* Times: production runs at 11:00 and 16:00 Europe/Stockholm. Tomorrow's prices appear around
  13:00 CET, so the 11:00 run only refreshes recent days and the 16:00 run gets tomorrow.
  `Persistent=true`, e.g. `OnCalendar=*-*-* 11,16:00:00 Europe/Stockholm`.
* Database privileges: `SELECT, INSERT, UPDATE` on `spot_price`, and the right to call the refresh function:

  ```sql
  GRANT EXECUTE ON FUNCTION electricity_refresh() TO spot_price_fetcher;
  ```
* Refresh: after at least one interval was written (even if another day failed), the run calls `SELECT electricity_refresh()`
  (an upsert that changes nothing still counts, so the timer also refreshes the materialized views periodically).
  `--refresh-function` / `SPOT_PRICE_FETCHER_REFRESH_FUNCTION` names another function (a plain SQL
  identifier, no arguments; checked at startup); an empty value disables the call. If it fails, the run fails like any
  other error (exit 1, `success` 0), but the stored prices stay committed.

## Metrics

Pushed with POST to `/metrics/job/electricity_fetch_prices/area/<AREA>`; all gauges.

| Metric | Meaning |
| --- | --- |
| `electricity_spot_price_latest_end_timestamp_seconds` | End of the latest stored interval, read from the DB after the run (also after a failed one). Omitted if the DB is unreachable. The Grafana alert uses this one. |
| `electricity_fetch_prices_last_run_timestamp_seconds` | Start time of the run. |
| `electricity_fetch_prices_last_success_timestamp_seconds` | Only pushed on success, so a failed run leaves the previous value. |
| `electricity_fetch_prices_success` | 1 or 0. |
| `electricity_fetch_prices_intervals_written` | Intervals upserted by this run. |

## Development

```
go vet ./... && go test ./...
SPOT_PRICE_FETCHER_TEST_DSN=postgresql://user:pass@host:5432/db go test ./pkg/store   # needs the spot_price table
goreleaser build --single-target --snapshot
```

The database test is skipped when `SPOT_PRICE_FETCHER_TEST_DSN` is unset. It uses the area `ZZ_TEST`
and deletes its rows afterwards.

## Release and Arch package

Pushing a `v*` tag runs goreleaser (see `.goreleaser.yaml`) and publishes the binary
`spot-price-fetcher_<version>_linux-amd64`. The `PKGBUILD` downloads that binary. No release
exists yet, so `sha256sums` is `SKIP`; after the first release, replace it with the sha256 of the
release binary (from the release's `sha256sums.txt`). Every later release is the same version
bump step as in run-puppet: set `pkgver`, update `sha256sums`.
