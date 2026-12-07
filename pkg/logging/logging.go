package logging

import (
	"fmt"
	"io"
	"log"
	"os"
	"reflect"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
)

type Level int

const (
	Trace Level = iota
	Debug
	Info
	Warn
	Error
	Fatal
)

type LogEvent interface {
	Level() Level
	Name() string
	Version() int
}

type BaseTrace struct {
	EventName string
}

func (BaseTrace) Level() Level   { return Trace }
func (b BaseTrace) Name() string { return b.EventName }
func (BaseTrace) Version() int   { return 1 }

type BaseDebug struct {
	EventName string
}

func (BaseDebug) Level() Level   { return Debug }
func (b BaseDebug) Name() string { return b.EventName }
func (BaseDebug) Version() int   { return 1 }

type BaseInfo struct {
	EventName string
}

func (BaseInfo) Level() Level   { return Info }
func (b BaseInfo) Name() string { return b.EventName }
func (BaseInfo) Version() int   { return 1 }

type BaseWarn struct {
	EventName string
}

func (BaseWarn) Level() Level   { return Warn }
func (b BaseWarn) Name() string { return b.EventName }
func (BaseWarn) Version() int   { return 1 }

type BaseError struct {
	EventName string
}

func (BaseError) Level() Level   { return Error }
func (b BaseError) Name() string { return b.EventName }
func (BaseError) Version() int   { return 1 }

type BaseFatal struct {
	EventName string
}

func (BaseFatal) Level() Level   { return Fatal }
func (b BaseFatal) Name() string { return b.EventName }
func (BaseFatal) Version() int   { return 1 }

func Log(e LogEvent) error {
	var event *zerolog.Event
	switch e.Level() {
	case Trace:
		event = zlog.Trace()
	case Debug:
		event = zlog.Debug()
	case Info:
		event = zlog.Info()
	case Warn:
		event = zlog.Warn()
	case Error:
		event = zlog.Error()
	case Fatal:
		event = zlog.Fatal()
	default:
		return fmt.Errorf("invalid log level")
	}

	event.Str("Name", e.Name())
	event.Int("Version", e.Version())

	v := reflect.ValueOf(e)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return fmt.Errorf("not a struct")
	}

	t := v.Type()

	for i := 0; i < v.NumField(); i++ {
		f := t.Field(i)

		// Skip the embedded "Base" structs
		if f.Anonymous && (f.Name == "BaseTrace" ||
			f.Name == "BaseDebug" ||
			f.Name == "BaseInfo" ||
			f.Name == "BaseWarn" ||
			f.Name == "BaseError" ||
			f.Name == "BaseFatal") {
			continue
		}

		key := f.Name
		val := v.Field(i).Interface()
		event.Interface(key, val)
	}

	event.Send()

	return nil
}

type LoggingConfig struct {
	Verbosity int  `short:"v" help:"Increase verbosity." type:"counter"`
	Quiet     bool `short:"q" help:"Do not run upgrades." default:"false" negatable:""`
	Json      bool `help:"Log as json" default:"true" negatable:""`
	Debug     bool `help:"shortcut for -vvvv" default:"false" negatable:""`
}

func Setup(config *LoggingConfig) {
	if !config.Quiet {
		if config.Debug {
			zerolog.SetGlobalLevel(zerolog.DebugLevel)
		} else {
			zerolog.SetGlobalLevel(zerolog.Level(int(zerolog.ErrorLevel) - config.Verbosity))
		}

		if !config.Json {
			zlog.Logger = zlog.Output(zerolog.ConsoleWriter{Out: os.Stderr})
		}
	} else {
		zerolog.SetGlobalLevel(zerolog.Disabled)
		log.SetFlags(0)
		log.SetOutput(io.Discard)
	}
}
