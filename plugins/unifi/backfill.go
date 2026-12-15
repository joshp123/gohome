package unifi

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultImportURL is the default VictoriaMetrics Prometheus import endpoint on gohome-hub.
const DefaultImportURL = "http://127.0.0.1:8428/vm/api/v1/import/prometheus"

// BackfillSpeedtests fetches historical daily WAN speedtests from the controller and
// imports them once into VictoriaMetrics with their original run timestamps.
func BackfillSpeedtests(ctx context.Context, client *Client, importURL string) (int, error) {
	if client == nil {
		return 0, fmt.Errorf("unifi client is required")
	}
	target := strings.TrimSpace(importURL)
	if target == "" {
		target = DefaultImportURL
	}
	samples, err := client.FetchSpeedtestHistory(ctx)
	if err != nil {
		return 0, err
	}
	if len(samples) == 0 {
		return 0, nil
	}

	var buf bytes.Buffer
	site := client.Site()
	labels := fmt.Sprintf(`instance="gohome",job="gohome",source="unifi",site=%q`, site)
	for _, s := range samples {
		tsMs := s.RunAt.UnixMilli()
		fmt.Fprintf(&buf, "gohome_unifi_wan_speedtest_download_megabits_per_second{%s} %s %d\n",
			labels, strconv.FormatFloat(s.DownloadMegabitsPerSec, 'f', 3, 64), tsMs)
		fmt.Fprintf(&buf, "gohome_unifi_wan_speedtest_upload_megabits_per_second{%s} %s %d\n",
			labels, strconv.FormatFloat(s.UploadMegabitsPerSec, 'f', 3, 64), tsMs)
		fmt.Fprintf(&buf, "gohome_unifi_wan_speedtest_latency_milliseconds{%s} %s %d\n",
			labels, strconv.FormatFloat(s.LatencyMilliseconds, 'f', 3, 64), tsMs)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, &buf)
	if err != nil {
		return 0, fmt.Errorf("build speedtest import request: %w", err)
	}
	req.Header.Set("Content-Type", "text/plain")

	httpClient := &http.Client{Timeout: 30 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("import unifi speedtests: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return 0, fmt.Errorf("import unifi speedtests returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return len(samples), nil
}
