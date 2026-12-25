package lgtv

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/joshp123/gohome/internal/core"
	lgtvv1 "github.com/joshp123/gohome/proto/gen/plugins/lgtv/v1"
	"github.com/prometheus/client_golang/prometheus"
)

func televisionDesc(name, help string, extraLabels ...string) *prometheus.Desc {
	return prometheus.NewDesc("gohome_lgtv_"+name, help, append([]string{"device"}, extraLabels...), nil)
}

var (
	scrapeSuccessDesc = prometheus.NewDesc("gohome_lgtv_scrape_success", "Last LG TV telemetry scrape success (1=ok including clean standby/off, 0=error)", nil, nil)
	lastSuccessDesc   = prometheus.NewDesc("gohome_lgtv_last_success_timestamp_seconds", "Last successful LG TV telemetry read (epoch seconds)", nil, nil)

	infoDesc             = televisionDesc("info", "LG TV model, firmware, and webOS SDK metadata", "model", "firmware", "sdk")
	powerOnDesc          = televisionDesc("power_on", "Whether the TV is powered on (1=active or screen_off, 0=off or standby)")
	screenOnDesc         = televisionDesc("screen_on", "Whether the TV display panel is actively lit (1=active, 0=screen off or standby)")
	powerStateDesc       = televisionDesc("power_state", "Current normalized TV power state (1 for active state, 0 for others)", "state")
	foregroundAppDesc    = televisionDesc("foreground_app_info", "Active foreground webOS app or HDMI input ID (value is always 1 when reported)", "app_id")
	signalLockedDesc     = televisionDesc("signal_locked", "Whether the MAIN video output sink currently has an active signal lock (1=locked, 0=no signal)")
	videoWidthDesc       = televisionDesc("video_width_pixels", "Active MAIN video output width in pixels")
	videoHeightDesc      = televisionDesc("video_height_pixels", "Active MAIN video output height in pixels")
	videoFrameRateDesc   = televisionDesc("video_frame_rate_hz", "Active MAIN video output frame rate in hertz")
	videoGameModeDesc    = televisionDesc("video_game_mode", "Whether low-latency Game Mode is active on the MAIN video sink (1=on, 0=off)")
	videoALLMDesc        = televisionDesc("video_allm_enabled", "Whether HDMI Auto Low Latency Mode (ALLM) is enabled (1=on, 0=off)")
	videoFreeSyncDesc    = televisionDesc("video_freesync_enabled", "Whether FreeSync / VRR is enabled on the MAIN video sink (1=on, 0=off)")
	videoHDRModeDesc     = televisionDesc("video_hdr_mode_info", "Active HDR format on the MAIN video sink (value is always 1 when signal locked)", "hdr_type")
	pictureModeDesc      = televisionDesc("picture_mode_info", "Active picture mode, dynamic range, and input context (value is always 1 when reported)", "mode", "dynamic_range", "input")
	pictureBacklightDesc = televisionDesc("picture_backlight_percent", "Active OLED pixel brightness / backlight setting (0-100)")
	pictureContrastDesc  = televisionDesc("picture_contrast", "Active picture contrast setting")
	pictureBrightDesc    = televisionDesc("picture_brightness", "Active picture black level / brightness setting")
	pictureSharpnessDesc = televisionDesc("picture_sharpness", "Active picture sharpness setting")
	pictureColorTempDesc = televisionDesc("picture_color_temperature", "Active picture colour temperature setting")
	oledUsageHoursDesc   = televisionDesc("oled_panel_usage_hours", "Cumulative OLED panel power-on hours reported by webOS oledepl")
	oledRefreshTotalDesc = televisionDesc("oled_pixel_refresh_total", "Cumulative OLED pixel refresh cycles completed (short=OFFRS, long=JB)", "kind")
	oledRefreshLastDesc  = televisionDesc("oled_pixel_refresh_last_hours", "Panel usage hours at which the most recent pixel refresh cycle ran (short=OFFRS, long=JB)", "kind")
	oledPanelTempDesc    = televisionDesc("oled_panel_temperature_celsius", "OLED panel temperature sensor reading in degrees Celsius")
	audioVolumeDesc      = televisionDesc("audio_volume", "Master audio volume level reported by webOS")
	audioMutedDesc       = televisionDesc("audio_muted", "Whether master audio output is muted (1=muted, 0=unmuted)")
	audioOutputDesc      = televisionDesc("audio_output_info", "Active audio output route (value is always 1 when reported)", "output")
	hdmiInputSignalDesc  = televisionDesc("hdmi_input_signal", "Whether an external HDMI input port currently reports an active video signal (1=signal, 0=no signal)", "port", "id")
)

// MetricsCollector reads the TV at every scrape.
type MetricsCollector struct {
	client *Client

	mu          sync.Mutex
	lastSuccess time.Time
}

func NewMetricsCollector(client *Client) *MetricsCollector {
	return &MetricsCollector{client: client}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, desc := range []*prometheus.Desc{scrapeSuccessDesc, lastSuccessDesc, infoDesc, powerOnDesc, screenOnDesc, powerStateDesc, foregroundAppDesc, signalLockedDesc, videoWidthDesc, videoHeightDesc, videoFrameRateDesc, videoGameModeDesc, videoALLMDesc, videoFreeSyncDesc, videoHDRModeDesc, pictureModeDesc, pictureBacklightDesc, pictureContrastDesc, pictureBrightDesc, pictureSharpnessDesc, pictureColorTempDesc, oledUsageHoursDesc, oledRefreshTotalDesc, oledRefreshLastDesc, oledPanelTempDesc, audioVolumeDesc, audioMutedDesc, audioOutputDesc, hdmiInputSignalDesc} {
		ch <- desc
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), lgtvRequestTimeout)
	defer cancel()

	reading, err := c.client.FetchTelevisionStatus(ctx)
	ch <- gauge(scrapeSuccessDesc, core.BoolMetricValue(err == nil))
	if err == nil {
		c.lastSuccess = reading.ObservedAt.AsTime()
	}
	if !c.lastSuccess.IsZero() {
		ch <- gauge(lastSuccessDesc, float64(c.lastSuccess.Unix()))
	}
	if err != nil {
		log.Printf("lgtv telemetry read failed: %v", err)
		return
	}

	device := reading.DeviceName
	if reading.PowerState == lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_UNSPECIFIED {
		log.Printf("lgtv power state unknown (raw %q)", reading.PowerStateRaw)
	} else {
		screenOn := reading.PowerState == lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE
		powerOn := screenOn || reading.PowerState == lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_SCREEN_OFF
		ch <- gauge(powerOnDesc, core.BoolMetricValue(powerOn), device)
		ch <- gauge(screenOnDesc, core.BoolMetricValue(screenOn), device)
		for state, label := range powerStateLabels {
			ch <- gauge(powerStateDesc, core.BoolMetricValue(reading.PowerState == state), device, label)
		}
	}

	if !reading.Reachable {
		return
	}

	if reading.ModelName != "" || reading.FirmwareVersion != "" || reading.SdkVersion != "" {
		ch <- gauge(infoDesc, 1, device, reading.ModelName, reading.FirmwareVersion, reading.SdkVersion)
	}
	if reading.ForegroundAppId != "" {
		ch <- gauge(foregroundAppDesc, 1, device, reading.ForegroundAppId)
	}

	if v := reading.Video; v != nil {
		ch <- gauge(signalLockedDesc, core.BoolMetricValue(v.Connected), device)
		if v.Connected {
			ch <- gauge(videoWidthDesc, float64(v.Width), device)
			ch <- gauge(videoHeightDesc, float64(v.Height), device)
			ch <- gauge(videoFrameRateDesc, v.FrameRateHz, device)
			core.EmitBoolMetricIfPresent(ch, videoGameModeDesc, v.GameMode, device)
			core.EmitBoolMetricIfPresent(ch, videoALLMDesc, v.AllmEnabled, device)
			core.EmitBoolMetricIfPresent(ch, videoFreeSyncDesc, v.FreesyncEnabled, device)
			if v.HdrType != "" {
				ch <- gauge(videoHDRModeDesc, 1, device, v.HdrType)
			}
		}
	}

	if p := reading.Picture; p != nil {
		if p.PictureMode != "" {
			ch <- gauge(pictureModeDesc, 1, device, p.PictureMode, p.DynamicRange, p.Input)
		}
		core.EmitMetricIfPresent(ch, pictureBacklightDesc, prometheus.GaugeValue, p.Backlight, device)
		core.EmitMetricIfPresent(ch, pictureContrastDesc, prometheus.GaugeValue, p.Contrast, device)
		core.EmitMetricIfPresent(ch, pictureBrightDesc, prometheus.GaugeValue, p.Brightness, device)
		core.EmitMetricIfPresent(ch, pictureSharpnessDesc, prometheus.GaugeValue, p.Sharpness, device)
		core.EmitMetricIfPresent(ch, pictureColorTempDesc, prometheus.GaugeValue, p.ColorTemperature, device)
	}

	if o := reading.Oled; o != nil {
		core.EmitMetricIfPresent(ch, oledUsageHoursDesc, prometheus.GaugeValue, o.TotalUsageHours, device)
		core.EmitMetricIfPresent(ch, oledRefreshTotalDesc, prometheus.CounterValue, o.ShortRefreshCount, device, "short")
		core.EmitMetricIfPresent(ch, oledRefreshTotalDesc, prometheus.CounterValue, o.LongRefreshCount, device, "long")
		core.EmitMetricIfPresent(ch, oledRefreshLastDesc, prometheus.GaugeValue, o.ShortRefreshLastHours, device, "short")
		core.EmitMetricIfPresent(ch, oledRefreshLastDesc, prometheus.GaugeValue, o.LongRefreshLastHours, device, "long")
		core.EmitMetricIfPresent(ch, oledPanelTempDesc, prometheus.GaugeValue, o.PanelTemperatureCelsius, device)
	}

	if a := reading.Audio; a != nil {
		core.EmitMetricIfPresent(ch, audioVolumeDesc, prometheus.GaugeValue, a.Volume, device)
		core.EmitBoolMetricIfPresent(ch, audioMutedDesc, a.Muted, device)
		if a.SoundOutput != "" {
			ch <- gauge(audioOutputDesc, 1, device, a.SoundOutput)
		}
	}

	for _, in := range reading.Inputs {
		ch <- gauge(hdmiInputSignalDesc, core.BoolMetricValue(in.SignalPresent), device, strconv.FormatUint(uint64(in.Port), 10), in.Id)
	}
}

func gauge(desc *prometheus.Desc, value float64, labels ...string) prometheus.Metric {
	return prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value, labels...)
}
