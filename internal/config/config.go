// Package config provides strict environment loading for platform services.
package config

import (
	"fmt"
	"os"
	"strings"
)

type Environment struct {
	AppEnv   string
	LogLevel string
}

func LoadFromEnvironment(getenv func(string) string) (Environment, error) {
	if getenv == nil {
		getenv = os.Getenv
	}

	appEnv := strings.TrimSpace(getenv("KNOWVERSE_APP_ENV"))
	if appEnv == "" {
		appEnv = "development"
	}

	logLevel := strings.TrimSpace(strings.ToLower(getenv("KNOWVERSE_LOG_LEVEL")))
	if logLevel == "" {
		logLevel = "info"
	}

	switch appEnv {
	case "development", "test", "staging", "production":
	default:
		return Environment{}, fmt.Errorf("invalid KNOWVERSE_APP_ENV %q", appEnv)
	}

	switch logLevel {
	case "debug", "info", "warn", "error":
	default:
		return Environment{}, fmt.Errorf("invalid KNOWVERSE_LOG_LEVEL %q", logLevel)
	}

	return Environment{AppEnv: appEnv, LogLevel: logLevel}, nil
}
