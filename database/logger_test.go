package database

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestGORMTrace(t *testing.T) {
	queryError := errors.New("query failed")
	for _, tt := range []struct {
		name, setting, level   string
		err                    error
		slow, ignore, filtered bool
	}{
		{name: "disabled"},
		{name: "invalid", setting: "invalid"},
		{name: "silent", setting: "1", err: queryError, slow: true},
		{name: "error", setting: "2", err: queryError, level: "ERROR"},
		{name: "errors only", setting: "2", slow: true},
		{name: "slow", setting: "3", slow: true, level: "WARN"},
		{name: "normal hidden", setting: "3"},
		{name: "normal", setting: "4", level: "INFO"},
		{name: "error priority", setting: "4", err: queryError, slow: true, level: "ERROR"},
		{name: "ignored missing", setting: "2", err: gorm.ErrRecordNotFound, ignore: true},
		{name: "handler filtered", setting: "4", filtered: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LOGDB", tt.setting)
			var output bytes.Buffer
			options := &slog.HandlerOptions{}
			if tt.filtered {
				options.Level = slog.LevelError
			}
			logger := NewGORMLogger(slog.New(slog.NewJSONHandler(&output, options)).With("service", "test"))
			if tt.ignore {
				l := logger.(Logger)
				l.IgnoreRecordNotFoundError = true
				logger = l
			}
			begin := time.Now()
			if tt.slow {
				begin = begin.Add(-time.Second)
			}
			called := false
			logger.Trace(context.Background(), begin, func() (string, int64) {
				called = true
				return "SELECT 1", 1
			}, tt.err)
			if tt.level == "" {
				if called || output.Len() != 0 {
					t.Fatalf("unexpected trace: %s", &output)
				}
				return
			}
			var record map[string]any
			if err := json.Unmarshal(output.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
			if record["level"] != tt.level || record["sql"] != "SELECT 1" || record["rows"] != float64(1) || record["elapsed"] == nil || record["logger"] != "gorm" || record["service"] != "test" {
				t.Fatalf("unexpected trace labels: %v", record)
			}
			if tt.err != nil && record["error"] != tt.err.Error() {
				t.Fatalf("missing error: %v", record)
			}
		})
	}
}

func TestGORMLogMode(t *testing.T) {
	t.Setenv("LOGDB", "4")
	var output bytes.Buffer
	logger := NewGORMLogger(slog.New(slog.NewJSONHandler(&output, nil)))
	silent := logger.LogMode(gormlogger.Silent)
	ctx := context.Background()
	silent.Info(ctx, "message %s", "hidden")
	silent.Warn(ctx, "message %s", "hidden")
	silent.Error(ctx, "message %s", "hidden")
	if output.Len() != 0 {
		t.Fatalf("silent logger emitted: %s", &output)
	}
	logger.Info(ctx, "message %s", "visible")
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record["msg"] != "message visible" || record["level"] != "INFO" {
		t.Fatalf("unexpected message: %v", record)
	}
}
