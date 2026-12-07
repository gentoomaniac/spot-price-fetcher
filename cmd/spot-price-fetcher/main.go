package main

import (
	"fmt"

	"github.com/alecthomas/kong"

	gocli "github.com/gentoomaniac/spot-price-fetcher/pkg/cli"
	"github.com/gentoomaniac/spot-price-fetcher/pkg/logging"
)

var (
	version = "unknown"
	commit  = "unknown"
	binName = "unknown"
	builtBy = "unknown"
	date    = "unknown"
)

type HelloWorldLog struct {
	logging.BaseInfo

	Foo string
	Bar string
}

func NewHelloLog(hello string, world string) HelloWorldLog {
	return HelloWorldLog{
		BaseInfo: logging.BaseInfo{EventName: "HELLO_WORLD"},
		Foo:      hello,
		Bar:      world,
	}
}

var cli struct {
	logging.LoggingConfig

	Version gocli.VersionFlag `short:"V" help:"Display version."`
}

func main() {
	ctx := kong.Parse(&cli, kong.UsageOnError(), kong.Vars{
		"version": version,
		"commit":  commit,
		"binName": binName,
		"builtBy": builtBy,
		"date":    date,
	})
	logging.Setup(&cli.LoggingConfig)

	log := NewHelloLog("Hello", "World")
	if err := logging.Log(log); err != nil {
		fmt.Printf("logging failed: %v", err)
		ctx.Exit(1)
	}

	ctx.Exit(0)
}
