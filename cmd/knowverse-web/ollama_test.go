package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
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
	installed, missing, err := ollamaModelInventory(
		ctx, server.Client(), server.URL,
		[]string{"llama3.2", "nomic-embed-text", "missing-model"},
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
}
