package lgtv

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	lgtvv1 "github.com/joshp123/gohome/proto/gen/plugins/lgtv/v1"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"golang.org/x/crypto/ssh"
)

const sampleActiveProbeOutput = `
__GOHOME_SECTION:power__
{ "state": "Active", "returnValue": true }

__GOHOME_SECTION:foreground__
{"returnValue":true,"appId":"com.webos.app.hdmi4","processId":"","windowId":""}

__GOHOME_SECTION:video__
{"video":[{"displayOutput":{"width":3840,"y":0,"x":0,"height":2160},"frameRate":120,"scanType":"progressive","connected":true,"height":2160,"muted":false,"sink":"MAIN","connectedSource":"HDMI","width":3840,"appId":"com.webos.app.hdmi4","videoInfo":{"hfrEnabled":1,"allmEnabled":1,"isGameMode":true,"aviContentType":"GAME","hdrType":"HDR10","pixelEncoding":"RGB","freesyncEnabled":1,"dscEnabled":false,"extendedColormetry":"BT2020_RGBORYCbCr"},"contentType":"hdmi4"},{"connected":false,"sink":"SUB0","width":0,"height":0,"frameRate":0,"videoInfo":null}],"returnValue":true}

__GOHOME_SECTION:picture__
{"subscribed":false,"category":"picture","dimension":{"pictureMode":"hdrGame","dynamicRange":"hdrALLM","input":"hdmi4"},"settings":{"hdrDynamicToneMapping":"on","contrast":"100","energySaving":"off","sharpness":"10","backlight":"85","colorGamut":"auto","pictureMode":"hdrGame","brightness":"50","colorTemperature":"W25"},"returnValue":true}

__GOHOME_SECTION:oled_utt__
{"oledPanelUTT":412,"returnValue":true}

__GOHOME_SECTION:pixel_refresher__
{"returnValue":true,"jbLastTime":500,"jbCount":1,"jbInterval":500,"offrsInterval":4,"offrsLastTime":408,"offrsCount":88}

__GOHOME_SECTION:panel_temp__
{"tempLSB":37,"returnValue":true,"tempMSB":34}

__GOHOME_SECTION:audio__
{"returnValue":true,"volumeStatus":{"maxVolume":100,"soundOutput":"external_arc","volume":42,"muteStatus":false}}

__GOHOME_SECTION:device_info__
{"returnValue":true,"firmwareVersion":"23.20.10","modelName":"OLED65E42-ALLSAFE","sdkVersion":"9.2.0"}

__GOHOME_SECTION:inputs__
{"returnValue":true,"devices":[{"id":"HDMI_1","label":"Media Box","port":1,"activate":true,"connected":true,"appId":"com.webos.app.hdmi1","hdmiSignalExist":false},{"id":"HDMI_4","label":"Arcade Deck","port":4,"activate":true,"connected":true,"appId":"com.webos.app.hdmi4","hdmiSignalExist":true}]}

__GOHOME_END__
`

func TestParseProbeOutputActive(t *testing.T) {
	observed := time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	st, err := ParseProbeOutput("allsafe-tv", "192.0.2.80", sampleActiveProbeOutput, observed)
	if err != nil {
		t.Fatalf("ParseProbeOutput returned error: %v", err)
	}

	if !st.Reachable || st.PowerState != lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE {
		t.Fatalf("unexpected power state: reachable=%v state=%v", st.Reachable, st.PowerState)
	}
	if st.ModelName != "OLED65E42-ALLSAFE" || st.FirmwareVersion != "23.20.10" || st.SdkVersion != "9.2.0" {
		t.Fatalf("unexpected device info: %v", st)
	}
	if st.ForegroundAppId != "com.webos.app.hdmi4" {
		t.Fatalf("unexpected foreground app: %q", st.ForegroundAppId)
	}
	if st.Video == nil || !st.Video.Connected || st.Video.Width != 3840 || st.Video.Height != 2160 || st.Video.FrameRateHz != 120 {
		t.Fatalf("unexpected video: %v", st.Video)
	}
	if st.Video.HdrType != "HDR10" || !st.Video.GetGameMode() || !st.Video.GetAllmEnabled() || !st.Video.GetFreesyncEnabled() || !st.Video.GetHfrEnabled() {
		t.Fatalf("unexpected video flags: %v", st.Video)
	}
	if st.Picture == nil || st.Picture.PictureMode != "hdrGame" || st.Picture.DynamicRange != "hdrALLM" || st.Picture.Input != "hdmi4" {
		t.Fatalf("unexpected picture: %v", st.Picture)
	}
	if st.Picture.Backlight == nil || *st.Picture.Backlight != 85 {
		t.Fatalf("expected backlight 85, got %v", st.Picture.Backlight)
	}
	if st.Picture.ColorTemperature == nil || *st.Picture.ColorTemperature != 25 {
		t.Fatalf("expected color temperature 25 (from W25), got %v", st.Picture.ColorTemperature)
	}
	if st.Oled == nil || st.Oled.TotalUsageHours == nil || *st.Oled.TotalUsageHours != 412 {
		t.Fatalf("unexpected OLED hours: %v", st.Oled)
	}
	if st.Oled.PanelTemperatureCelsius == nil || *st.Oled.PanelTemperatureCelsius != 34.37 {
		t.Fatalf("expected panel temp 34.37, got %v", st.Oled.PanelTemperatureCelsius)
	}
	if st.Oled.ShortRefreshCount == nil || *st.Oled.ShortRefreshCount != 88 || st.Oled.LongRefreshCount == nil || *st.Oled.LongRefreshCount != 1 {
		t.Fatalf("unexpected pixel refresh counts: %v", st.Oled)
	}
	if st.Audio == nil || st.Audio.Volume == nil || *st.Audio.Volume != 42 || st.Audio.Muted == nil || *st.Audio.Muted {
		t.Fatalf("unexpected audio: %v", st.Audio)
	}
	if len(st.Inputs) != 2 || st.Inputs[0].SignalPresent || !st.Inputs[1].SignalPresent {
		t.Fatalf("unexpected inputs: %v", st.Inputs)
	}
}

func TestParseProbeOutputPartialNonOLED(t *testing.T) {
	raw := `
__GOHOME_SECTION:power__
{"state":"Screen Off","returnValue":true}
__GOHOME_SECTION:oled_utt__
{"returnValue":false,"errorText":"Service does not exist"}
__GOHOME_SECTION:panel_temp__
{"returnValue":false}
__GOHOME_END__
`
	st, err := ParseProbeOutput("f-society-tv", "192.0.2.81", raw, time.Now().UTC())
	if err != nil {
		t.Fatalf("expected graceful partial parse, got error: %v", err)
	}
	if st.PowerState != lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_SCREEN_OFF {
		t.Fatalf("expected screen off, got %v", st.PowerState)
	}
	if st.Oled != nil {
		t.Fatalf("expected nil OLED health when oledepl fails, got %v", st.Oled)
	}
}

func TestScreenSaverIsNotOff(t *testing.T) {
	if got := normalizePowerState("Screen Saver"); got != lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE {
		t.Fatalf("a TV showing a screen saver is %v, want active", got)
	}
}

// The TV answers but its power service does not. That must not be stored as off.
func TestUnknownPowerStateIsAbsent(t *testing.T) {
	metrics := collectMetrics(t, NewMetricsCollector(&Client{deviceName: "allsafe-tv", runner: func(context.Context, string) (string, error) {
		return "__GOHOME_SECTION:foreground__\n{\"returnValue\":true,\"appId\":\"netflix\"}\n__GOHOME_END__\n", nil
	}}))
	assertMetricValue(t, metrics, "gohome_lgtv_scrape_success", nil, 1)
	for _, name := range []string{"gohome_lgtv_power_on", "gohome_lgtv_screen_on", "gohome_lgtv_power_state"} {
		if _, present := metrics[name]; present {
			t.Errorf("%s is present without a power state", name)
		}
	}
}

func TestUnresolvableHostnameIsNotOff(t *testing.T) {
	client, err := NewClient("tv.invalid", 0, "", writeClientKey(t), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if status, err := client.FetchTelevisionStatus(context.Background()); err == nil {
		t.Fatalf("a name that does not resolve was reported as %v", status.PowerState)
	}
}

func writeClientKey(t *testing.T) string {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tv-key")
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMetricsCollectorActiveAndStandbyOff(t *testing.T) {
	client := &Client{
		host:       "192.0.2.80",
		deviceName: "allsafe-tv",
	}

	// Case 1: Active TV telemetry.
	client.runner = func(context.Context, string) (string, error) {
		return sampleActiveProbeOutput, nil
	}
	collector := NewMetricsCollector(client)
	activeMetrics := collectMetrics(t, collector)

	assertMetricValue(t, activeMetrics, "gohome_lgtv_scrape_success", nil, 1)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_power_on", map[string]string{"device": "allsafe-tv"}, 1)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_screen_on", map[string]string{"device": "allsafe-tv"}, 1)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_power_state", map[string]string{"device": "allsafe-tv", "state": "active"}, 1)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_power_state", map[string]string{"device": "allsafe-tv", "state": "off"}, 0)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_signal_locked", map[string]string{"device": "allsafe-tv"}, 1)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_video_frame_rate_hz", map[string]string{"device": "allsafe-tv"}, 120)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_oled_panel_usage_hours", map[string]string{"device": "allsafe-tv"}, 412)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_oled_panel_temperature_celsius", map[string]string{"device": "allsafe-tv"}, 34.37)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_oled_pixel_refresh_total", map[string]string{"device": "allsafe-tv", "kind": "short"}, 88)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_oled_pixel_refresh_total", map[string]string{"device": "allsafe-tv", "kind": "long"}, 1)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_audio_volume", map[string]string{"device": "allsafe-tv"}, 42)
	assertMetricValue(t, activeMetrics, "gohome_lgtv_hdmi_input_signal", map[string]string{"device": "allsafe-tv", "port": "4", "id": "HDMI_4"}, 1)

	// Case 2: TV powered off / unreachable on LAN -> clean standby observation, scrape_success = 1.
	client.runner = func(context.Context, string) (string, error) {
		return "", errHostUnreachable
	}
	offMetrics := collectMetrics(t, collector)
	assertMetricValue(t, offMetrics, "gohome_lgtv_scrape_success", nil, 1)
	assertMetricValue(t, offMetrics, "gohome_lgtv_power_on", map[string]string{"device": "allsafe-tv"}, 0)
	assertMetricValue(t, offMetrics, "gohome_lgtv_screen_on", map[string]string{"device": "allsafe-tv"}, 0)
	assertMetricValue(t, offMetrics, "gohome_lgtv_power_state", map[string]string{"device": "allsafe-tv", "state": "off"}, 1)
	if _, exists := offMetrics["gohome_lgtv_oled_panel_temperature_celsius"]; exists {
		t.Fatalf("did not expect stale panel temperature metric when TV is off")
	}

	// Case 3: Genuine SSH auth/key error -> scrape_success = 0.
	client.runner = func(context.Context, string) (string, error) {
		return "", errors.New("ssh handshake failed: unable to authenticate")
	}
	errMetrics := collectMetrics(t, collector)
	assertMetricValue(t, errMetrics, "gohome_lgtv_scrape_success", nil, 0)
}

func TestGRPCServiceGetTelevisionStatus(t *testing.T) {
	client := &Client{
		host:       "192.0.2.80",
		deviceName: "allsafe-tv",
		runner: func(context.Context, string) (string, error) {
			return sampleActiveProbeOutput, nil
		},
	}
	svc := &grpcService{client: client}
	resp, err := svc.GetTelevisionStatus(context.Background(), &lgtvv1.GetTelevisionStatusRequest{})
	if err != nil {
		t.Fatalf("GetTelevisionStatus failed: %v", err)
	}
	st := resp.GetStatus()
	if st.GetPowerState() != lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE {
		t.Fatalf("expected ACTIVE, got %v", st.GetPowerState())
	}
	if st.GetOled().GetTotalUsageHours() != 412 || st.GetOled().GetPanelTemperatureCelsius() != 34.37 {
		t.Fatalf("unexpected proto OLED stats: %v", st.GetOled())
	}
}

func TestSSHClientEndToEndWithMockServer(t *testing.T) {
	// Generate ephemeral client and server Ed25519 keys.
	_, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate client key: %v", err)
	}
	clientSigner, err := ssh.NewSignerFromKey(clientPriv)
	if err != nil {
		t.Fatalf("client signer: %v", err)
	}
	clientKeyPEM, err := ssh.MarshalPrivateKey(clientPriv, "")
	if err != nil {
		t.Fatalf("marshal client key: %v", err)
	}
	keyPath := filepath.Join(t.TempDir(), "tv-key")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(clientKeyPEM), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}

	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("host signer: %v", err)
	}
	pinnedHostKey := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(hostSigner.PublicKey())))

	serverCfg := &ssh.ServerConfig{
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if conn.User() == "root" && string(key.Marshal()) == string(clientSigner.PublicKey().Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("unauthorized")
		},
	}
	// Add an ECDSA host key ahead of Ed25519 to mimic multi-key Dropbear servers
	// and prove pinned Ed25519 negotiates the right HostKeyAlgorithms.
	ecdsaPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ecdsa host key: %v", err)
	}
	ecdsaSigner, err := ssh.NewSignerFromKey(ecdsaPriv)
	if err != nil {
		t.Fatalf("ecdsa host signer: %v", err)
	}
	serverCfg.AddHostKey(ecdsaSigner)
	serverCfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock ssh: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go serveMockSSHConn(conn, serverCfg, sampleActiveProbeOutput)
		}
	}()

	tcpAddr := ln.Addr().(*net.TCPAddr)
	client, err := NewClient("127.0.0.1", uint32(tcpAddr.Port), "root", keyPath, pinnedHostKey, "mock-tv")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	st, err := client.FetchTelevisionStatus(context.Background())
	if err != nil {
		t.Fatalf("FetchTelevisionStatus over mock SSH failed: %v", err)
	}
	if !st.Reachable || st.PowerState != lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE || st.ModelName != "OLED65E42-ALLSAFE" {
		t.Fatalf("unexpected SSH status: %v", st)
	}

	// Shut down mock server to verify connection refused means the TV is off.
	_ = ln.Close()
	offStatus, err := client.FetchTelevisionStatus(context.Background())
	if err != nil {
		t.Fatalf("expected nil error when TV TCP port is closed, got: %v", err)
	}
	if offStatus.Reachable || offStatus.PowerState != lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_OFF {
		t.Fatalf("expected off status when unreachable, got: %v", offStatus)
	}
}

func serveMockSSHConn(rawConn net.Conn, cfg *ssh.ServerConfig, stdout string) {
	defer rawConn.Close()
	sconn, chans, reqs, err := ssh.NewServerConn(rawConn, cfg)
	if err != nil {
		return
	}
	defer sconn.Close()
	go ssh.DiscardRequests(reqs)

	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "unknown channel type")
			continue
		}
		ch, requests, err := newChan.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer ch.Close()
			for req := range requests {
				if req.Type == "exec" {
					_ = req.Reply(true, nil)
					_, _ = io.WriteString(ch, stdout)
					_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: 0}))
					return
				}
				if req.WantReply {
					_ = req.Reply(false, nil)
				}
			}
		}()
	}
}

func collectMetrics(t *testing.T, collector prometheus.Collector) map[string][]*dto.Metric {
	t.Helper()
	reg := prometheus.NewRegistry()
	if err := reg.Register(collector); err != nil {
		t.Fatalf("register collector: %v", err)
	}
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather metrics: %v", err)
	}
	out := make(map[string][]*dto.Metric, len(families))
	for _, mf := range families {
		out[mf.GetName()] = mf.GetMetric()
	}
	return out
}

func assertMetricValue(t *testing.T, metrics map[string][]*dto.Metric, name string, labels map[string]string, want float64) {
	t.Helper()
	list, ok := metrics[name]
	if !ok {
		t.Fatalf("metric %q not found", name)
	}
	for _, m := range list {
		if labelsMatch(m.GetLabel(), labels) {
			var got float64
			if m.Gauge != nil {
				got = m.Gauge.GetValue()
			} else if m.Counter != nil {
				got = m.Counter.GetValue()
			}
			if got != want {
				t.Fatalf("metric %s%v = %v, want %v", name, labels, got, want)
			}
			return
		}
	}
	t.Fatalf("metric %s with labels %v not found", name, labels)
}

func labelsMatch(pairs []*dto.LabelPair, want map[string]string) bool {
	if len(pairs) != len(want) {
		return false
	}
	for _, p := range pairs {
		if v, ok := want[p.GetName()]; !ok || v != p.GetValue() {
			return false
		}
	}
	return true
}
