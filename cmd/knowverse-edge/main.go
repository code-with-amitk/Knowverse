package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/code-with-amitk/knowverse/internal/edge"
)

func main() {
	upstream, err := url.Parse(envOr("KNOWVERSE_EDGE_UPSTREAM", "http://127.0.0.1:8094"))
	if err != nil {
		log.Fatalf("parse gateway upstream: %v", err)
	}
	handler, err := edge.NewHandler(edge.Config{
		Upstream: upstream, EdgeToken: os.Getenv("KNOWVERSE_EDGE_TOKEN"),
	})
	if err != nil {
		log.Fatalf("configure TLS edge: %v", err)
	}
	server, err := edge.NewTLSServer(
		envOr("KNOWVERSE_EDGE_ADDR", "127.0.0.1:8443"),
		os.Getenv("KNOWVERSE_EDGE_CERT_FILE"), os.Getenv("KNOWVERSE_EDGE_KEY_FILE"), handler,
	)
	if err != nil {
		log.Fatalf("configure TLS listener: %v", err)
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			log.Printf("shutdown TLS edge: %v", err)
		}
	}()
	log.Printf("Knowverse TLS edge listening at %s", server.Addr)
	if err := server.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve TLS edge: %v", err)
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
