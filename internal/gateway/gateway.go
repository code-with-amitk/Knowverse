package gateway

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/code-with-amitk/knowverse/internal/security"
)

type Config struct {
	WebTarget       *url.URL
	APITarget       *url.URL
	OIDCVerifier    security.OIDCVerifier
	ClaimsMapper    security.ClaimsMapper
	TrustedIssuers  map[string]struct{}
	DevelopmentMode bool
	DevelopmentAuth security.AuthorizationContext
	EdgeToken       string
	GatewayToken    string
	RequestsPerSec  float64
	Burst           int
	RequestTimeout  time.Duration
	MaxRetries      int
	Logger          *slog.Logger
}

type Server struct {
	handler       http.Handler
	webTarget     *url.URL
	apiTarget     *url.URL
	edgeToken     string
	requestClient *http.Client
	limiter       *rateLimiter
}

type requestIDKey struct{}

type problem struct {
	Type     string `json:"type"`
	Title    string `json:"title"`
	Status   int    `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Instance string `json:"instance,omitempty"`
}

func New(config Config) (*Server, error) {
	if err := validateTarget(config.WebTarget, true); err != nil {
		return nil, fmt.Errorf("configure web upstream: %w", err)
	}
	if config.APITarget != nil {
		if err := validateTarget(config.APITarget, false); err != nil {
			return nil, fmt.Errorf("configure API upstream: %w", err)
		}
	}
	if len(config.EdgeToken) < 32 {
		return nil, errors.New("gateway edge token must contain at least 32 characters")
	}
	if len(config.GatewayToken) < 32 {
		return nil, errors.New("gateway downstream token must contain at least 32 characters")
	}
	if !config.DevelopmentMode && config.OIDCVerifier == nil {
		return nil, errors.New("an OIDC verifier is required outside development mode")
	}
	if config.DevelopmentMode {
		if config.DevelopmentAuth.Scope.Validate(true) != nil ||
			strings.TrimSpace(config.DevelopmentAuth.PrincipalID) == "" ||
			strings.TrimSpace(config.DevelopmentAuth.ExternalSubject) == "" {
			return nil, errors.New("development identity must include tenant, workspace, and principal")
		}
	}
	if config.RequestsPerSec <= 0 {
		config.RequestsPerSec = 10
	}
	if config.Burst <= 0 {
		config.Burst = 20
	}
	if config.RequestTimeout <= 0 {
		config.RequestTimeout = 15 * time.Second
	}
	if config.MaxRetries < 0 || config.MaxRetries > 2 {
		return nil, errors.New("gateway retries must be between zero and two")
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	if config.ClaimsMapper == nil {
		config.ClaimsMapper = security.OIDCClaimsMapper{TrustedIssuers: config.TrustedIssuers}
	}
	if config.DevelopmentMode {
		config.DevelopmentAuth.TraceID = "gateway-development"
	}

	server := &Server{
		webTarget: config.WebTarget, apiTarget: config.APITarget,
		edgeToken:     config.EdgeToken,
		limiter:       newRateLimiter(config.RequestsPerSec, config.Burst),
		requestClient: &http.Client{Timeout: 2 * time.Second},
	}
	webProxy := newProxy(config.WebTarget, config.MaxRetries, config.GatewayToken, config.Logger)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", server.health)
	mux.HandleFunc("GET /readyz", server.ready)
	mux.HandleFunc("GET /api/health", server.health)
	mux.Handle("/api/", server.protected(config, webProxy))
	mux.Handle("/api", server.protected(config, webProxy))
	if config.APITarget == nil {
		mux.Handle("/v1/", server.protected(config, http.HandlerFunc(server.apiUnavailable)))
		mux.Handle("/v1", server.protected(config, http.HandlerFunc(server.apiUnavailable)))
	} else {
		apiProxy := newProxy(config.APITarget, config.MaxRetries, config.GatewayToken, config.Logger)
		mux.Handle("/v1/", server.protected(config, apiProxy))
		mux.Handle("/v1", server.protected(config, apiProxy))
	}
	mux.Handle("/", server.publicProxy(webProxy))

	server.handler = server.edgeAuthentication(server.requestIDs(securityHeaders(mux)))
	return server, nil
}

func validateTarget(target *url.URL, required bool) error {
	if target == nil {
		if required {
			return errors.New("upstream URL is required")
		}
		return nil
	}
	if (target.Scheme != "http" && target.Scheme != "https") ||
		target.Host == "" || target.User != nil || target.RawQuery != "" || target.Fragment != "" {
		return errors.New("upstream must be an HTTP(S) URL without credentials, query, or fragment")
	}
	return nil
}

func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) protected(config Config, next http.Handler) http.Handler {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, err := security.FromContext(r.Context())
		if err != nil {
			writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid bearer token is required.")
			return
		}
		auth.TraceID = requestID(r.Context())
		ctx, err := security.WithAuthorizationContext(r.Context(), auth)
		if err != nil {
			writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid tenant scope is required.")
			return
		}
		if !s.limiter.allow(auth.Scope.TenantID + "/" + auth.Scope.WorkspaceID + "/" + auth.PrincipalID) {
			w.Header().Set("Retry-After", "1")
			writeProblem(w, r, http.StatusTooManyRequests, "Too Many Requests", "Request rate limit exceeded.")
			return
		}
		ctx, cancel := context.WithTimeout(ctx, config.RequestTimeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
	if config.DevelopmentMode {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth := config.DevelopmentAuth
			auth.TraceID = requestID(r.Context())
			ctx, err := security.WithAuthorizationContext(r.Context(), auth)
			if err != nil {
				writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "Development identity is invalid.")
				return
			}
			handler.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawClaims, err := config.OIDCVerifier.Verify(r.Context(), r)
		if err != nil {
			writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid bearer token is required.")
			return
		}
		claims, err := config.ClaimsMapper.Map(rawClaims)
		if err != nil {
			writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid tenant scope is required.")
			return
		}
		if claims.TraceID == "" {
			claims.TraceID = requestID(r.Context())
		}
		auth, err := claims.AuthorizationContext()
		if err != nil {
			writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid tenant scope is required.")
			return
		}
		ctx, err := security.WithAuthorizationContext(r.Context(), auth)
		if err != nil {
			writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "A valid tenant scope is required.")
			return
		}
		handler.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) publicProxy(proxy http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.limiter.allow("public/" + remoteIP(r.RemoteAddr)) {
			w.Header().Set("Retry-After", "1")
			writeProblem(w, r, http.StatusTooManyRequests, "Too Many Requests", "Request rate limit exceeded.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		proxy.ServeHTTP(w, r.WithContext(ctx))
	})
}

func newProxy(target *url.URL, retries int, gatewayToken string, logger *slog.Logger) http.Handler {
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Director = nil
	proxy.Transport = &resilientTransport{
		base: http.DefaultTransport, retries: retries, failuresBeforeOpen: 5,
		cooldown: 10 * time.Second,
	}
	proxy.Rewrite = func(request *httputil.ProxyRequest) {
		request.SetURL(target)
		request.Out.Header.Del("Authorization")
		request.Out.Header.Del("X-Knowverse-Tenant-ID")
		request.Out.Header.Del("X-Knowverse-Workspace-ID")
		request.Out.Header.Del("X-Knowverse-Principal-ID")
		request.Out.Header.Del("X-Knowverse-External-Subject")
		request.Out.Header.Del("X-Knowverse-Roles")
		request.Out.Header.Del("X-Knowverse-Groups")
		request.Out.Header.Del("X-Knowverse-Trace-ID")
		request.Out.Header.Del("X-Knowverse-Edge-Token")
		request.Out.Header.Del("X-Knowverse-Gateway-Token")
		request.Out.Header.Set("X-Knowverse-Gateway-Token", gatewayToken)
		request.Out.Header.Del("X-Forwarded-For")
		request.Out.Header.Del("Forwarded")
		request.In.Header.Del("X-Forwarded-For")
		request.In.Header.Del("Forwarded")
		request.In.Header.Del("X-Real-IP")
		if id := request.Out.Header.Get("X-Request-ID"); id == "" {
			request.Out.Header.Set("X-Request-ID", requestID(request.In.Context()))
		}
		if auth, err := security.FromContext(request.In.Context()); err == nil {
			request.Out.Header.Set("X-Knowverse-Tenant-ID", auth.Scope.TenantID)
			request.Out.Header.Set("X-Knowverse-Workspace-ID", auth.Scope.WorkspaceID)
			request.Out.Header.Set("X-Knowverse-Principal-ID", auth.PrincipalID)
			request.Out.Header.Set("X-Knowverse-External-Subject", auth.ExternalSubject)
			request.Out.Header.Set("X-Knowverse-Roles", strings.Join(auth.Roles, ","))
			request.Out.Header.Set("X-Knowverse-Groups", strings.Join(auth.GroupIDs, ","))
			request.Out.Header.Set("X-Knowverse-Trace-ID", auth.TraceID)
		}
		request.SetXForwarded()
	}
	proxy.ModifyResponse = func(response *http.Response) error {
		if response.StatusCode < http.StatusInternalServerError {
			return nil
		}
		_ = response.Body.Close()
		instance := ""
		if response.Request != nil && response.Request.URL != nil {
			instance = response.Request.URL.Path
		}
		body, err := json.Marshal(problem{
			Type: "about:blank", Title: "Upstream Service Error", Status: http.StatusBadGateway,
			Detail:   "The requested service could not complete the request.",
			Instance: instance,
		})
		if err != nil {
			return err
		}
		response.StatusCode = http.StatusBadGateway
		response.Status = fmt.Sprintf("%d %s", http.StatusBadGateway, http.StatusText(http.StatusBadGateway))
		response.Header.Set("Content-Type", "application/problem+json")
		response.Header.Del("Content-Length")
		response.Body = io.NopCloser(strings.NewReader(string(body)))
		response.ContentLength = int64(len(body))
		return nil
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		logger.WarnContext(r.Context(), "gateway upstream request failed",
			"upstream", target.Host, "request_id", requestID(r.Context()), "error", err)
		status := http.StatusBadGateway
		title := "Bad Gateway"
		detail := "The requested service is temporarily unavailable."
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(r.Context().Err(), context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
			title = "Gateway Timeout"
			detail = "The requested service did not respond before the deadline."
		}
		writeProblem(w, r, status, title, detail)
	}
	return proxy
}

func (s *Server) edgeAuthentication(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && r.URL.Path != "/readyz" && r.URL.Path != "/api/health" &&
			!hasEdgeToken(r, s.edgeToken) {
			writeProblem(w, r, http.StatusUnauthorized, "Unauthorized", "Request did not originate from the configured TLS edge.")
			return
		}
		r.Header.Del("X-Knowverse-Edge-Token")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requestIDs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if !validRequestID(id) {
			var err error
			id, err = newRequestID()
			if err != nil {
				writeProblem(w, r, http.StatusInternalServerError, "Internal Server Error", "Could not create request identity.")
				return
			}
		}
		r.Header.Set("X-Request-ID", id)
		w.Header().Set("X-Request-ID", id)
		ctx := context.WithValue(r.Context(), requestIDKey{}, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	checkURL := *s.webTarget
	checkURL.Path = "/api/health"
	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, checkURL.String(), nil)
	if err != nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "Web upstream is not ready.")
		return
	}
	response, err := s.requestClient.Do(request)
	if err != nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "Web upstream is not ready.")
		return
	}
	_ = response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "Web upstream is not ready.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ready"}`))
}

func (s *Server) apiUnavailable(w http.ResponseWriter, r *http.Request) {
	writeProblem(w, r, http.StatusServiceUnavailable, "Service Unavailable", "The requested API service is not configured.")
}

func writeProblem(w http.ResponseWriter, r *http.Request, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem{
		Type: "about:blank", Title: title, Status: status,
		Detail: detail, Instance: r.URL.Path,
	})
}

func requestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

func validRequestID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, character := range id {
		if !((character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			character == '-' || character == '_' || character == '.') {
			return false
		}
	}
	return true
}

func newRequestID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func hasEdgeToken(r *http.Request, expected string) bool {
	provided := r.Header.Get("X-Knowverse-Edge-Token")
	if provided == "" || len(provided) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

func isLoopbackPeer(remoteAddress string) bool {
	host, _, err := net.SplitHostPort(remoteAddress)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func remoteIP(remoteAddress string) string {
	host, _, err := net.SplitHostPort(remoteAddress)
	if err == nil {
		return host
	}
	return remoteAddress
}

type rateLimiter struct {
	mu       sync.Mutex
	buckets  map[string]bucket
	rate     float64
	burst    float64
	requests uint64
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newRateLimiter(rate float64, burst int) *rateLimiter {
	return &rateLimiter{
		buckets: make(map[string]bucket), rate: rate, burst: float64(burst),
	}
}

func (l *rateLimiter) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	current, ok := l.buckets[key]
	if !ok {
		current = bucket{tokens: l.burst, last: now}
	}
	current.tokens += now.Sub(current.last).Seconds() * l.rate
	if current.tokens > l.burst {
		current.tokens = l.burst
	}
	current.last = now
	allowed := current.tokens >= 1
	if allowed {
		current.tokens--
	}
	l.buckets[key] = current
	l.requests++
	if l.requests%256 == 0 && len(l.buckets) > 4096 {
		for bucketKey, candidate := range l.buckets {
			if now.Sub(candidate.last) > time.Minute {
				delete(l.buckets, bucketKey)
			}
		}
	}
	return allowed
}
