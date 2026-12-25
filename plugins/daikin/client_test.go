package daikin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWriteIsReadBackOnceDaikinShowsIt(t *testing.T) {
	mode := "off"
	reads, refuse := 0, false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			body, _ := io.ReadAll(r.Body)
			if r.URL.Path != "/v1/gateway-devices/unit/management-points/climate/characteristics/onOffMode" || string(body) != `{"value":"on"}` {
				t.Errorf("write sent as %s %s", r.URL.Path, body)
			}
			mode = "on"
			w.WriteHeader(http.StatusNoContent)
			return
		}
		reads++
		if refuse {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `[{"id":"unit","managementPoints":[{"embeddedId":"climate","managementPointType":"climateControl","onOffMode":{"value":"`+mode+`"}}]}]`)
	}))
	defer server.Close()
	client := &Client{baseURL: server.URL, httpClient: server.Client()}
	readMode := func() string {
		t.Helper()
		states, err := client.DeviceStates(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return states[0].ManagementPoints[0].OnOffMode.Value
	}

	if got := readMode(); got != "off" {
		t.Fatalf("mode before the write = %q", got)
	}
	if err := client.SetOnOff(t.Context(), "unit", "climate", "on"); err != nil {
		t.Fatal(err)
	}
	client.lastWriteAt = client.lastWriteAt.Add(-writeSettlingTime)
	client.lastGatewayAt = client.lastWriteAt.Add(-time.Minute)
	if got := readMode(); got != "on" {
		t.Fatalf("mode once the write has settled = %q, want it read again", got)
	}

	// A refused read is not repeated at the next scrape: refusals count against the daily quota.
	refuse, reads = true, 0
	client.lastGatewayAt = time.Now().Add(-gatewayCacheTTL)
	for range 3 {
		if _, err := client.DeviceStates(t.Context()); err == nil {
			t.Fatal("a refused read was reported as good")
		}
	}
	if reads != 1 {
		t.Fatalf("%d requests while Daikin refuses, want 1", reads)
	}
}
