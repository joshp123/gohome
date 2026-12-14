package lgtv

import (
	"context"
	"log"
	"strconv"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
)

// MetricsCollector exports low-cardinality LG webOS TV power, signal, picture, OLED panel, and audio metrics.
type MetricsCollector struct {
	client *Client

	mu          sync.Mutex
	scrapeOK    prometheus.Gauge
	lastSuccess prometheus.Gauge

	infoDesc             *prometheus.Desc
	powerOnDesc          *prometheus.Desc
	screenOnDesc         *prometheus.Desc
	powerStateDesc       *prometheus.Desc
	foregroundAppDesc    *prometheus.Desc
	signalLockedDesc     *prometheus.Desc
	videoWidthDesc       *prometheus.Desc
	videoHeightDesc      *prometheus.Desc
	videoFrameRateDesc   *prometheus.Desc
	videoGameModeDesc    *prometheus.Desc
	videoALLMDesc        *prometheus.Desc
	videoFreeSyncDesc    *prometheus.Desc
	videoHDRModeDesc     *prometheus.Desc
	pictureModeDesc      *prometheus.Desc
	pictureBacklightDesc *prometheus.Desc
	pictureContrastDesc  *prometheus.Desc
	pictureBrightDesc    *prometheus.Desc
	pictureSharpnessDesc *prometheus.Desc
	pictureColorTempDesc *prometheus.Desc
	oledUsageHoursDesc   *prometheus.Desc
	oledRefreshTotalDesc *prometheus.Desc
	oledRefreshLastDesc  *prometheus.Desc
	oledPanelTempDesc    *prometheus.Desc
	audioVolumeDesc      *prometheus.Desc
	audioMutedDesc       *prometheus.Desc
	audioOutputDesc      *prometheus.Desc
	hdmiInputSignalDesc  *prometheus.Desc
}

// NewMetricsCollector creates an LG webOS Prometheus collector backed by client.
func NewMetricsCollector(client *Client) *MetricsCollector {
	dev := []string{"device"}
	return &MetricsCollector{
		client: client,
		scrapeOK: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gohome_lgtv_scrape_success",
			Help: "Last LG TV telemetry scrape success (1=ok including clean standby/off, 0=error)",
		}),
		lastSuccess: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gohome_lgtv_last_success_timestamp_seconds",
			Help: "Last successful LG TV telemetry read (epoch seconds)",
		}),
		infoDesc: prometheus.NewDesc(
			"gohome_lgtv_info",
			"LG TV model, firmware, and webOS SDK metadata",
			[]string{"device", "model", "firmware", "sdk"}, nil,
		),
		powerOnDesc: prometheus.NewDesc(
			"gohome_lgtv_power_on",
			"Whether the TV is powered on (1=active or screen_off, 0=off or standby)",
			dev, nil,
		),
		screenOnDesc: prometheus.NewDesc(
			"gohome_lgtv_screen_on",
			"Whether the TV display panel is actively lit (1=active, 0=screen off or standby)",
			dev, nil,
		),
		powerStateDesc: prometheus.NewDesc(
			"gohome_lgtv_power_state",
			"Current normalized TV power state (1 for active state, 0 for others)",
			[]string{"device", "state"}, nil,
		),
		foregroundAppDesc: prometheus.NewDesc(
			"gohome_lgtv_foreground_app_info",
			"Active foreground webOS app or HDMI input ID (value is always 1 when reported)",
			[]string{"device", "app_id"}, nil,
		),
		signalLockedDesc: prometheus.NewDesc(
			"gohome_lgtv_signal_locked",
			"Whether the MAIN video output sink currently has an active signal lock (1=locked, 0=no signal)",
			dev, nil,
		),
		videoWidthDesc: prometheus.NewDesc(
			"gohome_lgtv_video_width_pixels",
			"Active MAIN video output width in pixels",
			dev, nil,
		),
		videoHeightDesc: prometheus.NewDesc(
			"gohome_lgtv_video_height_pixels",
			"Active MAIN video output height in pixels",
			dev, nil,
		),
		videoFrameRateDesc: prometheus.NewDesc(
			"gohome_lgtv_video_frame_rate_hz",
			"Active MAIN video output frame rate in hertz",
			dev, nil,
		),
		videoGameModeDesc: prometheus.NewDesc(
			"gohome_lgtv_video_game_mode",
			"Whether low-latency Game Mode is active on the MAIN video sink (1=on, 0=off)",
			dev, nil,
		),
		videoALLMDesc: prometheus.NewDesc(
			"gohome_lgtv_video_allm_enabled",
			"Whether HDMI Auto Low Latency Mode (ALLM) is enabled (1=on, 0=off)",
			dev, nil,
		),
		videoFreeSyncDesc: prometheus.NewDesc(
			"gohome_lgtv_video_freesync_enabled",
			"Whether FreeSync / VRR is enabled on the MAIN video sink (1=on, 0=off)",
			dev, nil,
		),
		videoHDRModeDesc: prometheus.NewDesc(
			"gohome_lgtv_video_hdr_mode_info",
			"Active HDR format on the MAIN video sink (value is always 1 when signal locked)",
			[]string{"device", "hdr_type"}, nil,
		),
		pictureModeDesc: prometheus.NewDesc(
			"gohome_lgtv_picture_mode_info",
			"Active picture mode, dynamic range, and input context (value is always 1 when reported)",
			[]string{"device", "mode", "dynamic_range", "input"}, nil,
		),
		pictureBacklightDesc: prometheus.NewDesc(
			"gohome_lgtv_picture_backlight_percent",
			"Active OLED pixel brightness / backlight setting (0-100)",
			dev, nil,
		),
		pictureContrastDesc: prometheus.NewDesc(
			"gohome_lgtv_picture_contrast",
			"Active picture contrast setting",
			dev, nil,
		),
		pictureBrightDesc: prometheus.NewDesc(
			"gohome_lgtv_picture_brightness",
			"Active picture black level / brightness setting",
			dev, nil,
		),
		pictureSharpnessDesc: prometheus.NewDesc(
			"gohome_lgtv_picture_sharpness",
			"Active picture sharpness setting",
			dev, nil,
		),
		pictureColorTempDesc: prometheus.NewDesc(
			"gohome_lgtv_picture_color_temperature",
			"Active picture colour temperature setting",
			dev, nil,
		),
		oledUsageHoursDesc: prometheus.NewDesc(
			"gohome_lgtv_oled_panel_usage_hours",
			"Cumulative OLED panel power-on hours reported by webOS oledepl",
			dev, nil,
		),
		oledRefreshTotalDesc: prometheus.NewDesc(
			"gohome_lgtv_oled_pixel_refresh_total",
			"Cumulative OLED pixel refresh cycles completed (short=OFFRS, long=JB)",
			[]string{"device", "kind"}, nil,
		),
		oledRefreshLastDesc: prometheus.NewDesc(
			"gohome_lgtv_oled_pixel_refresh_last_hours",
			"Panel usage hours at which the most recent pixel refresh cycle ran (short=OFFRS, long=JB)",
			[]string{"device", "kind"}, nil,
		),
		oledPanelTempDesc: prometheus.NewDesc(
			"gohome_lgtv_oled_panel_temperature_celsius",
			"OLED panel temperature sensor reading in degrees Celsius",
			dev, nil,
		),
		audioVolumeDesc: prometheus.NewDesc(
			"gohome_lgtv_audio_volume",
			"Master audio volume level reported by webOS",
			dev, nil,
		),
		audioMutedDesc: prometheus.NewDesc(
			"gohome_lgtv_audio_muted",
			"Whether master audio output is muted (1=muted, 0=unmuted)",
			dev, nil,
		),
		audioOutputDesc: prometheus.NewDesc(
			"gohome_lgtv_audio_output_info",
			"Active audio output route (value is always 1 when reported)",
			[]string{"device", "output"}, nil,
		),
		hdmiInputSignalDesc: prometheus.NewDesc(
			"gohome_lgtv_hdmi_input_signal",
			"Whether an external HDMI input port currently reports an active video signal (1=signal, 0=no signal)",
			[]string{"device", "port", "id"}, nil,
		),
	}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	c.scrapeOK.Describe(ch)
	c.lastSuccess.Describe(ch)
	for _, d := range []*prometheus.Desc{
		c.infoDesc,
		c.powerOnDesc,
		c.screenOnDesc,
		c.powerStateDesc,
		c.foregroundAppDesc,
		c.signalLockedDesc,
		c.videoWidthDesc,
		c.videoHeightDesc,
		c.videoFrameRateDesc,
		c.videoGameModeDesc,
		c.videoALLMDesc,
		c.videoFreeSyncDesc,
		c.videoHDRModeDesc,
		c.pictureModeDesc,
		c.pictureBacklightDesc,
		c.pictureContrastDesc,
		c.pictureBrightDesc,
		c.pictureSharpnessDesc,
		c.pictureColorTempDesc,
		c.oledUsageHoursDesc,
		c.oledRefreshTotalDesc,
		c.oledRefreshLastDesc,
		c.oledPanelTempDesc,
		c.audioVolumeDesc,
		c.audioMutedDesc,
		c.audioOutputDesc,
		c.hdmiInputSignalDesc,
	} {
		ch <- d
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), lgtvRequestTimeout)
	defer cancel()

	reading, err := c.client.FetchTelevisionStatus(ctx)

	c.mu.Lock()
	if err != nil {
		log.Printf("lgtv telemetry read failed: %v", err)
		c.scrapeOK.Set(0)
		c.scrapeOK.Collect(ch)
		c.lastSuccess.Collect(ch)
		c.mu.Unlock()
		return
	}
	c.scrapeOK.Set(1)
	c.lastSuccess.Set(float64(reading.ObservedAt.Unix()))
	c.mu.Unlock()

	c.scrapeOK.Collect(ch)
	c.lastSuccess.Collect(ch)

	device := reading.DeviceName
	ch <- gauge(c.powerOnDesc, boolGauge(reading.IsPowerOn()), device)
	ch <- gauge(c.screenOnDesc, boolGauge(reading.IsScreenOn()), device)
	for _, state := range AllPowerStates {
		ch <- gauge(c.powerStateDesc, boolGauge(reading.PowerState == state), device, string(state))
	}

	if !reading.Reachable {
		return
	}

	if reading.ModelName != "" || reading.FirmwareVersion != "" || reading.SDKVersion != "" {
		ch <- gauge(c.infoDesc, 1, device, reading.ModelName, reading.FirmwareVersion, reading.SDKVersion)
	}
	if reading.ForegroundAppID != "" {
		ch <- gauge(c.foregroundAppDesc, 1, device, reading.ForegroundAppID)
	}

	if v := reading.Video; v != nil {
		ch <- gauge(c.signalLockedDesc, boolGauge(v.Connected), device)
		if v.Connected {
			ch <- gauge(c.videoWidthDesc, float64(v.Width), device)
			ch <- gauge(c.videoHeightDesc, float64(v.Height), device)
			ch <- gauge(c.videoFrameRateDesc, v.FrameRateHz, device)
			ch <- gauge(c.videoGameModeDesc, boolGauge(v.GameMode), device)
			ch <- gauge(c.videoALLMDesc, boolGauge(v.ALLMEnabled), device)
			ch <- gauge(c.videoFreeSyncDesc, boolGauge(v.FreeSyncEnabled), device)
			if v.HDRType != "" {
				ch <- gauge(c.videoHDRModeDesc, 1, device, v.HDRType)
			}
		}
	}

	if p := reading.Picture; p != nil {
		if p.PictureMode != "" {
			ch <- gauge(c.pictureModeDesc, 1, device, p.PictureMode, p.DynamicRange, p.Input)
		}
		if p.Backlight != nil {
			ch <- gauge(c.pictureBacklightDesc, float64(*p.Backlight), device)
		}
		if p.Contrast != nil {
			ch <- gauge(c.pictureContrastDesc, float64(*p.Contrast), device)
		}
		if p.Brightness != nil {
			ch <- gauge(c.pictureBrightDesc, float64(*p.Brightness), device)
		}
		if p.Sharpness != nil {
			ch <- gauge(c.pictureSharpnessDesc, float64(*p.Sharpness), device)
		}
		if p.ColorTemperature != nil {
			ch <- gauge(c.pictureColorTempDesc, float64(*p.ColorTemperature), device)
		}
	}

	if o := reading.OLED; o != nil {
		if o.TotalUsageHours != nil {
			ch <- gauge(c.oledUsageHoursDesc, float64(*o.TotalUsageHours), device)
		}
		if o.ShortRefreshCount != nil {
			ch <- prometheus.MustNewConstMetric(c.oledRefreshTotalDesc, prometheus.CounterValue, float64(*o.ShortRefreshCount), device, "short")
		}
		if o.LongRefreshCount != nil {
			ch <- prometheus.MustNewConstMetric(c.oledRefreshTotalDesc, prometheus.CounterValue, float64(*o.LongRefreshCount), device, "long")
		}
		if o.ShortRefreshLastHours != nil {
			ch <- gauge(c.oledRefreshLastDesc, float64(*o.ShortRefreshLastHours), device, "short")
		}
		if o.LongRefreshLastHours != nil {
			ch <- gauge(c.oledRefreshLastDesc, float64(*o.LongRefreshLastHours), device, "long")
		}
		if o.PanelTemperatureCelsius != nil {
			ch <- gauge(c.oledPanelTempDesc, *o.PanelTemperatureCelsius, device)
		}
	}

	if a := reading.Audio; a != nil {
		if a.Volume != nil {
			ch <- gauge(c.audioVolumeDesc, float64(*a.Volume), device)
		}
		if a.Muted != nil {
			ch <- gauge(c.audioMutedDesc, boolGauge(*a.Muted), device)
		}
		if a.SoundOutput != "" {
			ch <- gauge(c.audioOutputDesc, 1, device, a.SoundOutput)
		}
	}

	for _, in := range reading.Inputs {
		ch <- gauge(c.hdmiInputSignalDesc, boolGauge(in.SignalPresent), device, strconv.FormatUint(uint64(in.Port), 10), in.ID)
	}
}

func gauge(desc *prometheus.Desc, value float64, labels ...string) prometheus.Metric {
	return prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value, labels...)
}

func boolGauge(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
