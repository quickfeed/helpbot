package database

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// NewGORMLogger returns a slog-based logger for GORM. A logger instance is only returned
// if the LOGDB environment variable is set to a specific level. This logger is not
// recommended for production due to the high volume of SQL queries being performed and
// the associated noise in the logs; it is mainly useful for debugging database issues.
// If LOGDB is not set, the discard logger is returned.
func NewGORMLogger(logger *slog.Logger) gormlogger.Interface {
	var level gormlogger.LogLevel
	switch os.Getenv("LOGDB") {
	default:
		return gormlogger.Discard
	case "1":
		level = gormlogger.Silent
	case "2":
		level = gormlogger.Error
	case "3":
		level = gormlogger.Warn
	case "4":
		level = gormlogger.Info
	}
	if logger == nil {
		logger = slog.Default()
	}
	return Logger{
		SlogLogger:                logger.With("logger", "gorm"),
		LogLevel:                  level,
		SlowThreshold:             100 * time.Millisecond,
		IgnoreRecordNotFoundError: false,
	}
}

// Logger adapts slog to the GORM logging interface.
type Logger struct {
	SlogLogger                *slog.Logger
	LogLevel                  gormlogger.LogLevel
	SlowThreshold             time.Duration
	IgnoreRecordNotFoundError bool
}

func (l Logger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	return Logger{
		SlogLogger:                l.SlogLogger,
		SlowThreshold:             l.SlowThreshold,
		LogLevel:                  level,
		IgnoreRecordNotFoundError: l.IgnoreRecordNotFoundError,
	}
}

func (l Logger) Info(ctx context.Context, str string, args ...interface{}) {
	if l.LogLevel < gormlogger.Info {
		return
	}
	l.logger().InfoContext(ctx, fmt.Sprintf(str, args...))
}

func (l Logger) Warn(ctx context.Context, str string, args ...interface{}) {
	if l.LogLevel < gormlogger.Warn {
		return
	}
	l.logger().WarnContext(ctx, fmt.Sprintf(str, args...))
}

func (l Logger) Error(ctx context.Context, str string, args ...interface{}) {
	if l.LogLevel < gormlogger.Error {
		return
	}
	l.logger().ErrorContext(ctx, fmt.Sprintf(str, args...))
}

func (l Logger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if l.LogLevel <= 0 {
		return
	}
	elapsed := time.Since(begin)
	var level slog.Level
	switch {
	case err != nil && l.LogLevel >= gormlogger.Error && (!l.IgnoreRecordNotFoundError || !errors.Is(err, gorm.ErrRecordNotFound)):
		level = slog.LevelError
	case l.SlowThreshold != 0 && elapsed > l.SlowThreshold && l.LogLevel >= gormlogger.Warn:
		level = slog.LevelWarn
	case l.LogLevel >= gormlogger.Info:
		level = slog.LevelInfo
	default:
		return
	}
	logger := l.logger()
	if !logger.Enabled(ctx, level) {
		return
	}
	sql, rows := fc()
	attrs := []slog.Attr{slog.Duration("elapsed", elapsed), slog.Int64("rows", rows), slog.String("sql", sql)}
	if level == slog.LevelError {
		attrs = append(attrs, slog.Any("error", err))
	}
	logger.LogAttrs(ctx, level, "trace", attrs...)
}

func (l Logger) logger() *slog.Logger {
	if l.SlogLogger == nil {
		return slog.Default()
	}
	return l.SlogLogger
}

// IndentJson returns a JSON formatted string
// with structured indents and line breaks.
func IndentJson(event interface{}) string {
	prettyJSON, err := json.MarshalIndent(event, "", "  ")
	if err != nil {
		return fmt.Sprintf("JSON error: %v", err)
	}
	return string(prettyJSON)
}
