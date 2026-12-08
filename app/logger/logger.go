// Package logger builds the slog loggers of the application.
package logger

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/phsym/console-slog"
	slogformatter "github.com/samber/slog-formatter"
)

// GetLogLevel parses a log level name, case-insensitively: DEBUG, WARN, ERROR (or ERR); anything else is Info.
func GetLogLevel(in string) slog.Level {
	in = strings.ToUpper(in)
	switch in {
	case "DEBUG":
		return slog.LevelDebug
	case "WARN":
		return slog.LevelWarn
	case "ERROR", "ERR":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// GetDefault returns a logger that writes to stdout at the given level: colored console output on a terminal,
// JSON otherwise, with the record time and time attributes in UTC; a time nested in a struct, pointer, slice or map
// keeps its own zone (see newJSONHandler).
func GetDefault(level slog.Level) (*slog.Logger, error) {
	useTty := isatty.IsTerminal(os.Stdout.Fd()) || isatty.IsCygwinTerminal(os.Stdout.Fd())

	var defaultHandler slog.Handler
	if useTty {
		consoleHan := console.NewHandler(os.Stdout, &console.HandlerOptions{
			Level: level,
			// AddSource:  true,
			TimeFormat: time.Kitchen,
		})

		// formatters
		var fmts []slogformatter.Formatter
		// print error staktrace
		errFmt := slogformatter.ErrorFormatter("error")
		fmts = append(fmts, errFmt)

		// Print time.Time in other format
		timeFmt := slogformatter.TimeFormatter(time.RFC3339, time.Now().Location())
		fmts = append(fmts, timeFmt)

		defaultHandler = slogformatter.NewFormatterHandler(fmts...)(consoleHan)
	} else {
		defaultHandler = newJSONHandler(os.Stdout, level)
	}
	logger := slog.New(defaultHandler)
	return logger, nil
}

// newJSONHandler returns a handler that writes JSON records to w at the given level, with the times of attributes in
// UTC and RFC 3339 with nanoseconds: ReplaceAttr turns every attribute whose value is a time into that string,
// whatever its key or group, the record time and a time a slog.LogValuer resolves to included. A time nested in a
// struct, pointer, slice or map value is not an attribute of its own: encoding/json writes it with its own zone. It
// formats the string itself, because the JSON handler writes a time.Time whose year is outside [0,9999] as an error
// instead of the time.
func newJSONHandler(w io.Writer, level slog.Level) slog.Handler {
	return slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Value.Kind() == slog.KindTime {
				return slog.String(a.Key, a.Value.Time().UTC().Format(time.RFC3339Nano))
			}
			return a
		},
	})
}

// SilentLogger returns a logger that does not write any output.
func SilentLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{}))
}
