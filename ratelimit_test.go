package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimiterBurstAndRefill(t *testing.T) {
	limiter := newRateLimiter(2, 3)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	limiter.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if !limiter.allow("1.2.3.4") {
			t.Fatalf("request %d denied within burst", i+1)
		}
	}
	if limiter.allow("1.2.3.4") {
		t.Fatalf("request beyond burst should be denied")
	}
	if !limiter.allow("5.6.7.8") {
		t.Fatalf("separate client should have its own bucket")
	}
	now = now.Add(500 * time.Millisecond)
	if !limiter.allow("1.2.3.4") {
		t.Fatalf("one token should refill after 0.5s at 2 rps")
	}
	if limiter.allow("1.2.3.4") {
		t.Fatalf("only one token should have refilled")
	}
}

func TestClientIP(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("X-Forwarded-For", "203.0.113.9, 127.0.0.1")
	if got := clientIP(req); got != "203.0.113.9" {
		t.Fatalf("clientIP forwarded = %q", got)
	}
	req.Header.Del("X-Forwarded-For")
	if got := clientIP(req); got != "127.0.0.1" {
		t.Fatalf("clientIP remote = %q", got)
	}
}

func TestRateLimitMiddlewareReturns429(t *testing.T) {
	limiter := newRateLimiter(0.001, 1)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	limiter.now = func() time.Time { return now }
	called := 0
	handler := limiter.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called++
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/kb/mcp", nil)
	req.RemoteAddr = "198.51.100.7:4321"
	first := httptest.NewRecorder()
	handler.ServeHTTP(first, req)
	if first.Code != http.StatusOK || called != 1 {
		t.Fatalf("first request = %d called=%d", first.Code, called)
	}
	second := httptest.NewRecorder()
	handler.ServeHTTP(second, req)
	if second.Code != http.StatusTooManyRequests || called != 1 {
		t.Fatalf("second request = %d called=%d, want 429 and handler not called", second.Code, called)
	}
	if second.Header().Get("Retry-After") == "" {
		t.Fatalf("missing Retry-After header")
	}
}
