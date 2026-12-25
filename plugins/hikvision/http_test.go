package hikvision

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSnapshotHTTPRefreshFailureAndRecovery(t *testing.T) {
	camera := newFakeCamera(t)
	mux := http.NewServeMux()
	Plugin{client: camera.client(t, testPassword)}.RegisterHTTP(mux)
	get := func(method string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(method, snapshotEndpoint, nil))
		return response
	}
	first := get("GET")
	if first.Code != 200 || first.Header().Get("Content-Type") != "image/jpeg" || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("first response: %d %v", first.Code, first.Header())
	}
	if _, err := time.Parse(time.RFC3339Nano, first.Header().Get("X-Snapshot-Captured-At")); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		cached := get("GET")
		if !bytes.Equal(cached.Body.Bytes(), first.Body.Bytes()) || cached.Header().Get("X-Snapshot-Captured-At") != first.Header().Get("X-Snapshot-Captured-At") {
			t.Fatal("cache changed picture or timestamp")
		}
	}
	if camera.authorisedRequests.Load() != 1 {
		t.Fatal("dashboard refreshes fetched multiple pictures")
	}
	if head := get("HEAD"); head.Code != 200 || head.Body.Len() != 0 {
		t.Fatal("HEAD must return headers only")
	}
	if post := get("POST"); post.Code != 405 {
		t.Fatal("POST accepted")
	}
	camera.unavailable.Store(true)
	time.Sleep(snapshotCacheDuration + 50*time.Millisecond)
	failed := get("GET")
	if failed.Code != 502 || failed.Header().Get("X-Snapshot-Captured-At") != "" || bytes.Equal(failed.Body.Bytes(), first.Body.Bytes()) {
		t.Fatal("failed refresh served a picture")
	}
	camera.unavailable.Store(false)
	recovered := get("GET")
	if recovered.Code != 200 || recovered.Header().Get("X-Snapshot-Captured-At") == first.Header().Get("X-Snapshot-Captured-At") {
		t.Fatal("picture did not recover")
	}
}
