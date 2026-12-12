# spot-price-fetcher

Loads Nord Pool day-ahead spot prices from [elprisetjustnu.se](https://www.elprisetjustnu.se/elpris-api)
into the `spot_price` table of the electricity PostgreSQL database, optionally copies the house's P1 meter
consumption from Prometheus into `consumption_estimate`, and reports every run to a
Prometheus pushgateway. Built from the go-template (kong, zerolog).

The tables belong to the electricity repo; this program neither creates nor migrates them.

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
* With `--prometheus-url` set, the run also estimates consumption from the P1 meter (see below). Both parts
  are always attempted; a failure in one fails the run (exit 1) but does not stop or undo the other.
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
| `--prometheus-url` | `SPOT_PRICE_FETCHER_PROMETHEUS_URL` | empty (P1 import disabled); production: `http://prometheus.srv.gentoomaniac.net:9090` |
| `--p1-selector` | `SPOT_PRICE_FETCHER_P1_SELECTOR` | `homewizard_total_power_import_kwh{name="P1 Meter"}` |
| `--consumption-source` | `SPOT_PRICE_FETCHER_CONSUMPTION_SOURCE` | `default` |
| `--p1-max-days` | `SPOT_PRICE_FETCHER_P1_MAX_DAYS` | `62` |
| `--http-timeout` | `SPOT_PRICE_FETCHER_HTTP_TIMEOUT` | `30s` |

The password file wins over `--db-password`. Prefer the file or the environment: a flag value shows in the process list. `--metrics-job` and `--api-url` exist (hidden) for testing.

## P1 consumption estimate

The grid provider's hourly export (`consumption`) arrives about a month late. Until then the P1 meter stands in:

* The selector is a cumulative kWh counter. The run queries Prometheus (`/api/v1/query_range`,
  `max(<selector>)`, step 3600) for the counter at every full hour; hour h's kWh is the counter at h+1h minus
  the counter at h. Hours where a boundary value is missing or the counter fell (reset, meter swap) are skipped.
* Window: from the hour after the latest `consumption.ts` of `--consumption-source` (if none: `--p1-max-days`
  back), never further back than `--p1-max-days`, through the last complete hour. Hours already estimated are
  written again, which heals gaps.
* Written to `consumption_estimate(source, ts, kwh)` on `(source, ts)`; `ts` is the hour start (UTC instant).
  Estimated hours the provider has exported meanwhile are no longer rewritten.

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
* Database privileges: `SELECT, INSERT, UPDATE` on `spot_price`; with the P1 import also `SELECT` on `consumption`
  and `SELECT, INSERT, UPDATE` on `consumption_estimate`; and the right to call the refresh function:

  ```sql
  GRANT EXECUTE ON FUNCTION electricity_refresh() TO spot_price_fetcher;
  ```
* Refresh: after at least one interval or P1 hour was written (even if another day failed), the run calls `SELECT electricity_refresh()`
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
| `electricity_fetch_p1_hours_written` | P1 hours upserted into `consumption_estimate` by this run (0 when the import is disabled). |

## Development

```
go vet ./... && go test ./...
SPOT_PRICE_FETCHER_TEST_DSN=postgresql://user:pass@host:5432/db go test ./pkg/store   # needs the spot_price, consumption and consumption_estimate tables
goreleaser build --single-target --snapshot
```

The database test is skipped when `SPOT_PRICE_FETCHER_TEST_DSN` is unset. It uses the area `ZZ_TEST` and the source `zz_test`
and deletes its rows afterwards.

## Release and Arch package

Pushing a `v*` tag runs goreleaser (see `.goreleaser.yaml`) and publishes the binary
`spot-price-fetcher_<version>_linux-amd64`. The `PKGBUILD` downloads that binary. No release
exists yet, so `sha256sums` is `SKIP`; after the first release, replace it with the sha256 of the
release binary (from the release's `sha256sums.txt`). Every later release is the same version
bump step as in run-puppet: set `pkgver`, update `sha256sums`.
