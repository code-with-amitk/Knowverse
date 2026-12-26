package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/code-with-amitk/knowverse/internal/domain"
	"github.com/code-with-amitk/knowverse/internal/gateway"
	"github.com/code-with-amitk/knowverse/internal/security"
)

func main() {

	appEnv := envOr("KNOWVERSE_APP_ENV", "development")
	devMode := strings.EqualFold(os.Getenv("KNOWVERSE_GATEWAY_DEV_MODE"), "true")
	if strings.EqualFold(appEnv, "production") && devMode {
		log.Fatal("development identity mode is prohibited in production")
	}

	webTarget, err := url.Parse(envOr("KNOWVERSE_WEB_UPSTREAM", "http://127.0.0.1:8093"))
	if err != nil {
		log.Fatalf("parse web upstream: %v", err)
	}
	var apiTarget *url.URL
	if value := strings.TrimSpace(os.Getenv("KNOWVERSE_API_UPSTREAM")); value != "" {
		apiTarget, err = url.Parse(value)
		if err != nil {
			log.Fatalf("parse API upstream: %v", err)
		}
	}

	var verifier security.OIDCVerifier
	trustedIssuers := make(map[string]struct{})
	if !devMode {
		issuer := strings.TrimSpace(os.Getenv("KNOWVERSE_OIDC_ISSUER"))
		verifier, err = security.NewVerifiedOIDC(
			context.Background(), issuer, os.Getenv("KNOWVERSE_OIDC_AUDIENCE"),
			&http.Client{Timeout: 5 * time.Second},
		)
		if err != nil {
			log.Fatalf("configure OIDC token verification: %v", err)
		}
		trustedIssuers[issuer] = struct{}{}
	}

	localAuth := security.AuthorizationContext{
		Scope: domain.Scope{
			TenantID:    envOr("KNOWVERSE_LOCAL_TENANT", "local-tenant"),
			WorkspaceID: envOr("KNOWVERSE_LOCAL_WORKSPACE", "default"),
		},
		PrincipalID:     envOr("KNOWVERSE_LOCAL_PRINCIPAL", "local-user"),
		ExternalSubject: envOr("KNOWVERSE_LOCAL_SUBJECT", "local-subject"),
		Roles:           []string{"local-admin"},
	}
	handler, err := gateway.New(gateway.Config{
		WebTarget: webTarget, APITarget: apiTarget, OIDCVerifier: verifier,
		TrustedIssuers: trustedIssuers, DevelopmentMode: devMode,
		DevelopmentAuth: localAuth, EdgeToken: os.Getenv("KNOWVERSE_EDGE_TOKEN"),
		GatewayToken:   os.Getenv("KNOWVERSE_GATEWAY_TOKEN"),
		RequestsPerSec: envFloat("KNOWVERSE_GATEWAY_RATE_PER_SECOND", 10),
		Burst:          envInt("KNOWVERSE_GATEWAY_BURST", 20),
		RequestTimeout: envDuration("KNOWVERSE_GATEWAY_TIMEOUT", 15*time.Second),
		MaxRetries:     envInt("KNOWVERSE_GATEWAY_RETRIES", 1),
	})
	if err != nil {
		log.Fatalf("configure API gateway: %v", err)
	}

	address := envOr("KNOWVERSE_GATEWAY_ADDR", "127.0.0.1:8094")
	if strings.EqualFold(appEnv, "production") {
		address = envOr("KNOWVERSE_GATEWAY_ADDR", ":8080")
	}
	if !strings.EqualFold(appEnv, "production") {
		allowClusterBind := devMode &&
			strings.EqualFold(os.Getenv("KNOWVERSE_GATEWAY_ALLOW_CLUSTER_BIND"), "true")
		if err := validateDevelopmentAddress(address, allowClusterBind); err != nil {
			log.Fatalf("unsafe development gateway address: %v", err)
		}
	}
	server := &http.Server{
		Addr: address, Handler: handler.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}

	//////////////// Terminate on Cntl^C ////////////////////
	//https://code-with-amitk.github.io/Threads_Processes_IPC/IPC/Golang/channels.html
	/*
			1. Main goroutine: Creates channel ch with capacity 1.
			2. Main goroutine: Registers SIGINT and SIGTERM using signal.Notify.
			3. New goroutine: Starts executing the anonymous function.
			4. New goroutine: Executes <-ch. Channel is empty, so the goroutine blocks.
		   Waiting
	*/

	// Create a buffered channel of type os.Signal of size=1
	ch := make(chan os.Signal, 1)

	// notify(channel, signal). send SIGTERM to channel=ch
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		// Read from channel. Note goroutine blocks if no value is available for read from channel
		// If a value is available, receive it and continue
		<-ch
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			log.Printf("shutdown TLS edge: %v", err)
		}
	}()
	/////////////////////////////////////////////////////////

	log.Printf("Knowverse API gateway listening at %s", address)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve API gateway: %v", err)
	}
}

func validateDevelopmentAddress(address string, allowClusterBind bool) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip != nil && ip.IsLoopback() {
		return nil
	}
	if allowClusterBind && (host == "" || ip != nil && ip.IsUnspecified()) {
		return nil
	}
	return errors.New("development gateway must bind to a loopback IP unless cluster binding is explicitly enabled")
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		log.Fatalf("invalid %s: %v", key, err)
	}
	return parsed
}

func envFloat(key string, fallback float64) float64 {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		log.Fatalf("invalid %s: %v", key, err)
	}
	return parsed
}

func envDuration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		log.Fatalf("invalid %s: %v", key, err)
	}
	return parsed
}
