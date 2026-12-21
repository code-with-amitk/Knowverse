package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

func ollamaModelInventory(ctx context.Context, client *http.Client, baseURL string, configured []string, logger *slog.Logger) ([]string, []string, error) {

	logger.Debug("Ollama base URL", "url", baseURL)
	// Create HTTP request to the /api/tags endpoint of ollama to get the list of installed models
	request, err := http.NewRequestWithContext(
		ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/api/tags", nil,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create Ollama model inventory request: %w", err)
	}

	logger.Debug("HTTP request sent to Ollama",
		slog.Group("request",
			"method", request.Method,
			"path", request.URL.RequestURI(),
			"headers", headersForLogging(request.Header),
			"body", nil,
		),
	)
	response, err := client.Do(request)
	if err != nil {
		return nil, nil, fmt.Errorf("request Ollama model inventory: %w", err)
	}

	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, nil, fmt.Errorf("read Ollama model inventory response: %w", err)
	}
	logger.Debug("HTTP response from Ollama",
		slog.Group("response",
			"status", response.Status,
			"headers", headersForLogging(response.Header),
			"body", httpBodyForLogging(responseBody),
		),
	)
	if response.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("Ollama model inventory returned HTTP %d", response.StatusCode)
	}
	var result struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(responseBody, &result); err != nil {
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
	// logger.Debug("Models ",
	// 	"installed: ", installed,
	// 	"Missing", missing)
	return installed, missing, nil
}

func normalizeOllamaModelName(name string) string {
	return strings.TrimSuffix(name, ":latest")
}

func headersForLogging(headers http.Header) map[string][]string {
	logHeaders := make(map[string][]string, len(headers))
	for name, values := range headers {
		switch {
		case strings.EqualFold(name, "Authorization"),
			strings.EqualFold(name, "Proxy-Authorization"),
			strings.EqualFold(name, "Cookie"),
			strings.EqualFold(name, "Set-Cookie"):
			logHeaders[name] = []string{"[REDACTED]"}
		default:
			logHeaders[name] = values
		}
	}
	return logHeaders
}

func httpBodyForLogging(body []byte) any {
	if json.Valid(body) {
		return json.RawMessage(bytes.Clone(body))
	}
	return string(body)
}
