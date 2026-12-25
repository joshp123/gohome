package daikin

import (
	"context"
	"log"
	"strconv"
	"time"

	"github.com/joshp123/gohome/internal/core"
	"github.com/prometheus/client_golang/prometheus"
)

// managementPointMetrics are labelled with the unit and the management point inside it.
var managementPointMetrics = map[string]*prometheus.Desc{
	"on_off":                      managementPointMetric("on_off", "On/off mode for the management point (1=on, 0=off)"),
	"operation_mode":              managementPointMetric("operation_mode", "Operation mode reported by the management point (1=active)", "mode"),
	"room_temperature_celsius":    managementPointMetric("room_temperature_celsius", "Reported room temperature (celsius)"),
	"outdoor_temperature_celsius": managementPointMetric("outdoor_temperature_celsius", "Reported outdoor temperature (celsius)"),
	"room_humidity_percent":       managementPointMetric("room_humidity_percent", "Reported room humidity (%)"),
	"setpoint_celsius":            managementPointMetric("setpoint_celsius", "Setpoint temperature for each operation mode (celsius)", "operation_mode", "setpoint"),
	"error_state":                 managementPointMetric("error_state", "Whether the unit reports error state (1=error, 0=ok)"),
	"warning_state":               managementPointMetric("warning_state", "Whether the unit reports warning state (1=warning, 0=ok)"),
	"caution_state":               managementPointMetric("caution_state", "Whether the unit reports caution state (1=caution, 0=ok)"),
	"holiday_mode_active":         managementPointMetric("holiday_mode_active", "Whether holiday mode is active (1=active, 0=inactive)"),
	"device_timestamp_seconds":    managementPointMetric("device_timestamp_seconds", "Timestamp of the gateway device response"),
	"error_code_info":             managementPointMetric("error_code_info", "Raw device error code (including the no-error code)", "code"),
	"firmware_info":               managementPointMetric("firmware_info", "Reported firmware and software versions", "firmware", "software", "model"),
	"powerful_mode":               managementPointMetric("powerful_mode", "Configured powerful mode (1=on, 0=off)"),
	"powerful_mode_active":        managementPointMetric("powerful_mode_active", "Whether powerful mode is active"),
	"holiday_mode_enabled":        managementPointMetric("holiday_mode_enabled", "Whether holiday mode is enabled"),
	"fan_mode":                    managementPointMetric("fan_mode", "Configured fan speed mode for each operation mode (1=selected)", "operation_mode", "mode"),
	"fan_speed_level":             managementPointMetric("fan_speed_level", "Configured fan speed level; device scale, not RPM or percent", "operation_mode", "mode"),
	"fan_direction":               managementPointMetric("fan_direction", "Configured fan direction for each operation mode (1=selected)", "operation_mode", "axis", "direction"),
	"schedule_mode":               managementPointMetric("schedule_mode", "Selected schedule mode (1=selected)", "mode"),
	"schedule_enabled":            managementPointMetric("schedule_enabled", "Whether scheduling is enabled for this mode", "mode"),
	"schedule_selected":           managementPointMetric("schedule_selected", "Selected schedule identifier (1=selected)", "mode", "schedule"),
}

func managementPointMetric(name, help string, labels ...string) *prometheus.Desc {
	return prometheus.NewDesc("gohome_daikin_"+name, help, append([]string{"unit_id", "unit_name", "embedded_id"}, labels...), nil)
}

var (
	cloudConnectedMetric  = prometheus.NewDesc("gohome_daikin_cloud_connected", "Whether the unit reports cloud connectivity (1=up, 0=down)", []string{"unit_id", "unit_name"}, nil)
	energyHistoryMetric   = prometheus.NewDesc("gohome_daikin_electricity_consumption_kwh", "Completed raw electricity bucket, timestamped at its interval start; never sum across resolutions", []string{"unit_id", "unit_name", "embedded_id", "operation_mode", "resolution"}, nil)
	energySlotMetric      = prometheus.NewDesc("gohome_daikin_electricity_slot_kwh", "Raw electrical consumption bucket; slots are zero-based API array indices", []string{"unit_id", "unit_name", "embedded_id", "operation_mode", "resolution", "slot"}, nil)
	energySlotStartMetric = prometheus.NewDesc("gohome_daikin_electricity_slot_start_timestamp_seconds", "Start of the electrical consumption bucket in gateway local calendar time", []string{"unit_id", "unit_name", "embedded_id", "operation_mode", "resolution", "slot"}, nil)
	energyObservedMetric  = prometheus.NewDesc("gohome_daikin_electricity_observed_timestamp_seconds", "Gateway timestamp anchoring the consumption arrays", []string{"unit_id", "unit_name"}, nil)

	scrapeSuccessMetric = prometheus.NewDesc("gohome_daikin_scrape_success", "Last scrape success (1=ok, 0=error)", nil, nil)
	lastSuccessMetric   = prometheus.NewDesc("gohome_daikin_last_success_timestamp_seconds", "Last successful source read (epoch seconds)", nil, nil)

	rateLimitMetric           = prometheus.NewDesc("gohome_daikin_rate_limit", "Daikin rate limit ceilings", []string{"window"}, nil)
	rateLimitRemainingMetric  = prometheus.NewDesc("gohome_daikin_rate_limit_remaining", "Daikin remaining requests for the window", []string{"window"}, nil)
	rateLimitRetryAfterMetric = prometheus.NewDesc("gohome_daikin_rate_limit_retry_after_seconds", "Retry-after seconds returned by the Daikin API", nil, nil)
	rateLimitResetAfterMetric = prometheus.NewDesc("gohome_daikin_rate_limit_reset_after_seconds", "Rate limit reset time (seconds) returned by the Daikin API", nil, nil)
	lastStatusCodeMetric      = prometheus.NewDesc("gohome_daikin_last_status_code", "Last HTTP status code returned by the Daikin API", nil, nil)
)

// MetricsCollector collects Daikin unit health metrics.
type MetricsCollector struct {
	client *Client
}

func NewMetricsCollector(client *Client) *MetricsCollector {
	return &MetricsCollector{client: client}
}

func (c *MetricsCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, desc := range managementPointMetrics {
		ch <- desc
	}
	for _, desc := range []*prometheus.Desc{
		cloudConnectedMetric, energyHistoryMetric, energySlotMetric, energySlotStartMetric, energyObservedMetric,
		scrapeSuccessMetric, lastSuccessMetric,
		rateLimitMetric, rateLimitRemainingMetric, rateLimitRetryAfterMetric, rateLimitResetAfterMetric, lastStatusCodeMetric,
	} {
		ch <- desc
	}
}

func (c *MetricsCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	states, err := c.client.DeviceStates(ctx)
	if err != nil {
		log.Printf("daikin source read failed: %v", err)
	}
	for _, state := range states {
		collectUnit(ch, state)
	}

	gauge := func(desc *prometheus.Desc, value float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, value, labels...)
	}
	gauge(scrapeSuccessMetric, core.BoolMetricValue(err == nil))
	if readAt := c.client.lastSuccessfulRead(); !readAt.IsZero() {
		gauge(lastSuccessMetric, float64(readAt.Unix()))
	}
	limits := c.client.RateLimits()
	gauge(rateLimitMetric, float64(limits.Minute), "minute")
	gauge(rateLimitMetric, float64(limits.Day), "day")
	gauge(rateLimitRemainingMetric, float64(limits.RemainingMinute), "minute")
	gauge(rateLimitRemainingMetric, float64(limits.RemainingDay), "day")
	gauge(rateLimitRetryAfterMetric, float64(limits.RetryAfter))
	gauge(rateLimitResetAfterMetric, float64(limits.ResetAfter))
	gauge(lastStatusCodeMetric, float64(limits.LastStatusCode))
}

func collectUnit(ch chan<- prometheus.Metric, state DeviceState) {
	device := state.Device
	ch <- prometheus.MustNewConstMetric(cloudConnectedMetric, prometheus.GaugeValue, core.BoolMetricValue(device.CloudConnected), device.ID, device.Name)
	for _, mp := range state.ManagementPoints {
		collectManagementPoint(ch, state, mp)
	}

	readings, energyErr := state.energyReadings()
	if energyErr != nil {
		log.Printf("daikin energy decode failed: %v", energyErr)
	} else if len(readings) > 0 {
		ch <- prometheus.MustNewConstMetric(energyObservedMetric, prometheus.GaugeValue, float64(state.Timestamp.Unix()), device.ID, device.Name)
		latest := map[string]EnergyReading{}
		for _, reading := range readings {
			if !reading.End.After(state.Timestamp.Add(-2 * time.Hour)) {
				key := reading.EmbeddedID + "/" + reading.Mode + "/" + reading.Resolution
				if previous, ok := latest[key]; !ok || reading.Start.After(previous.Start) {
					latest[key] = reading
				}
			}
		}
		for _, reading := range latest {
			metric := prometheus.MustNewConstMetric(energyHistoryMetric, prometheus.GaugeValue, reading.KWh, device.ID, device.Name, reading.EmbeddedID, reading.Mode, reading.Resolution)
			ch <- prometheus.NewMetricWithTimestamp(reading.Start, metric)
		}
		for _, reading := range readings {
			labels := []string{device.ID, device.Name, reading.EmbeddedID, reading.Mode, reading.Resolution, strconv.Itoa(reading.Slot)}
			ch <- prometheus.MustNewConstMetric(energySlotMetric, prometheus.GaugeValue, reading.KWh, labels...)
			ch <- prometheus.MustNewConstMetric(energySlotStartMetric, prometheus.GaugeValue, float64(reading.Start.Unix()), labels...)
		}
	}
}

func collectManagementPoint(ch chan<- prometheus.Metric, state DeviceState, mp managementPoint) {
	emit := func(name string, value float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(managementPointMetrics[name], prometheus.GaugeValue, value, append([]string{state.Device.ID, state.Device.Name, mp.EmbeddedID}, labels...)...)
	}
	emitFlag := func(name string, flag *boolValue) {
		if flag != nil {
			emit(name, core.BoolMetricValue(flag.Value))
		}
	}
	if mp.OnOffMode != nil {
		emit("on_off", core.BoolMetricValue(mp.OnOffMode.Value == "on"))
	}
	if mp.OperationMode != nil {
		emit("operation_mode", 1, mp.OperationMode.Value)
	}
	if mp.SensoryData != nil {
		for metric, sensor := range map[string]string{
			"room_temperature_celsius": "roomTemperature", "outdoor_temperature_celsius": "outdoorTemperature", "room_humidity_percent": "roomHumidity",
		} {
			if reading := mp.SensoryData.Value[sensor].Value; reading != nil {
				emit(metric, *reading)
			}
		}
	}
	if mp.TemperatureControl != nil {
		for operationMode, control := range mp.TemperatureControl.Value.OperationModes {
			for name, setpoint := range control.Setpoints {
				if setpoint.Value != nil {
					emit("setpoint_celsius", *setpoint.Value, operationMode, name)
				}
			}
		}
	}
	emitFlag("error_state", mp.IsInErrorState)
	emitFlag("warning_state", mp.IsInWarningState)
	emitFlag("caution_state", mp.IsInCautionState)
	emitFlag("holiday_mode_active", mp.IsHolidayModeActive)
	if !state.Timestamp.IsZero() {
		emit("device_timestamp_seconds", float64(state.Timestamp.Unix()))
	}
	if mp.ErrorCode != nil {
		emit("error_code_info", 1, mp.ErrorCode.Value)
	}
	if mp.FirmwareVersion != nil || mp.SoftwareVersion != nil || mp.ModelInfo != nil {
		value := func(v *stringValue) string {
			if v == nil {
				return ""
			}
			return v.Value
		}
		emit("firmware_info", 1, value(mp.FirmwareVersion), value(mp.SoftwareVersion), value(mp.ModelInfo))
	}
	if mp.PowerfulMode != nil {
		if mp.PowerfulMode.Value == "on" {
			emit("powerful_mode", 1)
		} else if mp.PowerfulMode.Value == "off" {
			emit("powerful_mode", 0)
		}
	}
	emitFlag("powerful_mode_active", mp.IsPowerfulModeActive)
	if mp.HolidayMode != nil && mp.HolidayMode.Value.Enabled != nil {
		emit("holiday_mode_enabled", core.BoolMetricValue(*mp.HolidayMode.Value.Enabled))
	}
	if mp.FanControl != nil {
		for mode, fan := range mp.FanControl.Value.OperationModes {
			if fan.FanSpeed != nil {
				if fan.FanSpeed.CurrentMode != nil {
					emit("fan_mode", 1, mode, fan.FanSpeed.CurrentMode.Value)
				}
				for speed, value := range fan.FanSpeed.Modes {
					if value.Value != nil {
						emit("fan_speed_level", *value.Value, mode, speed)
					}
				}
			}
			for axis, direction := range fan.FanDirection {
				if direction.CurrentMode != nil {
					emit("fan_direction", 1, mode, axis, direction.CurrentMode.Value)
				}
			}
		}
	}
	if mp.Schedule != nil {
		if mp.Schedule.Value.CurrentMode != nil {
			emit("schedule_mode", 1, mp.Schedule.Value.CurrentMode.Value)
		}
		for mode, schedule := range mp.Schedule.Value.Modes {
			if schedule.Enabled != nil {
				emit("schedule_enabled", core.BoolMetricValue(schedule.Enabled.Value), mode)
			}
			if schedule.CurrentSchedule != nil {
				emit("schedule_selected", 1, mode, schedule.CurrentSchedule.Value)
			}
		}
	}
}
