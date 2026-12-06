package main

import (
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/code-with-amitk/knowverse/internal/console"
	"github.com/code-with-amitk/knowverse/internal/models"
)

func main() {
	config := models.DefaultConfig()
	config.Provider = envOr("KNOWVERSE_MODEL_PROVIDER", config.Provider)
	config.Model = envOr("KNOWVERSE_MODEL_NAME", config.Model)
	config.EmbeddingModel = envOr("KNOWVERSE_EMBEDDING_MODEL", config.EmbeddingModel)
	config.BaseURL = envOr("KNOWVERSE_MODEL_BASE_URL", config.BaseURL)
	config.EmbeddingBaseURL = envOr("KNOWVERSE_EMBEDDING_BASE_URL", "")
	config.ExternalAllowed = strings.EqualFold(os.Getenv("KNOWVERSE_EXTERNAL_MODELS_ALLOWED"), "true")
	config.ExternalAPIKeyEnv = os.Getenv("KNOWVERSE_MODEL_API_KEY_ENV")
	provider, err := models.NewProvider(config)
	if err != nil {
		log.Fatalf("configure model provider: %v", err)
	}
	app, err := console.New(provider)
	if err != nil {
		log.Fatalf("initialize console: %v", err)
	}
	address := envOr("KNOWVERSE_WEB_ADDR", "127.0.0.1:8080")
	if err := validateLoopbackAddress(address); err != nil {
		log.Fatalf("unsafe console address: %v", err)
	}
	server := &http.Server{
		Addr: address, Handler: app.LocalDevelopmentMiddleware(app.Handler()),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
	log.Printf("Knowverse local console at http://%s", address)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve local console: %v", err)
	}
}

func validateLoopbackAddress(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("the local development console must bind to a loopback IP address")
	}
	return nil
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
