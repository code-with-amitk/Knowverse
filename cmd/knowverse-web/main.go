package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/code-with-amitk/knowverse/internal/console"
	"github.com/code-with-amitk/knowverse/internal/models"
	"github.com/code-with-amitk/knowverse/internal/observability"
)

func InitProvider(logger *slog.Logger, loggingConfig *observability.LoggingConfig) (*console.Server, error) {
	// Fill the config struct
	config := models.DefaultConfig()
	config.Logger = logger
	config.Provider = envOr("KNOWVERSE_MODEL_PROVIDER", config.Provider)
	config.Model = envOr("KNOWVERSE_MODEL_NAME", config.Model)
	config.EmbeddingModel = envOr("KNOWVERSE_EMBEDDING_MODEL", config.EmbeddingModel)
	config.BaseURL = envOr("KNOWVERSE_MODEL_BASE_URL", config.BaseURL)
	config.EmbeddingBaseURL = envOr("KNOWVERSE_EMBEDDING_BASE_URL", "")
	config.ExternalAllowed = strings.EqualFold(os.Getenv("KNOWVERSE_EXTERNAL_MODELS_ALLOWED"), "true")
	config.ExternalAPIKeyEnv = os.Getenv("KNOWVERSE_MODEL_API_KEY_ENV")
	logger.Info("model configuration loaded",
		"provider", config.Provider,
		"generation_model", config.Model,
		"embedding_model", config.EmbeddingModel,
	)
	provider, err := models.NewProvider(config)
	if err != nil {
		log.Fatalf("configure model provider: %v", err)
		return nil, err
	}
	if config.Provider == "ollama" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		installed, missing, inventoryErr := ollamaModelInventory(
			ctx, &http.Client{Timeout: 2 * time.Second}, config.BaseURL,
			[]string{config.Model, config.EmbeddingModel}, logger,
		)
		cancel()
		if inventoryErr != nil {
			logger.Warn("Ollama model inventory unavailable",
				"configured_models", []string{config.Model, config.EmbeddingModel},
				"error", inventoryErr,
			)
		} else if len(missing) > 0 {
			logger.Warn("configured Ollama models are missing",
				"configured_models", []string{config.Model, config.EmbeddingModel},
				"installed_models", installed,
				"missing_models", missing,
			)
		} else {
			logger.Info("configured Ollama models are installed",
				"configured_models", []string{config.Model, config.EmbeddingModel},
				"installed_models", installed,
			)
		}
	}
	app, err := console.NewWithLogger(provider, logger, loggingConfig.LogQueryText)
	if err != nil {
		log.Fatalf("initialize console: %v", err)
	}
	return app, err
}

func InitLogging() (*slog.Logger, *observability.LoggingConfig, error) {
	/* Below comes from config/logging.json
	- logging levels: Debug, Info, Warn, Error
	- logging backends: file, stdout, both
	*/
	loggingConfigPath := envOr("KNOWVERSE_LOG_CONFIG", "configs/logging.json")
	loggingConfig, err := observability.LoadLoggingConfig(loggingConfigPath)
	if err != nil {
		log.Fatalf("configure logging: %v", err)
		return nil, nil, err
	}

	logger, closeLogs, err := observability.NewLogger(loggingConfig)
	if err != nil {
		log.Fatalf("initialize logging: %v", err)
		return nil, nil, err
	}
	defer func() {
		if err := closeLogs(); err != nil {
			logger.Error("close log file", "error", err)
		}
	}()
	slog.SetDefault(logger)
	log.SetFlags(0)
	log.SetOutput(slog.NewLogLogger(logger.Handler(), slog.LevelInfo).Writer())
	logger.Info("logging configured",
		"backend", loggingConfig.Backend,
		"file_path", loggingConfig.FilePath,
		"level", loggingConfig.Level,
		"log_query_text", loggingConfig.LogQueryText,
	)
	return logger, &loggingConfig, nil
}

/*
Read X-Knowverse-Gateway-Token and removes it from the request.
Lets non-API paths, and /api/health, continue to the app without this gateway-token check.
For other /api/... paths, checks the token. A missing or incorrect token gets a 401.
If the token is valid, calls the authorization handler to validate identity headers and attach authorization
data to the request context, then continues to the app
*/
func ValidateGatewayTokenAndGetHTTPHandler(app *console.Server, address string) (*http.Server, error) {
	var handler http.Handler
	var err error

	if strings.EqualFold(os.Getenv("KNOWVERSE_TRUSTED_GATEWAY"), "true") {
		handler, err = app.TrustedGatewayMiddleware(
			app.RequestLoggingMiddleware(app.Handler()), os.Getenv("KNOWVERSE_GATEWAY_TOKEN"),
		)
		if err != nil {
			log.Fatalf("configure trusted gateway mode: %v", err)
			return nil, err
		}
	} else {
		if err := validateLoopbackAddress(address); err != nil {
			log.Fatalf("unsafe console address: %v", err)
			return nil, err
		}
		handler = app.LocalDevelopmentMiddleware(app.RequestLoggingMiddleware(app.Handler()))
	}
	server := &http.Server{
		Addr: address, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
	return server, err
}

func main() {
	logger, loggingConfig, err := InitLogging()
	if err != nil {
		return
	}
	app, err := InitProvider(logger, loggingConfig)
	if err != nil {
		return
	}

	address := envOr("KNOWVERSE_WEB_ADDR", "127.0.0.1:8093")
	server, err := ValidateGatewayTokenAndGetHTTPHandler(app, address)

	logger.Info("Knowverse web console starting", "address", address)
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
