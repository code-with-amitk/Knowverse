// Package models defines provider-neutral model contracts and local Ollama defaults.
package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var ErrProviderNotConfigured = errors.New("model provider is not configured")

type Usage struct {
	InputTokens  int
	OutputTokens int
	Latency      time.Duration
	Provider     string
	Model        string
}

// https://code-with-amitk.github.io/Languages/Programming/Go/Types.html#interface
/*
How interfaces are related?
// 1. Data Structs
struct Usage {};
struct Config {};

// 2. Interfaces (Abstract Classes with Pure Virtual Functions)
class EmbeddingProvider {};
class GenerationProvider {};

// Provider combines both interfaces via Multiple Inheritance
class Provider : public EmbeddingProvider, public GenerationProvider {};

// 3. Derived Concrete Classes (Implementing the interface)
class Ollama : public IProvider {};
class Anthropic : public IProvider {};

// 4. Polymorphic Factory Function
std::unique_ptr<IProvider> NewProvider(const Config& config) {}
*/
type EmbeddingProvider interface {
	Embed(context.Context, string) ([]float64, Usage, error)
}

type GenerationProvider interface {
	Generate(context.Context, string, string) (string, Usage, error)
}

type Provider interface {
	EmbeddingProvider
	GenerationProvider
}

type Config struct {
	Provider          string
	Model             string
	EmbeddingModel    string
	BaseURL           string
	EmbeddingBaseURL  string
	ExternalAllowed   bool
	ExternalAPIKeyEnv string
	Timeout           time.Duration
	Logger            *slog.Logger `json:"-"`
}

func DefaultConfig() Config {
	return Config{
		Provider:       "ollama",
		Model:          "llama3.2",
		EmbeddingModel: "nomic-embed-text",
		BaseURL:        "http://127.0.0.1:11434",
		Timeout:        60 * time.Second,
	}
}

func normalizeConfigLogger(config Config) Config {
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	return config
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.Provider) == "" || strings.TrimSpace(c.Model) == "" ||
		strings.TrimSpace(c.EmbeddingModel) == "" {
		return ErrProviderNotConfigured
	}
	if c.Provider != "ollama" && !c.ExternalAllowed {
		return errors.New("external model provider requires explicit workspace approval")
	}
	if c.Timeout <= 0 {
		return errors.New("model timeout must be positive")
	}
	return nil
}

type Ollama struct {
	config Config
	client *http.Client
}

type OpenAICompatible struct {
	config Config
	apiKey string
	client *http.Client
}

type Anthropic struct {
	config   Config
	apiKey   string
	client   *http.Client
	embedder EmbeddingProvider
}

type Gemini struct {
	config Config
	apiKey string
	client *http.Client
}

func NewOpenAICompatible(config Config) (*OpenAICompatible, error) {
	config = normalizeConfigLogger(config)
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if config.Provider != "openai" && config.Provider != "openai-compatible" &&
		config.Provider != "vllm" && config.Provider != "llama.cpp" {
		return nil, fmt.Errorf("unsupported OpenAI-compatible provider %q", config.Provider)
	}
	if strings.TrimSpace(config.BaseURL) == "" {
		return nil, errors.New("provider base URL is required")
	}
	apiKey := ""
	if config.ExternalAPIKeyEnv != "" {
		apiKey = os.Getenv(config.ExternalAPIKeyEnv)
	}
	if config.Provider == "openai" && apiKey == "" {
		return nil, errors.New("OpenAI API key environment variable is not configured")
	}
	return &OpenAICompatible{
		config: config, apiKey: apiKey,
		client: &http.Client{Timeout: config.Timeout},
	}, nil
}

func (p *OpenAICompatible) Embed(ctx context.Context, text string) ([]float64, Usage, error) {
	started := time.Now()
	var response struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
		} `json:"usage"`
	}
	err := p.post(ctx, "/v1/embeddings", map[string]string{
		"model": p.config.EmbeddingModel, "input": text,
	}, &response)
	if err != nil {
		return nil, Usage{}, err
	}
	if len(response.Data) == 0 || len(response.Data[0].Embedding) == 0 {
		return nil, Usage{}, errors.New("provider returned an empty embedding")
	}
	return response.Data[0].Embedding, Usage{
		InputTokens: response.Usage.PromptTokens, Latency: time.Since(started),
		Provider: p.config.Provider, Model: p.config.EmbeddingModel,
	}, nil
}

func (p *OpenAICompatible) Generate(ctx context.Context, system, prompt string) (string, Usage, error) {

	log.Printf("incoming prompt: %s", prompt)
	started := time.Now()
	var response struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	err := p.post(ctx, "/v1/chat/completions", map[string]any{
		"model": p.config.Model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": prompt},
		},
	}, &response)
	if err != nil {
		return "", Usage{}, err
	}
	if len(response.Choices) == 0 || strings.TrimSpace(response.Choices[0].Message.Content) == "" {
		return "", Usage{}, errors.New("provider returned an empty answer")
	}
	return response.Choices[0].Message.Content, Usage{
		InputTokens: response.Usage.PromptTokens, OutputTokens: response.Usage.CompletionTokens,
		Latency: time.Since(started), Provider: p.config.Provider, Model: p.config.Model,
	}, nil
}

func (p *OpenAICompatible) post(ctx context.Context, path string, body, result any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode model request: %w", err)
	}
	endpoint := strings.TrimRight(p.config.BaseURL, "/") + path
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return fmt.Errorf("create model request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return fmt.Errorf("call model provider %q: %w", p.config.Provider, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("model provider %q returned HTTP %d", p.config.Provider, response.StatusCode)
	}
	if err := json.NewDecoder(response.Body).Decode(result); err != nil {
		return fmt.Errorf("decode model response: %w", err)
	}
	return nil
}

func NewProvider(config Config) (Provider, error) {
	logger := config.Logger
	if config.Provider == "" {
		config = DefaultConfig()
		config.Logger = logger
	}
	config = normalizeConfigLogger(config)
	switch config.Provider {
	case "ollama":
		return NewOllama(config)
	case "openai", "openai-compatible", "vllm", "llama.cpp":
		return NewOpenAICompatible(config)
	case "anthropic":
		return NewAnthropic(config)
	case "gemini":
		return NewGemini(config)
	default:
		return nil, fmt.Errorf("provider %q has no adapter; supported providers: ollama, openai, anthropic, gemini, vllm, llama.cpp", config.Provider)
	}
}

func NewAnthropic(config Config) (*Anthropic, error) {
	config = normalizeConfigLogger(config)
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if config.Provider != "anthropic" {
		return nil, fmt.Errorf("Anthropic adapter cannot use provider %q", config.Provider)
	}
	if config.ExternalAPIKeyEnv == "" || os.Getenv(config.ExternalAPIKeyEnv) == "" {
		return nil, errors.New("Anthropic API key environment variable is not configured")
	}
	if config.BaseURL == "" {
		config.BaseURL = "https://api.anthropic.com"
	}
	embeddingBaseURL := config.EmbeddingBaseURL
	if embeddingBaseURL == "" {
		embeddingBaseURL = "http://127.0.0.1:11434"
	}
	embeddingConfig := DefaultConfig()
	embeddingConfig.Logger = config.Logger
	embeddingConfig.BaseURL = embeddingBaseURL
	embeddingConfig.EmbeddingModel = config.EmbeddingModel
	embedder, err := NewOllama(embeddingConfig)
	if err != nil {
		return nil, fmt.Errorf("configure Anthropic embedding adapter: %w", err)
	}
	return &Anthropic{
		config: config, apiKey: os.Getenv(config.ExternalAPIKeyEnv),
		client: &http.Client{Timeout: config.Timeout}, embedder: embedder,
	}, nil
}

func (a *Anthropic) Embed(ctx context.Context, text string) ([]float64, Usage, error) {
	return a.embedder.Embed(ctx, text)
}

func (a *Anthropic) Generate(ctx context.Context, system, prompt string) (string, Usage, error) {
	started := time.Now()
	body, err := json.Marshal(map[string]any{
		"model": a.config.Model, "max_tokens": 1024, "system": system,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	})
	if err != nil {
		return "", Usage{}, fmt.Errorf("encode Anthropic request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(a.config.BaseURL, "/")+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return "", Usage{}, fmt.Errorf("create Anthropic request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-api-key", a.apiKey)
	request.Header.Set("anthropic-version", "2023-06-01")
	response, err := a.client.Do(request)
	if err != nil {
		return "", Usage{}, fmt.Errorf("call Anthropic: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", Usage{}, fmt.Errorf("Anthropic returned HTTP %d", response.StatusCode)
	}
	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return "", Usage{}, fmt.Errorf("decode Anthropic response: %w", err)
	}
	for _, block := range result.Content {
		if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			return block.Text, Usage{
				InputTokens: result.Usage.InputTokens, OutputTokens: result.Usage.OutputTokens,
				Latency: time.Since(started), Provider: "anthropic", Model: a.config.Model,
			}, nil
		}
	}
	return "", Usage{}, errors.New("Anthropic returned no text content")
}

func NewGemini(config Config) (*Gemini, error) {
	config = normalizeConfigLogger(config)
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if config.Provider != "gemini" {
		return nil, fmt.Errorf("Gemini adapter cannot use provider %q", config.Provider)
	}
	if config.ExternalAPIKeyEnv == "" || os.Getenv(config.ExternalAPIKeyEnv) == "" {
		return nil, errors.New("Gemini API key environment variable is not configured")
	}
	if config.BaseURL == "" {
		config.BaseURL = "https://generativelanguage.googleapis.com/v1beta"
	}
	return &Gemini{
		config: config, apiKey: os.Getenv(config.ExternalAPIKeyEnv),
		client: &http.Client{Timeout: config.Timeout},
	}, nil
}

func (g *Gemini) Embed(ctx context.Context, text string) ([]float64, Usage, error) {
	started := time.Now()
	var response struct {
		Embedding struct {
			Values []float64 `json:"values"`
		} `json:"embedding"`
	}
	body := map[string]any{"content": map[string]any{"parts": []map[string]string{{"text": text}}}}
	if err := g.post(ctx, "/models/"+url.PathEscape(g.config.EmbeddingModel)+":embedContent", body, &response); err != nil {
		return nil, Usage{}, err
	}
	if len(response.Embedding.Values) == 0 {
		return nil, Usage{}, errors.New("Gemini returned an empty embedding")
	}
	return response.Embedding.Values, Usage{
		Latency: time.Since(started), Provider: "gemini", Model: g.config.EmbeddingModel,
	}, nil
}

func (g *Gemini) Generate(ctx context.Context, system, prompt string) (string, Usage, error) {
	started := time.Now()
	var response struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
		} `json:"usageMetadata"`
	}
	body := map[string]any{
		"systemInstruction": map[string]any{"parts": []map[string]string{{"text": system}}},
		"contents": []map[string]any{{
			"role": "user", "parts": []map[string]string{{"text": prompt}},
		}},
	}
	if err := g.post(ctx, "/models/"+url.PathEscape(g.config.Model)+":generateContent", body, &response); err != nil {
		return "", Usage{}, err
	}
	for _, candidate := range response.Candidates {
		for _, part := range candidate.Content.Parts {
			if strings.TrimSpace(part.Text) != "" {
				return part.Text, Usage{
					InputTokens:  response.UsageMetadata.PromptTokenCount,
					OutputTokens: response.UsageMetadata.CandidatesTokenCount,
					Latency:      time.Since(started), Provider: "gemini", Model: g.config.Model,
				}, nil
			}
		}
	}
	return "", Usage{}, errors.New("Gemini returned no text content")
}

func (g *Gemini) post(ctx context.Context, path string, body, result any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode Gemini request: %w", err)
	}
	endpoint := strings.TrimRight(g.config.BaseURL, "/") + path
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return fmt.Errorf("create Gemini request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-goog-api-key", g.apiKey)
	response, err := g.client.Do(request)
	if err != nil {
		return fmt.Errorf("call Gemini: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Gemini returned HTTP %d", response.StatusCode)
	}
	if err := json.NewDecoder(response.Body).Decode(result); err != nil {
		return fmt.Errorf("decode Gemini response: %w", err)
	}
	return nil
}

// Create new Ollama structure and return
func NewOllama(config Config) (*Ollama, error) {
	logger := config.Logger
	if config.Provider == "" {
		config = DefaultConfig()
		config.Logger = logger
	}
	config = normalizeConfigLogger(config)
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if config.Provider != "ollama" {
		return nil, fmt.Errorf("Ollama adapter cannot use provider %q", config.Provider)
	}
	if err := validateOllamaURL(config.BaseURL, config.ExternalAllowed); err != nil {
		return nil, err
	}
	return &Ollama{
		config: config,
		client: &http.Client{Timeout: config.Timeout},
	}, nil
}

func validateOllamaURL(baseURL string, externalAllowed bool) error {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" {
		return errors.New("Ollama base URL must be a valid loopback URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("Ollama base URL must use HTTP or HTTPS")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("Ollama base URL must not contain credentials, query, or fragment")
	}
	host := parsed.Hostname()
	// Allow knowverse running on docker desktop
	if strings.EqualFold(host, "host.docker.internal") {
		return nil
	}

	ip := net.ParseIP(host)
	if (ip == nil || !ip.IsLoopback()) && !strings.EqualFold(host, "localhost") && !externalAllowed {
		return errors.New("Ollama must be local; external providers require explicit workspace approval")
	}
	return nil
}

func (o *Ollama) Embed(ctx context.Context, text string) ([]float64, Usage, error) {

	o.config.Logger.InfoContext(ctx, "Ollama Embed(). Calculating embedding",
		"provider", "ollama",
		"model", o.config.EmbeddingModel,
		"text_chars", len(text),
	)

	started := time.Now()
	payload := struct {
		Model string `json:"model"`
		Input string `json:"input"`
	}{Model: o.config.EmbeddingModel, Input: text}
	var response struct {
		Embeddings [][]float64 `json:"embeddings"`
	}

	// https://code-with-amitk.github.io/Machine%20Learning/ML_Models/Ollama.html
	if err := o.post(ctx, "/api/embed", payload, &response); err != nil {
		o.config.Logger.ErrorContext(ctx, "Ollama HTTP POST /api/embed failed",
			"error", err,
		)
		return nil, Usage{}, err
	}
	if len(response.Embeddings) == 0 || len(response.Embeddings[0]) == 0 {
		return nil, Usage{}, errors.New("Ollama returned an empty embedding")
	}
	return response.Embeddings[0], Usage{
		Latency: time.Since(started), Provider: "ollama", Model: o.config.EmbeddingModel,
	}, nil
}

func (o *Ollama) Generate(ctx context.Context, system, prompt string) (string, Usage, error) {
	started := time.Now()
	payload := struct {
		Model    string `json:"model"`
		Stream   bool   `json:"stream"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}{
		Model:  o.config.Model,
		Stream: false,
		Messages: []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		}{
			{Role: "system", Content: system},
			{Role: "user", Content: prompt},
		},
	}
	var response struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		PromptEvalCount int `json:"prompt_eval_count"`
		EvalCount       int `json:"eval_count"`
	}
	if err := o.post(ctx, "/api/chat", payload, &response); err != nil {
		return "", Usage{}, err
	}
	if strings.TrimSpace(response.Message.Content) == "" {
		return "", Usage{}, errors.New("Ollama returned an empty answer")
	}
	return response.Message.Content, Usage{
		InputTokens: response.PromptEvalCount, OutputTokens: response.EvalCount,
		Latency: time.Since(started), Provider: "ollama", Model: o.config.Model,
	}, nil
}

func (o *Ollama) post(ctx context.Context, path string, body, result any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode Ollama request: %w", err)
	}
	endpoint := strings.TrimRight(o.config.BaseURL, "/") + path
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return fmt.Errorf("create Ollama request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := o.client.Do(request)
	if err != nil {
		return fmt.Errorf("call local Ollama provider: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Ollama returned HTTP %d", response.StatusCode)
	}
	if err := json.NewDecoder(response.Body).Decode(result); err != nil {
		return fmt.Errorf("decode Ollama response: %w", err)
	}
	return nil
}
