package edge

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	Upstream  *url.URL
	EdgeToken string
}

func NewHandler(config Config) (http.Handler, error) {
	if config.Upstream == nil || (config.Upstream.Scheme != "http" && config.Upstream.Scheme != "https") ||
		config.Upstream.Host == "" || config.Upstream.User != nil || config.Upstream.RawQuery != "" ||
		config.Upstream.Fragment != "" {
		return nil, errors.New("edge upstream must be a valid HTTP(S) URL")
	}
	if len(config.EdgeToken) < 32 {
		return nil, errors.New("edge token must contain at least 32 characters")
	}
	proxy := httputil.NewSingleHostReverseProxy(config.Upstream)
	proxy.Director = nil
	proxy.Rewrite = func(request *httputil.ProxyRequest) {
		request.SetURL(config.Upstream)
		request.Out.Header.Del("X-Knowverse-Edge-Token")
		request.Out.Header.Set("X-Knowverse-Edge-Token", config.EdgeToken)
		request.Out.Header.Del("Forwarded")
		request.In.Header.Del("Forwarded")
		request.In.Header.Del("X-Forwarded-Proto")
		request.In.Header.Del("X-Forwarded-For")
		request.In.Header.Del("X-Real-IP")
		request.SetXForwarded()
		request.Out.Header.Set("X-Forwarded-Proto", "https")
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		status := http.StatusBadGateway
		title := "Bad Gateway"
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(r.Context().Err(), context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
			title = "Gateway Timeout"
		}
		writeProblem(w, r, status, title)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		proxy.ServeHTTP(w, r)
	}), nil
}

func NewTLSServer(address, certificateFile, keyFile string, handler http.Handler) (*http.Server, error) {
	if strings.TrimSpace(address) == "" || strings.TrimSpace(certificateFile) == "" ||
		strings.TrimSpace(keyFile) == "" || handler == nil {
		return nil, errors.New("TLS listener address, certificate, key, and handler are required")
	}
	certificate, err := tls.LoadX509KeyPair(certificateFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load TLS certificate: %w", err)
	}
	return &http.Server{
		Addr: address, Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 1 << 20,
		TLSConfig:      &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}},
	}, nil
}

func writeProblem(w http.ResponseWriter, r *http.Request, status int, title string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Type     string `json:"type"`
		Title    string `json:"title"`
		Status   int    `json:"status"`
		Detail   string `json:"detail"`
		Instance string `json:"instance"`
	}{
		Type: "about:blank", Title: title, Status: status,
		Detail: "The gateway is temporarily unavailable.", Instance: r.URL.Path,
	})
}
