// Package rate holds back calls to a provider that has said "too many requests".
package rate

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// RateLimitError is returned, without calling the provider, until the time the provider asked for.
type RateLimitError struct {
	Provider string
	RetryAt  time.Time
}

func (e RateLimitError) Error() string {
	return fmt.Sprintf("%s rate limited (retry at %s)", e.Provider, e.RetryAt.UTC().Format(time.RFC3339))
}

// WrapHTTP returns a copy of base that waits out the provider's Retry-After and reports its limits as metrics.
func WrapHTTP(provider string, base *http.Client) *http.Client {
	var client http.Client
	if base != nil {
		client = *base
	}
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client.Transport = &retryAfterTransport{provider: provider, base: transport}
	return &client
}

type retryAfterTransport struct {
	provider string
	base     http.RoundTripper

	mu      sync.Mutex
	retryAt time.Time
}

func (t *retryAfterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.mu.Lock()
	retryAt := t.retryAt
	t.mu.Unlock()
	if time.Now().Before(retryAt) {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, RateLimitError{Provider: t.provider, RetryAt: retryAt}
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	t.record(resp)
	return resp, nil
}

func (t *retryAfterTransport) record(resp *http.Response) {
	lastStatusGauge.WithLabelValues(t.provider).Set(float64(resp.StatusCode))
	for _, window := range []string{"minute", "day"} {
		if remaining, err := strconv.Atoi(resp.Header.Get("X-RateLimit-Remaining-" + window)); err == nil {
			remainingGauge.WithLabelValues(t.provider, window).Set(float64(remaining))
		}
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		return
	}
	seconds, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil {
		return
	}
	retryAfterGauge.WithLabelValues(t.provider).Set(float64(seconds))
	t.mu.Lock()
	t.retryAt = time.Now().Add(time.Duration(seconds) * time.Second)
	t.mu.Unlock()
}
