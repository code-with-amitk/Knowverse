package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestOllamaModelInventoryReportsMissingConfiguredModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"models":[{"name":"llama3.2:latest"},{"name":"nomic-embed-text:latest"}]}`))
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	installed, missing, err := ollamaModelInventory(
		ctx, server.Client(), server.URL,
		[]string{"llama3.2", "nomic-embed-text", "missing-model"}, logger,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(installed, []string{"llama3.2:latest", "nomic-embed-text:latest"}) {
		t.Fatalf("unexpected installed models: %v", installed)
	}
	if !reflect.DeepEqual(missing, []string{"missing-model"}) {
		t.Fatalf("unexpected missing models: %v", missing)
	}

	var requestLogged, responseLogged bool
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("invalid JSON log record: %v", err)
		}
		switch record["msg"] {
		case "HTTP request sent to Ollama":
			request := record["request"].(map[string]any)
			if request["method"] != http.MethodGet || request["path"] != "/api/tags" || request["body"] != nil {
				t.Fatalf("unexpected logged request: %#v", request)
			}
			requestLogged = true
		case "HTTP response from Ollama":
			response := record["response"].(map[string]any)
			body := response["body"].(map[string]any)
			if body["models"] == nil {
				t.Fatalf("response body missing from log: %#v", response)
			}
			responseLogged = true
		}
	}
	if !requestLogged || !responseLogged {
		t.Fatalf("expected request and response logs, got: %s", logs.String())
	}
}
