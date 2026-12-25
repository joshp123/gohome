package lgtv

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	lgtvv1 "github.com/joshp123/gohome/proto/gen/plugins/lgtv/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// powerStateLabels are the values of the state label on gohome_lgtv_power_state.
var powerStateLabels = map[lgtvv1.TelevisionPowerState]string{
	lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_OFF:            "off",
	lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE:         "active",
	lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_SCREEN_OFF:     "screen_off",
	lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE_STANDBY: "active_standby",
	lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_SUSPEND:        "suspend",
}

const (
	sectionMarkerPrefix = "__GOHOME_SECTION:"
	sectionMarkerSuffix = "__"
	sectionEndMarker    = "__GOHOME_END__"
)

// lunaReply is part of every luna-send reply.
type lunaReply struct {
	ReturnValue bool `json:"returnValue"`
}

func (r lunaReply) succeeded() bool { return r.ReturnValue }

type lunaPowerResponse struct {
	lunaReply
	State string `json:"state"`
}

type lunaForegroundAppResponse struct {
	lunaReply
	AppID string `json:"appId"`
}

type lunaVideoOutputResponse struct {
	lunaReply
	Video []lunaVideoSinkStatus `json:"video"`
}

type lunaVideoSinkStatus struct {
	Sink            string             `json:"sink"`
	AppID           string             `json:"appId"`
	Connected       bool               `json:"connected"`
	ConnectedSource string             `json:"connectedSource"`
	ContentType     string             `json:"contentType"`
	Width           uint32             `json:"width"`
	Height          uint32             `json:"height"`
	FrameRate       float64            `json:"frameRate"`
	ScanType        string             `json:"scanType"`
	Muted           bool               `json:"muted"`
	VideoInfo       *lunaVideoInfoBody `json:"videoInfo"`
}

type lunaVideoInfoBody struct {
	HDRType               string `json:"hdrType"`
	IsGameMode            bool   `json:"isGameMode"`
	ALLMEnabled           int    `json:"allmEnabled"`
	FreeSyncEnabled       int    `json:"freesyncEnabled"`
	HFREnabled            int    `json:"hfrEnabled"`
	DSCEnabled            bool   `json:"dscEnabled"`
	PixelEncoding         string `json:"pixelEncoding"`
	ExtendedColorimetry   string `json:"extendedColormetry"`
	AdditionalColorimetry string `json:"additionalColormetry"`
	AVIContentType        string `json:"aviContentType"`
}

type lunaPictureSettingsResponse struct {
	lunaReply
	Dimension struct {
		PictureMode  string `json:"pictureMode"`
		DynamicRange string `json:"dynamicRange"`
		Input        string `json:"input"`
	} `json:"dimension"`
	Settings struct {
		PictureMode           string          `json:"pictureMode"`
		Backlight             json.RawMessage `json:"backlight"`
		Contrast              json.RawMessage `json:"contrast"`
		Brightness            json.RawMessage `json:"brightness"`
		Sharpness             json.RawMessage `json:"sharpness"`
		ColorTemperature      json.RawMessage `json:"colorTemperature"`
		ColorGamut            string          `json:"colorGamut"`
		EnergySaving          string          `json:"energySaving"`
		HDRDynamicToneMapping string          `json:"hdrDynamicToneMapping"`
	} `json:"settings"`
}

type lunaOledUTTResponse struct {
	lunaReply
	OledPanelUTT *uint64 `json:"oledPanelUTT"`
}

type lunaPixelRefresherResponse struct {
	lunaReply
	OffrsCount    *uint64 `json:"offrsCount"`
	OffrsLastTime *uint64 `json:"offrsLastTime"`
	OffrsInterval *uint64 `json:"offrsInterval"`
	JBCount       *uint64 `json:"jbCount"`
	JBLastTime    *uint64 `json:"jbLastTime"`
	JBInterval    *uint64 `json:"jbInterval"`
}

type lunaPanelTemperatureResponse struct {
	lunaReply
	TempMSB *int `json:"tempMSB"`
	TempLSB *int `json:"tempLSB"`
}

type lunaAudioVolumeResponse struct {
	lunaReply
	VolumeStatus *struct {
		Volume      *uint32 `json:"volume"`
		MaxVolume   *uint32 `json:"maxVolume"`
		MuteStatus  *bool   `json:"muteStatus"`
		SoundOutput string  `json:"soundOutput"`
	} `json:"volumeStatus"`
}

type lunaDeviceInfoResponse struct {
	lunaReply
	ModelName       string `json:"modelName"`
	FirmwareVersion string `json:"firmwareVersion"`
	SDKVersion      string `json:"sdkVersion"`
}

type lunaInputListResponse struct {
	lunaReply
	Devices []struct {
		ID              string `json:"id"`
		Label           string `json:"label"`
		Port            uint32 `json:"port"`
		AppID           string `json:"appId"`
		Connected       bool   `json:"connected"`
		HDMISignalExist bool   `json:"hdmiSignalExist"`
		Activate        bool   `json:"activate"`
	} `json:"devices"`
}

// ParseProbeOutput parses the delimited output of probeScript. A section that failed on the TV leaves its part of the
// status empty.
func ParseProbeOutput(deviceName, host, rawOutput string, observedAt time.Time) (*lgtvv1.TelevisionStatus, error) {
	sections := splitProbeSections(rawOutput)
	if len(sections) == 0 {
		return nil, fmt.Errorf("lgtv probe output contained no recognized sections")
	}
	answered := false
	decode := func(section string, reply interface{ succeeded() bool }) bool {
		ok := json.Unmarshal([]byte(sections[section]), reply) == nil && reply.succeeded()
		answered = answered || ok
		return ok
	}
	status := &lgtvv1.TelevisionStatus{
		DeviceName: deviceName,
		Host:       host,
		Reachable:  true,
		ObservedAt: timestamppb.New(observedAt),
	}

	var power lunaPowerResponse
	if decode("power", &power) {
		status.PowerStateRaw = strings.TrimSpace(power.State)
		status.PowerState = normalizePowerState(status.PowerStateRaw)
	}
	var foreground lunaForegroundAppResponse
	if decode("foreground", &foreground) {
		status.ForegroundAppId = strings.TrimSpace(foreground.AppID)
	}
	var video lunaVideoOutputResponse
	if decode("video", &video) {
		if mainSink := findMainVideoSink(video.Video); mainSink != nil {
			status.Video = decodeVideoOutputSignal(*mainSink)
		}
	}
	var picture lunaPictureSettingsResponse
	if decode("picture", &picture) {
		status.Picture = decodePictureSettings(picture)
	}

	oled := &lgtvv1.OledPanelHealth{}
	var usage lunaOledUTTResponse
	if decode("oled_utt", &usage) {
		oled.TotalUsageHours = usage.OledPanelUTT
	}
	var refreshes lunaPixelRefresherResponse
	if decode("pixel_refresher", &refreshes) {
		oled.ShortRefreshCount = refreshes.OffrsCount
		oled.ShortRefreshLastHours = refreshes.OffrsLastTime
		oled.ShortRefreshIntervalHours = refreshes.OffrsInterval
		oled.LongRefreshCount = refreshes.JBCount
		oled.LongRefreshLastHours = refreshes.JBLastTime
		oled.LongRefreshIntervalHours = refreshes.JBInterval
	}
	var temperature lunaPanelTemperatureResponse
	if decode("panel_temp", &temperature) && temperature.TempMSB != nil && temperature.TempLSB != nil {
		// webOS eplmanager formats panel temperature as "%d.%02d" from tempMSB and tempLSB.
		celsius := float64(*temperature.TempMSB) + float64(*temperature.TempLSB)/100.0
		oled.PanelTemperatureCelsius = &celsius
	}
	if proto.Size(oled) > 0 { // a TV without an OLED panel has none of these
		status.Oled = oled
	}

	var audio lunaAudioVolumeResponse
	if decode("audio", &audio) && audio.VolumeStatus != nil {
		status.Audio = &lgtvv1.AudioOutputStatus{
			Volume:      audio.VolumeStatus.Volume,
			MaxVolume:   audio.VolumeStatus.MaxVolume,
			Muted:       audio.VolumeStatus.MuteStatus,
			SoundOutput: strings.TrimSpace(audio.VolumeStatus.SoundOutput),
		}
	}
	var device lunaDeviceInfoResponse
	if decode("device_info", &device) {
		status.ModelName = strings.TrimSpace(device.ModelName)
		status.FirmwareVersion = strings.TrimSpace(device.FirmwareVersion)
		status.SdkVersion = strings.TrimSpace(device.SDKVersion)
	}
	var inputs lunaInputListResponse
	if decode("inputs", &inputs) {
		for _, input := range inputs.Devices {
			status.Inputs = append(status.Inputs, &lgtvv1.ExternalInputPort{
				Id:            strings.TrimSpace(input.ID),
				Label:         strings.TrimSpace(input.Label),
				Port:          input.Port,
				AppId:         strings.TrimSpace(input.AppID),
				Connected:     input.Connected,
				SignalPresent: input.HDMISignalExist,
				Active:        input.Activate,
			})
		}
	}

	if !answered {
		return nil, fmt.Errorf("lgtv probe returned no valid luna-send JSON payloads")
	}
	return status, nil
}

func splitProbeSections(rawOutput string) map[string]string {
	sections := make(map[string]string)
	var currentKey string
	var buf strings.Builder

	flush := func() {
		if currentKey == "" {
			return
		}
		sections[currentKey] = extractFirstJSONObject(buf.String())
		buf.Reset()
	}

	for _, line := range strings.Split(rawOutput, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == sectionEndMarker {
			flush()
			currentKey = ""
			break
		}
		if strings.HasPrefix(trimmed, sectionMarkerPrefix) && strings.HasSuffix(trimmed, sectionMarkerSuffix) {
			flush()
			currentKey = strings.TrimSuffix(strings.TrimPrefix(trimmed, sectionMarkerPrefix), sectionMarkerSuffix)
			continue
		}
		if currentKey != "" {
			if buf.Len() > 0 {
				buf.WriteByte('\n')
			}
			buf.WriteString(line)
		}
	}
	flush()
	return sections
}

func extractFirstJSONObject(s string) string {
	trimmed := strings.TrimSpace(s)
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start < 0 || end < start {
		return ""
	}
	return strings.TrimSpace(trimmed[start : end+1])
}

func normalizePowerState(raw string) lgtvv1.TelevisionPowerState {
	switch strings.ToLower(raw) {
	case "active", "screen saver": // the panel is lit during a screen saver
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE
	case "screen off", "screenoff":
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_SCREEN_OFF
	case "active standby", "activestandby":
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_ACTIVE_STANDBY
	case "suspend":
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_SUSPEND
	case "off", "power off":
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_OFF
	default:
		return lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_UNSPECIFIED
	}
}

func findMainVideoSink(sinks []lunaVideoSinkStatus) *lunaVideoSinkStatus {
	for i := range sinks {
		if strings.EqualFold(sinks[i].Sink, "MAIN") {
			return &sinks[i]
		}
	}
	if len(sinks) > 0 {
		return &sinks[0]
	}
	return nil
}

func decodeVideoOutputSignal(sink lunaVideoSinkStatus) *lgtvv1.VideoOutputSignal {
	signal := &lgtvv1.VideoOutputSignal{
		Connected:   sink.Connected,
		Sink:        strings.TrimSpace(sink.Sink),
		AppId:       strings.TrimSpace(sink.AppID),
		Source:      strings.TrimSpace(sink.ConnectedSource),
		ContentType: strings.TrimSpace(sink.ContentType),
		Width:       sink.Width,
		Height:      sink.Height,
		FrameRateHz: sink.FrameRate,
		ScanType:    strings.TrimSpace(sink.ScanType),
		Muted:       sink.Muted,
	}
	info := sink.VideoInfo
	if info == nil {
		return signal
	}
	signal.HdrType = normalizeHDRType(info.HDRType)
	signal.GameMode = &info.IsGameMode
	signal.AllmEnabled = proto.Bool(info.ALLMEnabled != 0)
	signal.FreesyncEnabled = proto.Bool(info.FreeSyncEnabled != 0)
	signal.HfrEnabled = proto.Bool(info.HFREnabled != 0)
	signal.DscEnabled = &info.DSCEnabled
	signal.PixelEncoding = strings.TrimSpace(info.PixelEncoding)
	signal.AviContentType = strings.TrimSpace(info.AVIContentType)
	signal.Colorimetry = strings.TrimSpace(cmp.Or(info.ExtendedColorimetry, info.AdditionalColorimetry))
	return signal
}

func normalizeHDRType(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "none") || strings.EqualFold(trimmed, "unknown") {
		return "SDR"
	}
	return trimmed
}

func decodePictureSettings(resp lunaPictureSettingsResponse) *lgtvv1.PictureSettings {
	mode := strings.TrimSpace(resp.Settings.PictureMode)
	if mode == "" {
		mode = strings.TrimSpace(resp.Dimension.PictureMode)
	}
	return &lgtvv1.PictureSettings{
		PictureMode:           mode,
		DynamicRange:          strings.TrimSpace(resp.Dimension.DynamicRange),
		Input:                 strings.TrimSpace(resp.Dimension.Input),
		Backlight:             parseFlexibleInt32(resp.Settings.Backlight),
		Contrast:              parseFlexibleInt32(resp.Settings.Contrast),
		Brightness:            parseFlexibleInt32(resp.Settings.Brightness),
		Sharpness:             parseFlexibleInt32(resp.Settings.Sharpness),
		ColorTemperature:      parseFlexibleInt32(resp.Settings.ColorTemperature),
		ColorGamut:            strings.TrimSpace(resp.Settings.ColorGamut),
		EnergySaving:          strings.TrimSpace(resp.Settings.EnergySaving),
		HdrDynamicToneMapping: strings.TrimSpace(resp.Settings.HDRDynamicToneMapping),
	}
}

// parseFlexibleInt32 reads a setting that webOS sends as a number or as text. Some models give the colour temperature
// as "W50" (warm, positive) or "C20" (cool, negative).
func parseFlexibleInt32(raw json.RawMessage) *int32 {
	text := strings.ToUpper(strings.TrimSpace(strings.Trim(string(raw), `"`)))
	digits := strings.TrimPrefix(strings.TrimPrefix(text, "W"), "C")
	parsed, err := strconv.ParseInt(digits, 10, 32)
	if err != nil {
		return nil
	}
	value := int32(parsed)
	if strings.HasPrefix(text, "C") {
		value = -value
	}
	return &value
}
