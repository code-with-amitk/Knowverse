package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/code-with-amitk/knowverse/internal/edge"
)

const (
	testEdgeToken    = "edge-token-for-gateway-tests-at-least-32"
	testGatewayToken = "gateway-token-for-web-tests-at-least-32"
)

type testOIDCVerifier struct{}

func (testOIDCVerifier) Verify(_ context.Context, request *http.Request) (map[string]any, error) {
	if request.Header.Get("Authorization") != "Bearer valid-token" {
		return nil, errors.New("invalid token")
	}
	return map[string]any{
		"iss": "https://issuer.example", "sub": "subject-1",
		"tenant_id": "tenant-1", "workspace_id": "workspace-1", "principal_id": "principal-1",
		"roles": []string{"reader"},
	}, nil
}

func newTestGateway(t *testing.T, upstream *httptest.Server, burst int, verifier bool) http.Handler {
	t.Helper()
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	var oidcVerifier interface {
		Verify(context.Context, *http.Request) (map[string]any, error)
	}
	if verifier {
		oidcVerifier = testOIDCVerifier{}
	}
	server, err := New(Config{
		WebTarget: target, OIDCVerifier: oidcVerifier, TrustedIssuers: map[string]struct{}{
			"https://issuer.example": {},
		},
		EdgeToken: testEdgeToken, GatewayToken: testGatewayToken,
		RequestsPerSec: 1, Burst: burst, RequestTimeout: time.Second, MaxRetries: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler()
}

func TestGatewayRequiresEdgeAndOIDCIdentity(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	handler := newTestGateway(t, upstream, 2, true)

	for _, test := range []struct {
		name        string
		edgeToken   string
		bearerToken string
		wantStatus  int
	}{
		{name: "missing edge token", bearerToken: "valid-token", wantStatus: http.StatusUnauthorized},
		{name: "invalid bearer", edgeToken: testEdgeToken, bearerToken: "invalid", wantStatus: http.StatusUnauthorized},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
			request.Header.Set("X-Knowverse-Edge-Token", test.edgeToken)
			if test.bearerToken != "" {
				request.Header.Set("Authorization", "Bearer "+test.bearerToken)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantStatus || response.Header().Get("Content-Type") != "application/problem+json" {
				t.Fatalf("unexpected authentication response: status=%d content-type=%q body=%s",
					response.Code, response.Header().Get("Content-Type"), response.Body.String())
			}
		})
	}
}

func TestGatewayOverwritesSpoofedIdentityAndPropagatesRequestID(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for header, want := range map[string]string{
			"X-Knowverse-Tenant-ID": "tenant-1", "X-Knowverse-Workspace-ID": "workspace-1",
			"X-Knowverse-Principal-ID": "principal-1", "X-Knowverse-External-Subject": "subject-1",
			"X-Knowverse-Roles": "reader", "X-Knowverse-Trace-ID": "request-123",
			"X-Knowverse-Gateway-Token": testGatewayToken, "X-Request-ID": "request-123",
		} {
			if got := r.Header.Get(header); got != want {
				t.Errorf("%s = %q, want %q", header, got, want)
			}
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("bearer token forwarded to web service: %q", got)
		}
		if got := r.Header.Get("X-Knowverse-Edge-Token"); got != "" {
			t.Errorf("edge token forwarded to web service: %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	handler := newTestGateway(t, upstream, 2, true)
	request := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	request.Header.Set("X-Knowverse-Edge-Token", testEdgeToken)
	request.Header.Set("Authorization", "Bearer valid-token")
	request.Header.Set("X-Request-ID", "request-123")
	request.Header.Set("X-Knowverse-Tenant-ID", "attacker-tenant")
	request.Header.Set("X-Knowverse-Workspace-ID", "attacker-workspace")
	request.Header.Set("X-Knowverse-Principal-ID", "attacker")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("gateway returned status %d, body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("X-Request-ID") != "request-123" {
		t.Fatalf("request ID response header = %q", response.Header().Get("X-Request-ID"))
	}
	if request.Header.Get("X-Knowverse-Edge-Token") != "" {
		t.Fatal("edge token was not removed at gateway")
	}
}

func TestHTTPSBrowserRequestTraversesEdgeGatewayAndWeb(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Knowverse-Tenant-ID"); got != "tenant-1" {
			t.Errorf("tenant identity = %q", got)
		}
		if got := r.Header.Get("X-Knowverse-Gateway-Token"); got != testGatewayToken {
			t.Errorf("gateway token = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("bearer token reached web service: %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer web.Close()
	webTarget, err := url.Parse(web.URL)
	if err != nil {
		t.Fatal(err)
	}
	gatewayServer, err := New(Config{
		WebTarget: webTarget, OIDCVerifier: testOIDCVerifier{},
		TrustedIssuers: map[string]struct{}{"https://issuer.example": {}},
		EdgeToken:      testEdgeToken, GatewayToken: testGatewayToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	gatewayHTTP := httptest.NewServer(gatewayServer.Handler())
	defer gatewayHTTP.Close()
	gatewayTarget, err := url.Parse(gatewayHTTP.URL)
	if err != nil {
		t.Fatal(err)
	}
	edgeHandler, err := edge.NewHandler(edge.Config{
		Upstream: gatewayTarget, EdgeToken: testEdgeToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	httpsEdge := httptest.NewTLSServer(edgeHandler)
	defer httpsEdge.Close()

	request, err := http.NewRequest(http.MethodGet, httpsEdge.URL+"/api/integration", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer valid-token")
	request.Header.Set("X-Knowverse-Edge-Token", "spoofed-edge-token")
	request.Header.Set("X-Knowverse-Tenant-ID", "spoofed-tenant")
	request.Header.Set("X-Request-ID", "integration-request")
	response, err := httpsEdge.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("end-to-end route failed: status=%d body=%s", response.StatusCode, body)
	}
	if response.Header.Get("Strict-Transport-Security") == "" ||
		response.Header.Get("X-Request-ID") != "integration-request" {
		t.Fatalf("edge/gateway response headers missing: %+v", response.Header)
	}
}

func TestGatewayRateLimitAndSanitizedUpstreamError(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "sensitive upstream detail")
	}))
	defer upstream.Close()
	handler := newTestGateway(t, upstream, 1, true)

	makeRequest := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
		request.Header.Set("X-Knowverse-Edge-Token", testEdgeToken)
		request.Header.Set("Authorization", "Bearer valid-token")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	first := makeRequest()
	if first.Code != http.StatusBadGateway || strings.Contains(first.Body.String(), "sensitive upstream detail") {
		t.Fatalf("upstream failure was not sanitized: status=%d body=%s", first.Code, first.Body.String())
	}
	if first.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("unexpected error content type %q", first.Header().Get("Content-Type"))
	}
	second := makeRequest()
	if second.Code != http.StatusTooManyRequests || calls.Load() != 1 {
		t.Fatalf("rate limit failed: status=%d upstream calls=%d", second.Code, calls.Load())
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestResilientTransportRetriesAndOpensCircuit(t *testing.T) {
	var calls atomic.Int32
	transport := &resilientTransport{
		retries: 1, failuresBeforeOpen: 1, cooldown: 20 * time.Millisecond,
		base: roundTripperFunc(func(*http.Request) (*http.Response, error) {
			if calls.Add(1) < 3 {
				return &http.Response{
					StatusCode: http.StatusBadGateway, Body: io.NopCloser(strings.NewReader("failure")),
					Header: make(http.Header),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok")),
				Header: make(http.Header),
			}, nil
		}),
	}
	request := httptest.NewRequest(http.MethodGet, "http://service.example/", nil)
	response, err := transport.RoundTrip(request)
	if err != nil || response.StatusCode != http.StatusBadGateway || calls.Load() != 2 {
		t.Fatalf("expected one retry before opening breaker: status=%v err=%v calls=%d",
			response, err, calls.Load())
	}
	_ = response.Body.Close()
	if _, err := transport.RoundTrip(request); !errors.Is(err, errCircuitOpen) {
		t.Fatalf("expected open circuit, got %v", err)
	}
	time.Sleep(25 * time.Millisecond)
	response, err = transport.RoundTrip(request)
	if err != nil || response.StatusCode != http.StatusOK || calls.Load() != 3 {
		t.Fatalf("half-open probe did not recover: response=%v err=%v calls=%d", response, err, calls.Load())
	}
	_ = response.Body.Close()
}
