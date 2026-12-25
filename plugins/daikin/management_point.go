package daikin

import "time"

type stringValue struct {
	Value string `json:"value"`
}
type boolValue struct {
	Value bool `json:"value"`
}
type numberValue struct {
	Value *float64 `json:"value"`
}

type fanControl struct {
	Value struct {
		OperationModes map[string]struct {
			FanSpeed *struct {
				CurrentMode *stringValue           `json:"currentMode"`
				Modes       map[string]numberValue `json:"modes"`
			} `json:"fanSpeed"`
			FanDirection map[string]struct {
				CurrentMode *stringValue `json:"currentMode"`
			} `json:"fanDirection"`
		} `json:"operationModes"`
	} `json:"value"`
}

type scheduleState struct {
	Value struct {
		CurrentMode *stringValue `json:"currentMode"`
		Modes       map[string]struct {
			Enabled         *boolValue   `json:"enabled"`
			CurrentSchedule *stringValue `json:"currentSchedule"`
		} `json:"modes"`
	} `json:"value"`
}

type managementPoint struct {
	ErrorCode            *stringValue `json:"errorCode"`
	FirmwareVersion      *stringValue `json:"firmwareVersion"`
	SoftwareVersion      *stringValue `json:"softwareVersion"`
	ModelInfo            *stringValue `json:"modelInfo"`
	PowerfulMode         *stringValue `json:"powerfulMode"`
	IsPowerfulModeActive *boolValue   `json:"isPowerfulModeActive"`
	HolidayMode          *struct {
		Value struct {
			Enabled *bool `json:"enabled"`
		} `json:"value"`
	} `json:"holidayMode"`
	FanControl          *fanControl      `json:"fanControl"`
	Schedule            *scheduleState   `json:"schedule"`
	ConsumptionData     *consumptionData `json:"consumptionData"`
	TimeZone            *stringValue     `json:"timeZone"`
	EmbeddedID          string           `json:"embeddedId"`
	ManagementPointType string           `json:"managementPointType"`
	Name                *stringValue     `json:"name"`
	OnOffMode           *stringValue     `json:"onOffMode"`
	OperationMode       *stringValue     `json:"operationMode"`
	IsInErrorState      *boolValue       `json:"isInErrorState"`
	IsInWarningState    *boolValue       `json:"isInWarningState"`
	IsInCautionState    *boolValue       `json:"isInCautionState"`
	IsHolidayModeActive *boolValue       `json:"isHolidayModeActive"`
	SensoryData         *struct {
		Value map[string]numberValue `json:"value"`
	} `json:"sensoryData"`
	TemperatureControl *struct {
		Value struct {
			OperationModes map[string]struct {
				Setpoints map[string]numberValue `json:"setpoints"`
			} `json:"operationModes"`
		} `json:"value"`
	} `json:"temperatureControl"`
}

// DeviceState represents a Daikin unit with full management point data.
type DeviceState struct {
	Device           Device
	Timestamp        time.Time
	ManagementPoints []managementPoint
}

// deviceStateEntry is a partial representation of /v1/gateway-devices response.
type deviceStateEntry struct {
	Timestamp           time.Time         `json:"timestamp"`
	ID                  string            `json:"id"`
	DeviceModel         string            `json:"deviceModel"`
	ManagementPoints    []managementPoint `json:"managementPoints"`
	IsCloudConnectionUp *boolValue        `json:"isCloudConnectionUp"`
}

func (d deviceStateEntry) toDeviceState() DeviceState {
	name := d.DeviceModel
	climateID := ""
	for _, mp := range d.ManagementPoints {
		if mp.ManagementPointType != "climateControl" && mp.ManagementPointType != "climateControlMainZone" {
			continue
		}
		if mp.Name != nil && mp.Name.Value != "" {
			name = mp.Name.Value
		}
		if climateID == "" {
			climateID = mp.EmbeddedID
		}
	}

	cloudConnected := false
	if d.IsCloudConnectionUp != nil {
		cloudConnected = d.IsCloudConnectionUp.Value
	}

	return DeviceState{
		Timestamp: d.Timestamp,
		Device: Device{
			ID:               d.ID,
			Name:             name,
			Model:            d.DeviceModel,
			ClimateControlID: climateID,
			CloudConnected:   cloudConnected,
		},
		ManagementPoints: d.ManagementPoints,
	}
}
