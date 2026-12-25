package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/joshp123/gohome/internal/node"
	"github.com/joshp123/gohome/internal/render"
	airgradientv1 "github.com/joshp123/gohome/proto/gen/plugins/airgradient/v1"
	brotherv1 "github.com/joshp123/gohome/proto/gen/plugins/brother/v1"
	casambiv1 "github.com/joshp123/gohome/proto/gen/plugins/casambi/v1"
	daikinv1 "github.com/joshp123/gohome/proto/gen/plugins/daikin/v1"
	growattv1 "github.com/joshp123/gohome/proto/gen/plugins/growatt/v1"
	internetv1 "github.com/joshp123/gohome/proto/gen/plugins/internet/v1"
	lgtvv1 "github.com/joshp123/gohome/proto/gen/plugins/lgtv/v1"
	p1v1 "github.com/joshp123/gohome/proto/gen/plugins/p1_homewizard/v1"
	shellyv1 "github.com/joshp123/gohome/proto/gen/plugins/shelly/v1"
	sonosv1 "github.com/joshp123/gohome/proto/gen/plugins/sonos/v1"
	tadov1 "github.com/joshp123/gohome/proto/gen/plugins/tado/v1"
	unifiv1 "github.com/joshp123/gohome/proto/gen/plugins/unifi/v1"
	weheatv1 "github.com/joshp123/gohome/proto/gen/plugins/weheat/v1"
)

// fieldList is the two-column view of one reply.
type fieldList []render.KeyValue

func (f *fieldList) add(key, format string, values ...any) {
	*f = append(*f, render.KeyValue{Key: key, Value: fmt.Sprintf(format, values...)})
}

// addIfPresent adds a line for a reading the device gave. A missing reading has no line.
func addIfPresent[T any](f *fieldList, key, format string, value *T) {
	if value != nil {
		f.add(key, format, *value)
	}
}

func (f *fieldList) addText(key, text string) {
	if text != "" {
		f.add(key, "%s", text)
	}
}

func orDash[T any](format string, value *T) string {
	if value == nil {
		return "-"
	}
	return fmt.Sprintf(format, *value)
}

func localTime(t time.Time) string { return t.Local().Format(time.RFC3339) }

func showP1Reading(out render.Renderer, reply *p1v1.GetReadingResponse) error {
	r := reply.GetReading()
	var f fieldList
	addIfPresent(&f, "meter_model", "%s", r.MeterModel)
	addIfPresent(&f, "active_power_w", "%.0f W", r.ActivePowerWatts)
	addIfPresent(&f, "active_current_a", "%.1f A", r.ActiveCurrentAmperes)
	addIfPresent(&f, "active_tariff", "T%d", r.ActiveTariff)
	addIfPresent(&f, "import_t1_kwh", "%.1f kWh", r.TotalImportT1Kwh)
	addIfPresent(&f, "import_t2_kwh", "%.1f kWh", r.TotalImportT2Kwh)
	addIfPresent(&f, "export_t1_kwh", "%.1f kWh", r.TotalExportT1Kwh)
	addIfPresent(&f, "export_t2_kwh", "%.1f kWh", r.TotalExportT2Kwh)
	addIfPresent(&f, "long_power_failures", "%.0f", r.LongPowerFailCount)
	var latest *p1v1.PowerFailureRecord
	for _, failure := range r.GetPowerFailureEvents() {
		if latest == nil || failure.GetRestoredAt().AsTime().After(latest.GetRestoredAt().AsTime()) {
			latest = failure
		}
	}
	if latest != nil {
		f.add("last_power_failure", "%s (%.0fs)", localTime(latest.GetRestoredAt().AsTime()), latest.GetDurationSeconds())
	}
	return out.WriteKeyValues(f)
}

func showP1Info(out render.Renderer, reply *p1v1.GetInfoResponse) error {
	info := reply.GetInfo()
	return out.WriteKeyValues(fieldList{
		{Key: "product", Value: info.GetProductName()},
		{Key: "type", Value: info.GetProductType()},
		{Key: "firmware", Value: info.GetFirmwareVersion()},
		{Key: "api_version", Value: info.GetApiVersion()},
	})
}

func showWeheatTelemetry(out render.Renderer, reply *weheatv1.GetLatestTelemetryResponse) error {
	t := reply.GetTelemetry()
	var f fieldList
	f.add("heat_pump_id", "%s", t.GetHeatPumpId())
	if t.GetObservedAt() != nil {
		f.add("observed_at", "%s", localTime(t.GetObservedAt().AsTime()))
	}
	addIfPresent(&f, "state_code", "%d", t.OperatingStateCode)
	addIfPresent(&f, "water_out_c", "%.1f C", t.WaterOutCelsius)
	addIfPresent(&f, "water_in_c", "%.1f C", t.WaterInCelsius)
	if t.WaterOutCelsius != nil && t.WaterInCelsius != nil {
		f.add("delta_t_c", "%.1f C", t.GetWaterOutCelsius()-t.GetWaterInCelsius())
	}
	addIfPresent(&f, "tank_top_c", "%.1f C", t.TankTopCelsius)
	addIfPresent(&f, "tank_bottom_c", "%.1f C", t.TankBottomCelsius)
	addIfPresent(&f, "compressor_rpm", "%.0f rpm", t.CompressorRpm)
	addIfPresent(&f, "electricity_in_w", "%d W", t.ElectricityInWatts)
	addIfPresent(&f, "heat_out_w", "%d W", t.HeatOutWatts)
	if t.GetElectricityInWatts() > 100 && t.GetHeatOutWatts() > 0 {
		f.add("live_cop", "%.2f", float64(t.GetHeatOutWatts())/float64(t.GetElectricityInWatts()))
	}
	return out.WriteKeyValues(f)
}

func showWeheatEnergy(out render.Renderer, reply *weheatv1.GetEnergySummaryResponse) error {
	s := reply.GetSummary()
	var f fieldList
	addIfPresent(&f, "electricity_in_heating_kwh", "%.1f kWh", s.ElectricityInHeatingKwh)
	addIfPresent(&f, "heat_out_heating_kwh", "%.1f kWh", s.HeatOutHeatingKwh)
	addIfPresent(&f, "electricity_in_dhw_kwh", "%.1f kWh", s.ElectricityInDhwKwh)
	addIfPresent(&f, "heat_out_dhw_kwh", "%.1f kWh", s.HeatOutDhwKwh)
	return out.WriteKeyValues(f)
}

func showTadoZones(out render.Renderer, reply *tadov1.ListZonesResponse) error {
	var rows [][]string
	for _, zone := range reply.GetZones() {
		rows = append(rows, []string{zone.GetName(), zone.GetId()})
	}
	return out.WriteTable([]string{"ZONE", "ID"}, rows)
}

func showDaikinUnits(out render.Renderer, reply *daikinv1.ListUnitsResponse) error {
	var rows [][]string
	for _, unit := range reply.GetUnits() {
		rows = append(rows, []string{unit.GetName(), unit.GetModel(), unit.GetId()})
	}
	return out.WriteTable([]string{"UNIT", "MODEL", "ID"}, rows)
}

func daikinStatus(ctx context.Context, n *node.Node, out render.Renderer, args []string) error {
	if len(args) > 1 {
		return usageErrorf("takes one unit id")
	}
	request := &daikinv1.GetUnitStatusRequest{}
	if len(args) == 1 {
		request.UnitId = args[0]
	}
	reply, err := daikinv1.NewDaikinServiceClient(n.Conn).GetUnitStatus(ctx, request)
	return showReply(out, reply, err, func(out render.Renderer, reply *daikinv1.GetUnitStatusResponse) error {
		s := reply.GetStatus()
		var f fieldList
		f.add("name", "%s", s.GetName())
		f.add("model", "%s", s.GetModel())
		f.add("cloud_connected", "%t", s.GetCloudConnected())
		addIfPresent(&f, "power", "%s", s.OnOffMode)
		addIfPresent(&f, "mode", "%s", s.OperationMode)
		addIfPresent(&f, "room_temp_c", "%.1f C", s.RoomTemperatureCelsius)
		addIfPresent(&f, "outdoor_temp_c", "%.1f C", s.OutdoorTemperatureCelsius)
		return out.WriteKeyValues(f)
	})
}

func showGrowattPlant(out render.Renderer, reply *growattv1.GetPlantStatusResponse) error {
	s := reply.GetStatus()
	var f fieldList
	addIfPresent(&f, "current_power_w", "%.0f W", s.CurrentPowerWatts)
	f.add("plant", "%s", s.GetPlant().GetName())
	addIfPresent(&f, "today_kwh", "%.2f kWh", s.TodayEnergyKwh)
	addIfPresent(&f, "month_kwh", "%.1f kWh", s.MonthlyEnergyKwh)
	addIfPresent(&f, "year_kwh", "%.1f kWh", s.YearlyEnergyKwh)
	addIfPresent(&f, "total_kwh", "%.1f kWh", s.TotalEnergyKwh)
	f.add("last_update", "%s", s.GetLastUpdateTime())
	return out.WriteKeyValues(f)
}

func showAirQuality(out render.Renderer, reply *airgradientv1.GetCurrentResponse) error {
	r := reply.GetReading()
	var f fieldList
	f.addText("serial", r.GetSerial())
	f.addText("model", r.GetModel())
	f.addText("firmware", r.GetFirmware())
	f.addText("led_mode", r.GetLedMode())
	addIfPresent(&f, "co2_ppm", "%.2f ppm", r.Co2Ppm)
	addIfPresent(&f, "pm01_ugm3", "%.2f ug/m3", r.Pm01Ugm3)
	addIfPresent(&f, "pm02_ugm3", "%.2f ug/m3", r.Pm02Ugm3)
	addIfPresent(&f, "pm02_comp_ugm3", "%.2f ug/m3", r.Pm02CompensatedUgm3)
	addIfPresent(&f, "pm10_ugm3", "%.2f ug/m3", r.Pm10Ugm3)
	addIfPresent(&f, "temperature_c", "%.2f C", r.TemperatureCelsius)
	addIfPresent(&f, "temperature_comp_c", "%.2f C", r.TemperatureCompensatedCelsius)
	addIfPresent(&f, "humidity_percent", "%.2f %%", r.HumidityPercent)
	addIfPresent(&f, "humidity_comp_percent", "%.2f %%", r.HumidityCompensatedPercent)
	addIfPresent(&f, "tvoc_index", "%.2f", r.TvocIndex)
	addIfPresent(&f, "nox_index", "%.2f", r.NoxIndex)
	addIfPresent(&f, "wifi_rssi_dbm", "%.2f dBm", r.WifiRssiDbm)
	addIfPresent(&f, "boot_count", "%.2f", r.BootCount)
	return out.WriteKeyValues(f)
}

func showShellyCovers(out render.Renderer, reply *shellyv1.ListCoversResponse) error {
	var rows [][]string
	for _, cover := range reply.GetCovers() {
		state := cover.GetState()
		if cover.GetReadError() != "" {
			state = "error: " + cover.GetReadError()
		}
		rows = append(rows, []string{cover.GetName(), orDash("%d%%", cover.PositionPercent), state, cover.GetAddress()})
	}
	return out.WriteTable([]string{"COVER", "POSITION", "STATE", "ADDRESS"}, rows)
}

func showSonosPlayback(out render.Renderer, reply *sonosv1.GetPlaybackResponse) error {
	var rows [][]string
	for _, zone := range reply.GetZones() {
		var title *string
		if zone.Track != nil {
			title = zone.Track.Title
		}
		rows = append(rows, []string{zone.GetZoneName(), zone.GetState().String(), fmt.Sprintf("%d%%", zone.GetVolume()),
			strconv.FormatBool(zone.GetMuted()), orDash("%s", title)})
	}
	return out.WriteTable([]string{"ZONE", "STATE", "VOLUME", "MUTED", "TRACK"}, rows)
}

func showSonosZones(out render.Renderer, reply *sonosv1.GetZonesResponse) error {
	var rows [][]string
	for _, zone := range reply.GetZones() {
		rows = append(rows, []string{zone.GetName(), strconv.Itoa(len(zone.GetPlayers())), zone.GetCoordinatorUuid()})
	}
	return out.WriteTable([]string{"ZONE", "PLAYERS", "COORDINATOR"}, rows)
}

func showCasambiLights(out render.Renderer, reply *casambiv1.ListLightsResponse) error {
	var rows [][]string
	for _, light := range reply.GetLights() {
		power := "unknown"
		if light.On != nil {
			power = map[bool]string{true: "on", false: "off"}[light.GetOn()]
		}
		rows = append(rows, []string{light.GetName(), strconv.FormatBool(light.GetOnline()), power, orDash("%d%%", light.BrightnessPercent)})
	}
	return out.WriteTable([]string{"LIGHT", "ONLINE", "POWER", "BRIGHTNESS"}, rows)
}

func showCasambiScenes(out render.Renderer, reply *casambiv1.ListScenesResponse) error {
	var rows [][]string
	for _, scene := range reply.GetScenes() {
		rows = append(rows, []string{scene.GetName(), fmt.Sprint(scene.GetId()), strconv.FormatBool(scene.GetAvailable())})
	}
	return out.WriteTable([]string{"SCENE", "ID", "AVAILABLE"}, rows)
}

func showCasambiSwitches(out render.Renderer, reply *casambiv1.ListSwitchesResponse) error {
	var rows [][]string
	for _, wallSwitch := range reply.GetSwitches() {
		rows = append(rows, []string{wallSwitch.GetName(), strconv.FormatBool(wallSwitch.GetOnline()),
			orDash("%d", wallSwitch.BatteryLevel), strconv.Itoa(len(wallSwitch.GetButtons()))})
	}
	return out.WriteTable([]string{"SWITCH", "ONLINE", "BATTERY_RAW", "BUTTONS"}, rows)
}

func showPrinterStatus(out render.Renderer, reply *brotherv1.GetPrinterStatusResponse) error {
	s := reply.GetStatus()
	var f fieldList
	f.add("model", "%s", s.GetModelName())
	f.add("firmware", "%s", s.GetFirmwareVersion())
	addIfPresent(&f, "toner_remaining", "%.0f%%", s.TonerRemainingPercent)
	addIfPresent(&f, "drum_remaining", "%.0f%%", s.DrumRemainingPercent)
	addIfPresent(&f, "pages_total", "%d", s.PageCounter)
	addIfPresent(&f, "pages_duplex", "%d", s.DuplexPageCounter)
	addIfPresent(&f, "paper_jams", "%d", s.TotalPaperJams)
	return out.WriteKeyValues(f)
}

func showUnifiSite(out render.Renderer, reply *unifiv1.GetSiteSummaryResponse) error {
	s := reply.GetSummary()
	var f fieldList
	f.add("controller", "%s", s.GetControllerName())
	f.add("hardware", "%s", s.GetHardwareShortname())
	f.add("site", "%s", s.GetSite())
	f.add("wired_clients", "%d", s.GetWiredClients())
	f.add("wireless_clients", "%d", s.GetWirelessClients())
	f.add("lan_ports", "%d", len(s.GetLanPorts()))
	f.add("wifi_radios", "%d", len(s.GetWifiRadios()))
	f.add("wifi_vaps", "%d", len(s.GetWifiVaps()))
	f.add("devices", "%d", len(s.GetDevices()))
	if wan := s.GetWan(); wan != nil {
		f.add("wan_up", "%t", wan.GetUp())
		addIfPresent(&f, "wan_link_mbps", "%.0f Mbps", wan.LinkSpeedMegabitsPerSecond)
		if test := wan.GetLatestSpeedtest(); test != nil {
			latency := ""
			if test.LatencyMilliseconds != nil {
				latency = fmt.Sprintf(" (%.0f ms)", test.GetLatencyMilliseconds())
			}
			f.add("wan_speedtest", "%.0f/%.0f Mbps%s", test.GetDownloadMegabitsPerSecond(), test.GetUploadMegabitsPerSecond(), latency)
		}
	}
	return out.WriteKeyValues(f)
}

func showInternet(out render.Renderer, reply *internetv1.GetInternetStatusResponse) error {
	s := reply.GetStatus()
	var f fieldList
	f.add("wan_up", "%t", s.GetWanUp())
	f.add("gateway_up", "%t", s.GetGatewayUp())
	for _, target := range s.GetIcmpTargets() {
		answer := "down"
		if target.GetReachable() && target.LastRttMilliseconds != nil {
			answer = fmt.Sprintf("%.2f ms", target.GetLastRttMilliseconds())
			if target.JitterMilliseconds != nil {
				answer += fmt.Sprintf(" (jitter %.2f ms)", target.GetJitterMilliseconds())
			}
		}
		f.add("icmp_"+target.GetName(), "%s", answer)
	}
	if dns := s.GetDns(); dns.GetChecksTotal() > 0 {
		answer := "fail"
		if dns.GetOk() && dns.LookupMilliseconds != nil {
			answer = fmt.Sprintf("%.1f ms", dns.GetLookupMilliseconds())
		}
		f.add("dns_"+dns.GetResolver(), "%s", answer)
	}
	if https := s.GetHttps(); https.GetChecksTotal() > 0 {
		answer := "fail"
		if https.GetOk() && https.TtfbMilliseconds != nil {
			answer = fmt.Sprintf("%.1f ms TTFB (%s)", https.GetTtfbMilliseconds(), https.GetEdgeLocation())
		}
		f.add("https_"+https.GetTarget(), "%s", answer)
	}
	if outages := s.GetOutages(); outages != nil {
		f.add("wan_outages", "%d", outages.GetWanOutagesTotal())
		f.add("lan_outages", "%d", outages.GetLanOutagesTotal())
	}
	return out.WriteKeyValues(f)
}

func showTelevision(out render.Renderer, reply *lgtvv1.GetTelevisionStatusResponse) error {
	s := reply.GetStatus()
	var f fieldList
	f.add("device", "%s", s.GetDeviceName())
	f.add("reachable", "%t", s.GetReachable())
	f.add("power_state", "%s", s.GetPowerStateRaw())
	f.addText("model", s.GetModelName())
	f.addText("firmware", s.GetFirmwareVersion())
	f.addText("foreground_app", s.GetForegroundAppId())
	if video := s.GetVideo(); video != nil {
		f.add("signal_locked", "%t", video.GetConnected())
		if video.GetConnected() {
			f.add("video", "%dx%d@%.0fHz %s", video.GetWidth(), video.GetHeight(), video.GetFrameRateHz(), video.GetHdrType())
			addIfPresent(&f, "game_mode", "%t", video.GameMode)
		}
	}
	f.addText("picture_mode", s.GetPicture().GetPictureMode())
	if oled := s.GetOled(); oled != nil {
		addIfPresent(&f, "oled_hours", "%d", oled.TotalUsageHours)
		addIfPresent(&f, "panel_temp_c", "%.2f C", oled.PanelTemperatureCelsius)
		addIfPresent(&f, "pixel_refresh_short", "%d", oled.ShortRefreshCount)
		addIfPresent(&f, "pixel_refresh_long", "%d", oled.LongRefreshCount)
	}
	if audio := s.GetAudio(); audio != nil {
		addIfPresent(&f, "volume", "%d", audio.Volume)
		f.addText("sound_output", audio.GetSoundOutput())
	}
	return out.WriteKeyValues(f)
}
