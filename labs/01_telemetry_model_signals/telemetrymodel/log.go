package telemetrymodel

import (
	"errors"
	"strings"
)

var (
	ErrEmptyLogBody    = errors.New("log message/body cannot be empty")
	ErrInvalidLogLevel = errors.New("invalid log level")
)

type LogLevel int

const (
	LogLevelTrace LogLevel = iota + 1
	LogLevelDebug
	LogLevelInfo
	LogLevelWarn
	LogLevelError
	LogLevelFatal
)

func (l LogLevel) String() string {
	switch l {
	case LogLevelTrace:
		return "TRACE"
	case LogLevelDebug:
		return "DEBUG"
	case LogLevelInfo:
		return "INFO"
	case LogLevelWarn:
		return "WARN"
	case LogLevelError:
		return "ERROR"
	case LogLevelFatal:
		return "FATAL"
	default:
		return "UNKNOWN"
	}
}

type LogPayload struct {
	level       LogLevel
	body        string
	initialized bool
}

func NewLogPayload(level LogLevel, body string) (LogPayload, error) {
	if level < LogLevelTrace || level > LogLevelFatal {
		return LogPayload{}, ErrInvalidLogLevel
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return LogPayload{}, ErrEmptyLogBody
	}
	return LogPayload{
		level:       level,
		body:        body,
		initialized: true,
	}, nil
}

func (l LogPayload) IsValid() bool {
	return l.initialized && l.body != "" && l.level >= LogLevelTrace && l.level <= LogLevelFatal
}

func (l LogPayload) Level() LogLevel {
	return l.level
}

func (l LogPayload) Body() string {
	return l.body
}
