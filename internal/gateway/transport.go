package gateway

import (
	"errors"
	"net/http"
	"sync"
	"time"
)

var errCircuitOpen = errors.New("upstream circuit breaker is open")

type resilientTransport struct {
	base               http.RoundTripper
	retries            int
	failuresBeforeOpen int
	cooldown           time.Duration

	mu        sync.Mutex
	failures  int
	openUntil time.Time
	probing   bool
}

func (t *resilientTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	now := time.Now()
	t.mu.Lock()
	if now.Before(t.openUntil) || (!t.openUntil.IsZero() && t.probing) {
		t.mu.Unlock()
		return nil, errCircuitOpen
	}
	halfOpen := !t.openUntil.IsZero()
	if halfOpen {
		t.probing = true
	}
	t.mu.Unlock()

	attempts := 1
	if retrySafe(request) {
		attempts += t.retries
	}
	var response *http.Response
	var roundTripErr error
	for attempt := 0; attempt < attempts; attempt++ {
		candidate, cloneErr := cloneRequest(request)
		if cloneErr != nil {
			roundTripErr = cloneErr
			break
		}
		response, roundTripErr = t.base.RoundTrip(candidate)
		if roundTripErr == nil && response.StatusCode < http.StatusInternalServerError {
			t.recordSuccess(halfOpen)
			return response, nil
		}
		if attempt+1 < attempts {
			if response != nil {
				_ = response.Body.Close()
				response = nil
			}
			continue
		}
	}
	t.recordFailure(halfOpen)
	return response, roundTripErr
}

func retrySafe(request *http.Request) bool {
	if request.Method == http.MethodGet || request.Method == http.MethodHead || request.Method == http.MethodOptions {
		return request.Body == nil || request.Body == http.NoBody || request.GetBody != nil
	}
	return request.Header.Get("Idempotency-Key") != "" && request.GetBody != nil
}

func cloneRequest(request *http.Request) (*http.Request, error) {
	clone := request.Clone(request.Context())
	if request.Body != nil && request.Body != http.NoBody {
		if request.GetBody == nil {
			return clone, nil
		}
		body, err := request.GetBody()
		if err != nil {
			return nil, err
		}
		clone.Body = body
	}
	return clone, nil
}

func (t *resilientTransport) recordSuccess(halfOpen bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.failures = 0
	if halfOpen {
		t.openUntil = time.Time{}
		t.probing = false
	}
}

func (t *resilientTransport) recordFailure(halfOpen bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if halfOpen {
		t.openUntil = time.Now().Add(t.cooldown)
		t.probing = false
		return
	}
	t.failures++
	if t.failures >= t.failuresBeforeOpen {
		t.openUntil = time.Now().Add(t.cooldown)
		t.probing = false
	}
}
