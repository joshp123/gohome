package rate

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWaitsOutRetryAfterAndThenCallsAgain(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer server.Close()
	client := WrapHTTP("example", http.DefaultClient)
	get := func() error {
		resp, err := client.Get(server.URL)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}

	if err := get(); err != nil {
		t.Fatal(err)
	}
	var limited RateLimitError
	if err := get(); !errors.As(err, &limited) || calls != 1 {
		t.Fatalf("second call: err %v after %d calls, want a refusal without calling", err, calls)
	}
	time.Sleep(time.Until(limited.RetryAt))
	if err := get(); err != nil || calls != 2 {
		t.Fatalf("after the wait: err %v, %d calls", err, calls)
	}
}
