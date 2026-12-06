package observability

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFileLoggerWritesStructuredRecords(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "logs", "knowverse.log")
	logger, closeLogger, err := NewLogger(LoggingConfig{
		Backend: "file", FilePath: logPath, Level: "info",
	})
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("test event", "component", "console")
	if err := closeLogger(); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(content), &record); err != nil {
		t.Fatalf("log record is not JSON: %v", err)
	}
	if record["msg"] != "test event" || record["component"] != "console" {
		t.Fatalf("unexpected log record: %v", record)
	}
}

func TestLoggingConfigRequiresValidBackendAndLevel(t *testing.T) {
	for _, config := range []LoggingConfig{
		{Backend: "remote", Level: "info"},
		{Backend: "file", Level: "info"},
		{Backend: "stdout", Level: "verbose"},
	} {
		if err := config.Validate(); err == nil {
			t.Errorf("expected invalid config to fail validation: %+v", config)
		}
	}
}
