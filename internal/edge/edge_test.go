package edge

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestEdgeInjectsTokenAndReplacesForwardingHeaders(t *testing.T) {
	const token = "edge-token-for-test-at-least-32-characters"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Knowverse-Edge-Token"); got != token {
			t.Errorf("edge token = %q, want configured token", got)
		}
		if got := r.Header.Get("X-Forwarded-Proto"); got != "https" {
			t.Errorf("forwarded protocol = %q, want https", got)
		}
		if got := r.Header.Get("X-Forwarded-For"); strings.Contains(got, "203.0.113.99") {
			t.Errorf("spoofed forwarding address was preserved: %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewHandler(Config{Upstream: target, EdgeToken: token})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "https://localhost/", nil)
	request.Header.Set("X-Knowverse-Edge-Token", "attacker-supplied")
	request.Header.Set("X-Forwarded-For", "203.0.113.99")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("edge returned status=%d body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("TLS edge omitted HSTS")
	}
}

func TestEdgeRequiresValidUpstreamAndToken(t *testing.T) {
	if _, err := NewHandler(Config{EdgeToken: strings.Repeat("x", 32)}); err == nil {
		t.Fatal("accepted missing upstream")
	}
	target, _ := url.Parse("http://gateway:8080")
	if _, err := NewHandler(Config{Upstream: target, EdgeToken: "short"}); err == nil {
		t.Fatal("accepted short edge token")
	}
}
