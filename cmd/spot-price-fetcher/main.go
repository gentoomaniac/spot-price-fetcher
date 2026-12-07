package main

import (
	"context"
	"net/http"
	"os"
	"time"
	_ "time/tzdata"

	"github.com/alecthomas/kong"
	"github.com/rs/zerolog/log"

	gocli "github.com/gentoomaniac/spot-price-fetcher/pkg/cli"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/job"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/logging"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/metrics"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/prices"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/store"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/window"
)

var (
	version = "unknown"
	commit  = "unknown"
	binName = "unknown"
	builtBy = "unknown"
	date    = "unknown"
)

type dateFlag struct{ day *window.Day }

func (d *dateFlag) UnmarshalText(b []byte) error {
	t, err := time.Parse(time.DateOnly, string(b))
	if err != nil {
		return err
	}
	d.day = &t
	return nil
}

var cli struct {
	logging.LoggingConfig

	Area            string        `help:"Price area." default:"SE3" env:"SPOT_PRICE_FETCHER_AREA"`
	BackfillDays    int           `help:"Days before the latest stored day to fetch again, to heal gaps and corrections." default:"3" env:"SPOT_PRICE_FETCHER_BACKFILL_DAYS"`
	From            dateFlag      `help:"First day (YYYY-MM-DD) for a manual backfill; the run then goes through tomorrow unless --to is set."`
	To              dateFlag      `help:"Last day (YYYY-MM-DD), inclusive."`
	DBDSN           string        `name:"db-dsn" help:"PostgreSQL DSN without password; PG* variables fill gaps." env:"SPOT_PRICE_FETCHER_DB_DSN"`
	DBPassword      string        `name:"db-password" help:"Database password." env:"SPOT_PRICE_FETCHER_DB_PASSWORD,PGPASSWORD"`
	DBPasswordFile  string        `name:"db-password-file" help:"File with the database password; wins over --db-password." type:"path" env:"SPOT_PRICE_FETCHER_DB_PASSWORD_FILE"`
	RefreshFunction string        `name:"refresh-function" help:"SQL function to call after the prices are stored, e.g. to refresh materialized views; empty disables the call." default:"electricity_refresh" env:"SPOT_PRICE_FETCHER_REFRESH_FUNCTION"`
	PushgatewayURL  string        `name:"pushgateway-url" help:"Prometheus pushgateway URL; empty disables pushing." env:"SPOT_PRICE_FETCHER_PUSHGATEWAY_URL"`
	HTTPTimeout     time.Duration `name:"http-timeout" help:"Timeout per HTTP request." default:"30s" env:"SPOT_PRICE_FETCHER_HTTP_TIMEOUT"`
	MetricsJob      string        `name:"metrics-job" help:"Pushgateway job name." default:"${defaultJob}" hidden:"" env:"SPOT_PRICE_FETCHER_METRICS_JOB"`
	APIURL          string        `name:"api-url" help:"Price API base URL." default:"${defaultAPIURL}" hidden:"" env:"SPOT_PRICE_FETCHER_API_URL"`

	Version gocli.VersionFlag `short:"V" help:"Display version."`
}

func main() {
	ctx := kong.Parse(&cli, kong.UsageOnError(), kong.Vars{
		"version":       version,
		"commit":        commit,
		"binName":       binName,
		"builtBy":       builtBy,
		"date":          date,
		"defaultJob":    metrics.DefaultJob,
		"defaultAPIURL": prices.DefaultBaseURL,
	})
	logging.Setup(&cli.LoggingConfig)

	if cli.RefreshFunction != "" {
		ctx.FatalIfErrorf(store.ValidateFunctionName(cli.RefreshFunction))
	}

	loc, err := time.LoadLocation(window.Zone)
	ctx.FatalIfErrorf(err)

	bg := context.Background()
	now := time.Now()
	res := job.Run(bg, job.Config{
		Area:            cli.Area,
		BackfillDays:    cli.BackfillDays,
		From:            cli.From.day,
		To:              cli.To.day,
		Now:             now,
		Loc:             loc,
		RefreshFunction: cli.RefreshFunction,
		Source:          &prices.Client{HTTP: &http.Client{Timeout: cli.HTTPTimeout}, BaseURL: cli.APIURL},
		Open: func(ctx context.Context) (job.Store, error) {
			return store.Connect(ctx, cli.DBDSN, cli.DBPassword, cli.DBPasswordFile)
		},
	})

	if res.Err != nil {
		log.Error().Err(res.Err).Msg("fetching prices failed")
	}
	e := log.Info().Int("intervals_written", res.IntervalsWritten).Bool("success", res.Success())
	if res.LatestEnd != nil {
		e = e.Time("latest_end", *res.LatestEnd)
	}
	e.Msg("run finished")

	if cli.PushgatewayURL != "" {
		pushCtx, cancel := context.WithTimeout(bg, cli.HTTPTimeout)
		err := metrics.Push(pushCtx, cli.PushgatewayURL, cli.MetricsJob, metrics.Report{
			Area:             cli.Area,
			Success:          res.Success(),
			IntervalsWritten: res.IntervalsWritten,
			LatestEnd:        res.LatestEnd,
			Now:              now,
		})
		cancel()
		if err != nil {
			log.Error().Err(err).Msg("pushing metrics failed")
		}
	}

	if !res.Success() {
		os.Exit(1)
	}
}
