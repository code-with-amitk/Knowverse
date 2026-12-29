package models

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOllamaEmbeddingAndGeneration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/embed":
			var request map[string]any
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			if request["model"] != "nomic-embed-text" {
				t.Errorf("unexpected embedding model: %v", request["model"])
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": [][]float64{{0.1, 0.2}}})
		case "/api/chat":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message":           map[string]string{"content": "Grounded answer [1]"},
				"prompt_eval_count": 12, "eval_count": 4,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	config := DefaultConfig()
	config.BaseURL = server.URL
	provider, err := NewOllama(config)
	if err != nil {
		t.Fatal(err)
	}
	embedding, embeddingUsage, err := provider.Embed(context.Background(), "query")
	if err != nil {
		t.Fatal(err)
	}
	if len(embedding) != 2 || embeddingUsage.Provider != "ollama" {
		t.Fatalf("unexpected embedding: %v, usage=%+v", embedding, embeddingUsage)
	}
	answer, generationUsage, err := provider.Generate(context.Background(), "system", "question")
	if err != nil {
		t.Fatal(err)
	}
	if answer != "Grounded answer [1]" || generationUsage.OutputTokens != 4 {
		t.Fatalf("unexpected generation: %q, usage=%+v", answer, generationUsage)
	}
}

func TestExternalProviderRequiresExplicitApproval(t *testing.T) {
	config := DefaultConfig()
	config.Provider = "openai"
	config.ExternalAllowed = false
	config.BaseURL = "https://api.openai.com"
	config.ExternalAPIKeyEnv = "KNOWVERSE_TEST_OPENAI_KEY"
	if _, err := NewProvider(config); err == nil {
		t.Fatal("external provider accepted without workspace approval")
	}
}

func TestOllamaCannotBeRepointedToExternalHost(t *testing.T) {
	config := DefaultConfig()
	config.BaseURL = "https://models.example.invalid"
	if _, err := NewOllama(config); err == nil {
		t.Fatal("local Ollama adapter allowed a remote model endpoint")
	}
	config.BaseURL = "http://user:password@127.0.0.1:11434"
	if _, err := NewOllama(config); err == nil {
		t.Fatal("local Ollama adapter allowed URL-embedded credentials")
	}
}

func TestOllamaAllowsDockerDesktopHostAndApprovedExternalEndpoint(t *testing.T) {
	config := DefaultConfig()
	config.BaseURL = "http://host.docker.internal:11434"
	if _, err := NewOllama(config); err != nil {
		t.Fatalf("Docker Desktop host alias rejected: %v", err)
	}

	config.BaseURL = "https://ollama.example.internal"
	if _, err := NewOllama(config); err == nil {
		t.Fatal("remote Ollama endpoint accepted without explicit approval")
	}
	config.ExternalAllowed = true
	if _, err := NewOllama(config); err != nil {
		t.Fatalf("approved remote Ollama endpoint rejected: %v", err)
	}
}

func TestOpenAICompatibleProviderUsesConfiguredEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/embeddings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":  []map[string]any{{"embedding": []float64{1, 0}}},
				"usage": map[string]int{"prompt_tokens": 2},
			})
		case "/v1/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]string{"content": "Answer"}},
				},
				"usage": map[string]int{"prompt_tokens": 2, "completion_tokens": 1},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	config := Config{
		Provider: "vllm", Model: "local-chat", EmbeddingModel: "local-embed",
		BaseURL: server.URL, ExternalAllowed: true, Timeout: time.Second,
	}
	provider, err := NewOpenAICompatible(config)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := provider.Embed(context.Background(), "query"); err != nil {
		t.Fatal(err)
	}
	answer, _, err := provider.Generate(context.Background(), "system", "query")
	if err != nil || answer != "Answer" {
		t.Fatalf("generation failed: answer=%q err=%v", answer, err)
	}
}

func TestGeminiSupportsEmbeddingAndGeneration(t *testing.T) {
	t.Setenv("KNOWVERSE_TEST_GEMINI_KEY", "test-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-token" {
			t.Errorf("Gemini API key was not sent in the header")
		}
		switch r.URL.Path {
		case "/models/embed-model:embedContent":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"embedding": map[string][]float64{"values": []float64{0.5, 0.5}},
			})
		case "/models/chat-model:generateContent":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"candidates": []map[string]any{{
					"content": map[string]any{"parts": []map[string]string{{"text": "Gemini answer"}}},
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	config := Config{
		Provider: "gemini", Model: "chat-model", EmbeddingModel: "embed-model",
		BaseURL: server.URL, ExternalAllowed: true, ExternalAPIKeyEnv: "KNOWVERSE_TEST_GEMINI_KEY",
		Timeout: time.Second,
	}
	provider, err := NewProvider(config)
	if err != nil {
		t.Fatal(err)
	}
	vector, _, err := provider.Embed(context.Background(), "query")
	if err != nil || len(vector) != 2 {
		t.Fatalf("Gemini embedding failed: vector=%v err=%v", vector, err)
	}
	answer, _, err := provider.Generate(context.Background(), "system", "question")
	if err != nil || answer != "Gemini answer" {
		t.Fatalf("Gemini generation failed: answer=%q err=%v", answer, err)
	}
}

func TestAnthropicGenerationUsesLocalOllamaEmbeddings(t *testing.T) {
	t.Setenv("KNOWVERSE_TEST_ANTHROPIC_KEY", "test-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/embed":
			_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": [][]float64{{0.25, 0.75}}})
		case "/v1/messages":
			if r.Header.Get("x-api-key") != "test-token" {
				t.Errorf("Anthropic API key was not sent in the header")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"content": []map[string]string{{"type": "text", "text": "Anthropic answer"}},
				"usage":   map[string]int{"input_tokens": 2, "output_tokens": 3},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	config := Config{
		Provider: "anthropic", Model: "claude-test", EmbeddingModel: "nomic-test",
		BaseURL: server.URL, EmbeddingBaseURL: server.URL, ExternalAllowed: true,
		ExternalAPIKeyEnv: "KNOWVERSE_TEST_ANTHROPIC_KEY", Timeout: time.Second,
	}
	provider, err := NewProvider(config)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := provider.Embed(context.Background(), "query"); err != nil {
		t.Fatal(err)
	}
	answer, usage, err := provider.Generate(context.Background(), "system", "question")
	if err != nil || answer != "Anthropic answer" || usage.OutputTokens != 3 {
		t.Fatalf("Anthropic generation failed: answer=%q usage=%+v err=%v", answer, usage, err)
	}
}
