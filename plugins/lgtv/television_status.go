package lgtv

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// PowerState represents the normalized television power state.
type PowerState string

const (
	PowerStateUnknown       PowerState = "unknown"
	PowerStateOff           PowerState = "off"
	PowerStateActive        PowerState = "active"
	PowerStateScreenOff     PowerState = "screen_off"
	PowerStateActiveStandby PowerState = "active_standby"
	PowerStateSuspend       PowerState = "suspend"
)

// AllPowerStates lists the bounded set of states exported on gohome_lgtv_power_state.
var AllPowerStates = []PowerState{
	PowerStateOff,
	PowerStateActive,
	PowerStateScreenOff,
	PowerStateActiveStandby,
	PowerStateSuspend,
}

// VideoOutputSignal holds decoded telemetry from com.webos.service.videooutput/getStatus (MAIN sink).
type VideoOutputSignal struct {
	Connected       bool
	Sink            string
	AppID           string
	Source          string
	ContentType     string
	Width           uint32
	Height          uint32
	FrameRateHz     float64
	ScanType        string
	Muted           bool
	HDRType         string
	GameMode        bool
	ALLMEnabled     bool
	FreeSyncEnabled bool
	HFREnabled      bool
	DSCEnabled      bool
	PixelEncoding   string
	Colorimetry     string
	AVIContentType  string
}

// PictureSettings holds decoded picture mode and scalar calibration values.
type PictureSettings struct {
	PictureMode           string
	DynamicRange          string
	Input                 string
	Backlight             *int32
	Contrast              *int32
	Brightness            *int32
	Sharpness             *int32
	ColorTemperature      *int32
	ColorGamut            string
	EnergySaving          string
	HDRDynamicToneMapping string
}

// OledPanelHealth holds decoded OLED lifetime hours, pixel refresher counters, and panel temperature.
type OledPanelHealth struct {
	TotalUsageHours          *uint64
	PanelTemperatureCelsius  *float64
	ShortRefreshCount        *uint64
	ShortRefreshLastHours    *uint64
	ShortRefreshIntervalHrs  *uint64
	LongRefreshCount         *uint64
	LongRefreshLastHours     *uint64
	LongRefreshIntervalHours *uint64
}

// AudioOutputStatus holds decoded master audio volume, mute, and active output route.
type AudioOutputStatus struct {
	Volume      *uint32
	MaxVolume   *uint32
	Muted       *bool
	SoundOutput string
}

// ExternalInputPort holds one HDMI/external port entry from com.webos.service.eim/getAllInputStatus.
type ExternalInputPort struct {
	ID            string
	Label         string
	Port          uint32
	AppID         string
	Connected     bool
	SignalPresent bool
	Active        bool
}

// TelevisionStatus is the strongly typed telemetry snapshot for one LG webOS TV.
type TelevisionStatus struct {
	DeviceName      string
	Host            string
	Reachable       bool
	PowerState      PowerState
	PowerStateRaw   string
	ModelName       string
	FirmwareVersion string
	SDKVersion      string
	ForegroundAppID string
	Video           *VideoOutputSignal
	Picture         *PictureSettings
	OLED            *OledPanelHealth
	Audio           *AudioOutputStatus
	Inputs          []ExternalInputPort
	ObservedAt      time.Time
}

// IsPowerOn reports whether the TV is awake (either actively displaying or audio-only screen-off).
func (s TelevisionStatus) IsPowerOn() bool {
	return s.PowerState == PowerStateActive || s.PowerState == PowerStateScreenOff
}

// IsScreenOn reports whether the OLED/LCD panel is actively lit.
func (s TelevisionStatus) IsScreenOn() bool {
	return s.PowerState == PowerStateActive
}

const (
	sectionMarkerPrefix = "__GOHOME_SECTION:"
	sectionMarkerSuffix = "__"
	sectionEndMarker    = "__GOHOME_END__"
)

// Raw wire payloads decoded at the luna-send boundary.

type lunaPowerResponse struct {
	ReturnValue bool   `json:"returnValue"`
	State       string `json:"state"`
}

type lunaForegroundAppResponse struct {
	ReturnValue bool   `json:"returnValue"`
	AppID       string `json:"appId"`
}

type lunaVideoOutputResponse struct {
	ReturnValue bool                  `json:"returnValue"`
	Video       []lunaVideoSinkStatus `json:"video"`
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
	HDRType              string `json:"hdrType"`
	IsGameMode           bool   `json:"isGameMode"`
	ALLMEnabled          int    `json:"allmEnabled"`
	FreeSyncEnabled      int    `json:"freesyncEnabled"`
	HFREnabled           int    `json:"hfrEnabled"`
	DSCEnabled           bool   `json:"dscEnabled"`
	PixelEncoding        string `json:"pixelEncoding"`
	ExtendedColorimetry  string `json:"extendedColormetry"`
	AdditionalColorimetry string `json:"additionalColormetry"`
	AVIContentType       string `json:"aviContentType"`
}

type lunaPictureSettingsResponse struct {
	ReturnValue bool `json:"returnValue"`
	Dimension   struct {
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
	ReturnValue  bool    `json:"returnValue"`
	OledPanelUTT *uint64 `json:"oledPanelUTT"`
}

type lunaPixelRefresherResponse struct {
	ReturnValue   bool    `json:"returnValue"`
	OffrsCount    *uint64 `json:"offrsCount"`
	OffrsLastTime *uint64 `json:"offrsLastTime"`
	OffrsInterval *uint64 `json:"offrsInterval"`
	JBCount       *uint64 `json:"jbCount"`
	JBLastTime    *uint64 `json:"jbLastTime"`
	JBInterval    *uint64 `json:"jbInterval"`
}

type lunaPanelTemperatureResponse struct {
	ReturnValue bool `json:"returnValue"`
	TempMSB     *int `json:"tempMSB"`
	TempLSB     *int `json:"tempLSB"`
}

type lunaAudioVolumeResponse struct {
	ReturnValue  bool `json:"returnValue"`
	VolumeStatus *struct {
		Volume      *uint32 `json:"volume"`
		MaxVolume   *uint32 `json:"maxVolume"`
		MuteStatus  *bool   `json:"muteStatus"`
		SoundOutput string  `json:"soundOutput"`
	} `json:"volumeStatus"`
}

type lunaDeviceInfoResponse struct {
	ReturnValue     bool   `json:"returnValue"`
	ModelName       string `json:"modelName"`
	FirmwareVersion string `json:"firmwareVersion"`
	SDKVersion      string `json:"sdkVersion"`
}

type lunaInputListResponse struct {
	ReturnValue bool `json:"returnValue"`
	Devices     []struct {
		ID              string `json:"id"`
		Label           string `json:"label"`
		Port            uint32 `json:"port"`
		AppID           string `json:"appId"`
		Connected       bool   `json:"connected"`
		HDMISignalExist bool   `json:"hdmiSignalExist"`
		Activate        bool   `json:"activate"`
	} `json:"devices"`
}

// ParseProbeOutput parses the delimited stdout of the batched read-only luna-send command.
func ParseProbeOutput(deviceName, host, rawOutput string, observedAt time.Time) (TelevisionStatus, error) {
	sections := splitProbeSections(rawOutput)
	if len(sections) == 0 {
		return TelevisionStatus{}, fmt.Errorf("lgtv probe output contained no recognized sections")
	}

	status := TelevisionStatus{
		DeviceName: deviceName,
		Host:       host,
		Reachable:  true,
		PowerState: PowerStateUnknown,
		ObservedAt: observedAt,
	}

	parsedAnyValidJSON := false

	if body, ok := sections["power"]; ok && body != "" {
		var resp lunaPowerResponse
		if err := json.Unmarshal([]byte(body), &resp); err == nil && resp.ReturnValue {
			parsedAnyValidJSON = true
			status.PowerStateRaw = strings.TrimSpace(resp.State)
			status.PowerState = normalizePowerState(status.PowerStateRaw)
		}
	}

	if body, ok := sections["foreground"]; ok && body != "" {
		var resp lunaForegroundAppResponse
		if err := json.Unmarshal([]byte(body), &resp); err == nil && resp.ReturnValue {
			parsedAnyValidJSON = true
			status.ForegroundAppID = strings.TrimSpace(resp.AppID)
		}
	}

	if body, ok := sections["video"]; ok && body != "" {
		var resp lunaVideoOutputResponse
		if err := json.Unmarshal([]byte(body), &resp); err == nil && resp.ReturnValue {
			parsedAnyValidJSON = true
			if mainSink := findMainVideoSink(resp.Video); mainSink != nil {
				status.Video = decodeVideoOutputSignal(*mainSink)
			}
		}
	}

	if body, ok := sections["picture"]; ok && body != "" {
		var resp lunaPictureSettingsResponse
		if err := json.Unmarshal([]byte(body), &resp); err == nil && resp.ReturnValue {
			parsedAnyValidJSON = true
			status.Picture = decodePictureSettings(resp)
		}
	}

	oled := &OledPanelHealth{}
	hasOLED := false

	if body, ok := sections["oled_utt"]; ok && body != "" {
		var resp lunaOledUTTResponse
		if err := json.Unmarshal([]byte(body), &resp); err == nil && resp.ReturnValue && resp.OledPanelUTT != nil {
			parsedAnyValidJSON = true
			v := *resp.OledPanelUTT
			oled.TotalUsageHours = &v
			hasOLED = true
		}
	}

	if body, ok := sections["pixel_refresher"]; ok && body != "" {
		var resp lunaPixelRefresherResponse
		if err := json.Unmarshal([]byte(body), &resp); err == nil && resp.ReturnValue {
			parsedAnyValidJSON = true
			if resp.OffrsCount != nil {
				v := *resp.OffrsCount
				oled.ShortRefreshCount = &v
				hasOLED = true
			}
			if resp.OffrsLastTime != nil {
				v := *resp.OffrsLastTime
				oled.ShortRefreshLastHours = &v
				hasOLED = true
			}
			if resp.OffrsInterval != nil {
				v := *resp.OffrsInterval
				oled.ShortRefreshIntervalHrs = &v
				hasOLED = true
			}
			if resp.JBCount != nil {
				v := *resp.JBCount
				oled.LongRefreshCount = &v
				hasOLED = true
			}
			if resp.JBLastTime != nil {
				v := *resp.JBLastTime
				oled.LongRefreshLastHours = &v
				hasOLED = true
			}
			if resp.JBInterval != nil {
				v := *resp.JBInterval
				oled.LongRefreshIntervalHours = &v
				hasOLED = true
			}
		}
	}

	if body, ok := sections["panel_temp"]; ok && body != "" {
		var resp lunaPanelTemperatureResponse
		if err := json.Unmarshal([]byte(body), &resp); err == nil && resp.ReturnValue && resp.TempMSB != nil && resp.TempLSB != nil {
			parsedAnyValidJSON = true
			// webOS eplmanager formats panel temperature as "%d.%02d" from tempMSB and tempLSB.
			tempC := float64(*resp.TempMSB) + float64(*resp.TempLSB)/100.0
			oled.PanelTemperatureCelsius = &tempC
			hasOLED = true
		}
	}

	if hasOLED {
		status.OLED = oled
	}

	if body, ok := sections["audio"]; ok && body != "" {
		var resp lunaAudioVolumeResponse
		if err := json.Unmarshal([]byte(body), &resp); err == nil && resp.ReturnValue && resp.VolumeStatus != nil {
			parsedAnyValidJSON = true
			audio := &AudioOutputStatus{
				SoundOutput: strings.TrimSpace(resp.VolumeStatus.SoundOutput),
			}
			if resp.VolumeStatus.Volume != nil {
				v := *resp.VolumeStatus.Volume
				audio.Volume = &v
			}
			if resp.VolumeStatus.MaxVolume != nil {
				v := *resp.VolumeStatus.MaxVolume
				audio.MaxVolume = &v
			}
			if resp.VolumeStatus.MuteStatus != nil {
				v := *resp.VolumeStatus.MuteStatus
				audio.Muted = &v
			}
			status.Audio = audio
		}
	}

	if body, ok := sections["device_info"]; ok && body != "" {
		var resp lunaDeviceInfoResponse
		if err := json.Unmarshal([]byte(body), &resp); err == nil && resp.ReturnValue {
			parsedAnyValidJSON = true
			status.ModelName = strings.TrimSpace(resp.ModelName)
			status.FirmwareVersion = strings.TrimSpace(resp.FirmwareVersion)
			status.SDKVersion = strings.TrimSpace(resp.SDKVersion)
		}
	}

	if body, ok := sections["inputs"]; ok && body != "" {
		var resp lunaInputListResponse
		if err := json.Unmarshal([]byte(body), &resp); err == nil && resp.ReturnValue {
			parsedAnyValidJSON = true
			for _, dev := range resp.Devices {
				status.Inputs = append(status.Inputs, ExternalInputPort{
					ID:            strings.TrimSpace(dev.ID),
					Label:         strings.TrimSpace(dev.Label),
					Port:          dev.Port,
					AppID:         strings.TrimSpace(dev.AppID),
					Connected:     dev.Connected,
					SignalPresent: dev.HDMISignalExist,
					Active:        dev.Activate,
				})
			}
		}
	}

	if !parsedAnyValidJSON {
		return TelevisionStatus{}, fmt.Errorf("lgtv probe returned no valid luna-send JSON payloads")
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

func normalizePowerState(raw string) PowerState {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "active":
		return PowerStateActive
	case "screen off", "screenoff":
		return PowerStateScreenOff
	case "active standby", "activestandby":
		return PowerStateActiveStandby
	case "suspend":
		return PowerStateSuspend
	case "off", "power off":
		return PowerStateOff
	default:
		return PowerStateUnknown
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

func decodeVideoOutputSignal(sink lunaVideoSinkStatus) *VideoOutputSignal {
	sig := &VideoOutputSignal{
		Connected:   sink.Connected,
		Sink:        strings.TrimSpace(sink.Sink),
		AppID:       strings.TrimSpace(sink.AppID),
		Source:      strings.TrimSpace(sink.ConnectedSource),
		ContentType: strings.TrimSpace(sink.ContentType),
		Width:       sink.Width,
		Height:      sink.Height,
		FrameRateHz: sink.FrameRate,
		ScanType:    strings.TrimSpace(sink.ScanType),
		Muted:       sink.Muted,
	}
	if sink.VideoInfo != nil {
		sig.HDRType = normalizeHDRType(sink.VideoInfo.HDRType)
		sig.GameMode = sink.VideoInfo.IsGameMode
		sig.ALLMEnabled = sink.VideoInfo.ALLMEnabled != 0
		sig.FreeSyncEnabled = sink.VideoInfo.FreeSyncEnabled != 0
		sig.HFREnabled = sink.VideoInfo.HFREnabled != 0
		sig.DSCEnabled = sink.VideoInfo.DSCEnabled
		sig.PixelEncoding = strings.TrimSpace(sink.VideoInfo.PixelEncoding)
		sig.AVIContentType = strings.TrimSpace(sink.VideoInfo.AVIContentType)
		if sink.VideoInfo.ExtendedColorimetry != "" {
			sig.Colorimetry = strings.TrimSpace(sink.VideoInfo.ExtendedColorimetry)
		} else {
			sig.Colorimetry = strings.TrimSpace(sink.VideoInfo.AdditionalColorimetry)
		}
	} else {
		sig.HDRType = "SDR"
	}
	return sig
}

func normalizeHDRType(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "none") || strings.EqualFold(trimmed, "unknown") {
		return "SDR"
	}
	return trimmed
}

func decodePictureSettings(resp lunaPictureSettingsResponse) *PictureSettings {
	mode := strings.TrimSpace(resp.Settings.PictureMode)
	if mode == "" {
		mode = strings.TrimSpace(resp.Dimension.PictureMode)
	}
	return &PictureSettings{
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
		HDRDynamicToneMapping: strings.TrimSpace(resp.Settings.HDRDynamicToneMapping),
	}
}

func parseFlexibleInt32(raw json.RawMessage) *int32 {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var asInt int32
	if err := json.Unmarshal(raw, &asInt); err == nil {
		return &asInt
	}
	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil {
		cleaned := strings.TrimSpace(asStr)
		// webOS colorTemperature uses strings like "0", "W50", "C20" depending on model/firmware.
		if parsed, err := strconv.ParseInt(cleaned, 10, 32); err == nil {
			v := int32(parsed)
			return &v
		}
		if len(cleaned) > 1 {
			switch cleaned[0] {
			case 'W', 'w':
				if parsed, err := strconv.ParseInt(cleaned[1:], 10, 32); err == nil {
					v := int32(parsed)
					return &v
				}
			case 'C', 'c':
				if parsed, err := strconv.ParseInt(cleaned[1:], 10, 32); err == nil {
					v := -int32(parsed)
					return &v
				}
			}
		}
	}
	return nil
}
