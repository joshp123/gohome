package oauth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type mapBlobStore map[string][]byte

func (m mapBlobStore) Load(_ context.Context, provider string) ([]byte, error) {
	data, ok := m[provider]
	if !ok {
		return nil, ErrBlobNotFound
	}
	return data, nil
}

func (m mapBlobStore) Save(_ context.Context, provider string, data []byte) error {
	m[provider] = data
	return nil
}

// The provider replaces the refresh token as soon as it is used, so a refresh cut short with the
// request that prompted it would leave gohome holding a dead one.
func TestRefusedTokenIsReplacedAfterTheRequestEnds(t *testing.T) {
	refreshes := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		refreshes++
		if refreshes == 2 {
			time.Sleep(50 * time.Millisecond)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"access","refresh_token":"rotated-`+strings.Repeat("x", refreshes)+`","expires_in":3600}`)
	}))
	defer server.Close()

	statePath := filepath.Join(t.TempDir(), "state.json")
	decl := Declaration{Provider: "example", TokenURL: server.URL + "/token", Scope: "read", StatePath: statePath}
	manager, err := NewManager(decl, Bootstrap{ClientID: "client", RefreshToken: "first"}, mapBlobStore{})
	if err != nil {
		t.Fatal(err)
	}
	manager.Start(t.Context())

	ctx, cancel := context.WithCancel(t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/reading", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := manager.HTTPClient(http.DefaultClient).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	cancel()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want the provider's 401", resp.StatusCode)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		state, err := LoadState(statePath)
		if err == nil && state.RefreshToken == "rotated-xx" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("saved refresh token = %q (%v), want the one from the second refresh", state.RefreshToken, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHTTPClientAppliesDefaultTimeout(t *testing.T) {
	m := &Manager{}
	if got := m.HTTPClient(nil).Timeout; got != defaultHTTPTimeout {
		t.Fatalf("nil base timeout = %v, want %v", got, defaultHTTPTimeout)
	}
	if got := m.HTTPClient(&http.Client{}).Timeout; got != defaultHTTPTimeout {
		t.Fatalf("zero base timeout = %v, want %v", got, defaultHTTPTimeout)
	}
	if got := m.HTTPClient(&http.Client{Timeout: 5 * time.Second}).Timeout; got != 5*time.Second {
		t.Fatalf("explicit base timeout = %v, want 5s", got)
	}
}
