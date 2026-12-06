package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func ollamaModelInventory(ctx context.Context, client *http.Client, baseURL string, configured []string) ([]string, []string, error) {
	request, err := http.NewRequestWithContext(
		ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/api/tags", nil,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create Ollama model inventory request: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, nil, fmt.Errorf("request Ollama model inventory: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("Ollama model inventory returned HTTP %d", response.StatusCode)
	}
	var result struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil {
		return nil, nil, fmt.Errorf("decode Ollama model inventory: %w", err)
	}
	installed := make([]string, 0, len(result.Models))
	installedSet := make(map[string]struct{}, len(result.Models))
	for _, model := range result.Models {
		installed = append(installed, model.Name)
		installedSet[normalizeOllamaModelName(model.Name)] = struct{}{}
	}
	missing := make([]string, 0)
	for _, model := range configured {
		if _, ok := installedSet[normalizeOllamaModelName(model)]; !ok {
			missing = append(missing, model)
		}
	}
	return installed, missing, nil
}

func normalizeOllamaModelName(name string) string {
	return strings.TrimSuffix(name, ":latest")
}
