package config

import "testing"

func TestLoadFromEnvironmentDefaults(t *testing.T) {
	got, err := LoadFromEnvironment(func(string) string { return "" })
	if err != nil {
		t.Fatalf("LoadFromEnvironment() error = %v", err)
	}
	if got.AppEnv != "development" || got.LogLevel != "info" {
		t.Fatalf("LoadFromEnvironment() = %+v", got)
	}
}

func TestLoadFromEnvironment(t *testing.T) {
	values := map[string]string{
		"KNOWVERSE_APP_ENV":   "production",
		"KNOWVERSE_LOG_LEVEL": "warn",
	}
	got, err := LoadFromEnvironment(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("LoadFromEnvironment() error = %v", err)
	}
	if got.AppEnv != "production" || got.LogLevel != "warn" {
		t.Fatalf("LoadFromEnvironment() = %+v", got)
	}
}

func TestLoadFromEnvironmentRejectsInvalidValues(t *testing.T) {
	values := map[string]string{"KNOWVERSE_APP_ENV": "local"}
	_, err := LoadFromEnvironment(func(key string) string { return values[key] })
	if err == nil {
		t.Fatal("LoadFromEnvironment() expected an error")
	}
}
