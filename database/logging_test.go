package database

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/Raytar/helpbot/models"
)

func TestStructuredLogging(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil)).With("service", "test")
	db, err := OpenDatabase(":memory:", logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.GetCourse(&models.Course{GuildID: "missing"}); err == nil {
		t.Fatal("expected missing course error")
	}
	decoder := json.NewDecoder(&output)
	var record map[string]any
	for decoder.More() {
		if err := decoder.Decode(&record); err != nil {
			t.Fatal(err)
		}
		if record["service"] != "test" || record["component"] != "database" || record["level"] != "ERROR" {
			t.Fatalf("missing logging labels: %v", record)
		}
		if record["msg"] == "Failed to get course from DB" {
			if record["error"] == nil || record["error"] == "" {
				t.Fatalf("missing structured error: %v", record)
			}
			return
		}
	}
	t.Fatal("expected course error log")
}
