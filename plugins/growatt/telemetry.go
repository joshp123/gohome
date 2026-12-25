package growatt

import (
	"time"

	v1 "github.com/joshp123/gohome/proto/gen/plugins/growatt/v1"
)

type inverterField struct {
	source   string
	quantity v1.InverterQuantity
	channel  string
}

type inverterMetric struct {
	name string
	help string
}

var inverterMetrics = map[v1.InverterQuantity]inverterMetric{
	v1.InverterQuantity_GRID_FREQUENCY_HERTZ:      {"gohome_growatt_inverter_grid_frequency_hertz", "Grid frequency in Hz"},
	v1.InverterQuantity_OUTPUT_POWER_WATTS:        {"gohome_growatt_inverter_output_power_watts", "AC output power in watts"},
	v1.InverterQuantity_PV_POWER_WATTS:            {"gohome_growatt_inverter_pv_power_watts", "Total PV input power in watts"},
	v1.InverterQuantity_POWER_FACTOR:              {"gohome_growatt_inverter_power_factor", "Reported power factor"},
	v1.InverterQuantity_TODAY_ENERGY_KWH:          {"gohome_growatt_inverter_today_energy_kwh", "Inverter daily AC energy in kWh"},
	v1.InverterQuantity_TOTAL_ENERGY_KWH:          {"gohome_growatt_inverter_total_energy_kwh", "Inverter lifetime AC energy in kWh"},
	v1.InverterQuantity_PV_TOTAL_ENERGY_KWH:       {"gohome_growatt_inverter_pv_total_energy_kwh", "Lifetime PV input energy in kWh"},
	v1.InverterQuantity_BUS_VOLTAGE_VOLTS:         {"gohome_growatt_inverter_bus_voltage_volts", "DC bus voltage in volts"},
	v1.InverterQuantity_OPERATING_TIME_RAW:        {"gohome_growatt_inverter_operating_time_raw", "Raw timeTotal register; unit not verified"},
	v1.InverterQuantity_OUTPUT_LIMIT_RAW:          {"gohome_growatt_inverter_output_limit_raw", "Raw opFullwatt output limit; scale not verified"},
	v1.InverterQuantity_OUTPUT_PERCENT:            {"gohome_growatt_inverter_output_percent", "Reported output percentage"},
	v1.InverterQuantity_CONNECTION_DELAY_RAW:      {"gohome_growatt_inverter_connection_delay_raw", "Raw grid connection countdown; unit not verified"},
	v1.InverterQuantity_DERATING_MODE:             {"gohome_growatt_inverter_derating_mode", "Reported derating mode code"},
	v1.InverterQuantity_STATUS:                    {"gohome_growatt_inverter_status", "Reported inverter status code"},
	v1.InverterQuantity_OPERATING_MODE:            {"gohome_growatt_inverter_operating_mode", "Reported operating mode code"},
	v1.InverterQuantity_SYSTEM_WORK_MODE:          {"gohome_growatt_inverter_system_work_mode", "Reported system work mode code"},
	v1.InverterQuantity_DRY_CONTACT_STATUS:        {"gohome_growatt_inverter_dry_contact_status", "Reported dry contact status code"},
	v1.InverterQuantity_LEAKAGE_CURRENT_RAW:       {"gohome_growatt_inverter_leakage_current_raw", "Raw grid leakage current register; scale not verified"},
	v1.InverterQuantity_INSULATION_RESISTANCE_RAW: {"gohome_growatt_inverter_insulation_resistance_raw", "Raw PV insulation register; scale and sentinel values not verified"},
	v1.InverterQuantity_GRID_VOLTAGE_VOLTS:        {"gohome_growatt_inverter_grid_voltage_volts", "AC phase voltage in volts"},
	v1.InverterQuantity_GRID_CURRENT_AMPERES:      {"gohome_growatt_inverter_grid_current_amperes", "AC phase current in amperes"},
	v1.InverterQuantity_PHASE_APPARENT_POWER_VA:   {"gohome_growatt_inverter_phase_apparent_power_va", "Reported phase apparent power in VA"},
	v1.InverterQuantity_STRING_VOLTAGE_VOLTS:      {"gohome_growatt_inverter_string_voltage_volts", "PV input voltage in volts"},
	v1.InverterQuantity_STRING_CURRENT_AMPERES:    {"gohome_growatt_inverter_string_current_amperes", "PV input current in amperes"},
	v1.InverterQuantity_STRING_POWER_WATTS:        {"gohome_growatt_inverter_string_power_watts", "PV input power in watts"},
	v1.InverterQuantity_STRING_TODAY_ENERGY_KWH:   {"gohome_growatt_inverter_string_today_energy_kwh", "PV input today energy in kWh"},
	v1.InverterQuantity_STRING_TOTAL_ENERGY_KWH:   {"gohome_growatt_inverter_string_total_energy_kwh", "PV input total energy in kWh"},
	v1.InverterQuantity_TEMPERATURE_CELSIUS:       {"gohome_growatt_inverter_temperature_celsius", "Inverter temperature channel in degrees Celsius"},
	v1.InverterQuantity_FAULT_WORD:                {"gohome_growatt_inverter_fault_word", "Raw system fault bitmask"},
	v1.InverterQuantity_DIAGNOSTIC_CODE:           {"gohome_growatt_inverter_diagnostic_code", "Raw vendor diagnostic code"},
}

// A MIN has one AC phase, two PV inputs and temperature channels 1, 2 and 5. The response also has fields for more, which
// always read 0. They are left out by name because a real 0, such as the grid voltage in a power cut, must be kept.
var inverterFields = []inverterField{
	{"fac", v1.InverterQuantity_GRID_FREQUENCY_HERTZ, ""},
	{"pac", v1.InverterQuantity_OUTPUT_POWER_WATTS, ""},
	{"ppv", v1.InverterQuantity_PV_POWER_WATTS, ""},
	{"pf", v1.InverterQuantity_POWER_FACTOR, ""},
	{"eacToday", v1.InverterQuantity_TODAY_ENERGY_KWH, ""},
	{"eacTotal", v1.InverterQuantity_TOTAL_ENERGY_KWH, ""},
	{"epvTotal", v1.InverterQuantity_PV_TOTAL_ENERGY_KWH, ""},
	{"pBusVoltage", v1.InverterQuantity_BUS_VOLTAGE_VOLTS, ""},
	{"timeTotal", v1.InverterQuantity_OPERATING_TIME_RAW, ""},
	{"opFullwatt", v1.InverterQuantity_OUTPUT_LIMIT_RAW, ""},
	{"realOPPercent", v1.InverterQuantity_OUTPUT_PERCENT, ""},
	{"invDelayTime", v1.InverterQuantity_CONNECTION_DELAY_RAW, ""},
	{"deratingMode", v1.InverterQuantity_DERATING_MODE, ""},
	{"status", v1.InverterQuantity_STATUS, ""},
	{"operatingMode", v1.InverterQuantity_OPERATING_MODE, ""},
	{"uwSysWorkMode", v1.InverterQuantity_SYSTEM_WORK_MODE, ""},
	{"dryContactStatus", v1.InverterQuantity_DRY_CONTACT_STATUS, ""},
	{"gfci", v1.InverterQuantity_LEAKAGE_CURRENT_RAW, ""},
	{"iso", v1.InverterQuantity_INSULATION_RESISTANCE_RAW, ""},
	{"vac1", v1.InverterQuantity_GRID_VOLTAGE_VOLTS, "1"},
	{"iac1", v1.InverterQuantity_GRID_CURRENT_AMPERES, "1"},
	{"pac1", v1.InverterQuantity_PHASE_APPARENT_POWER_VA, "1"},
	{"vpv1", v1.InverterQuantity_STRING_VOLTAGE_VOLTS, "1"},
	{"ipv1", v1.InverterQuantity_STRING_CURRENT_AMPERES, "1"},
	{"ppv1", v1.InverterQuantity_STRING_POWER_WATTS, "1"},
	{"epv1Today", v1.InverterQuantity_STRING_TODAY_ENERGY_KWH, "1"},
	{"epv1Total", v1.InverterQuantity_STRING_TOTAL_ENERGY_KWH, "1"},
	{"vpv2", v1.InverterQuantity_STRING_VOLTAGE_VOLTS, "2"},
	{"ipv2", v1.InverterQuantity_STRING_CURRENT_AMPERES, "2"},
	{"ppv2", v1.InverterQuantity_STRING_POWER_WATTS, "2"},
	{"epv2Today", v1.InverterQuantity_STRING_TODAY_ENERGY_KWH, "2"},
	{"epv2Total", v1.InverterQuantity_STRING_TOTAL_ENERGY_KWH, "2"},
	{"temp1", v1.InverterQuantity_TEMPERATURE_CELSIUS, "1"},
	{"temp2", v1.InverterQuantity_TEMPERATURE_CELSIUS, "2"},
	{"temp5", v1.InverterQuantity_TEMPERATURE_CELSIUS, "5"},
	{"sysFaultWord", v1.InverterQuantity_FAULT_WORD, "0"},
	{"sysFaultWord1", v1.InverterQuantity_FAULT_WORD, "1"},
	{"sysFaultWord2", v1.InverterQuantity_FAULT_WORD, "2"},
	{"sysFaultWord3", v1.InverterQuantity_FAULT_WORD, "3"},
	{"sysFaultWord4", v1.InverterQuantity_FAULT_WORD, "4"},
	{"sysFaultWord5", v1.InverterQuantity_FAULT_WORD, "5"},
	{"sysFaultWord6", v1.InverterQuantity_FAULT_WORD, "6"},
	{"sysFaultWord7", v1.InverterQuantity_FAULT_WORD, "7"},
	{"faultType", v1.InverterQuantity_DIAGNOSTIC_CODE, "faultType"},
	{"faultType1", v1.InverterQuantity_DIAGNOSTIC_CODE, "faultType1"},
	{"warnCode", v1.InverterQuantity_DIAGNOSTIC_CODE, "warnCode"},
	{"warnCode1", v1.InverterQuantity_DIAGNOSTIC_CODE, "warnCode1"},
	{"newWarnCode", v1.InverterQuantity_DIAGNOSTIC_CODE, "newWarnCode"},
	{"newWarnSubCode", v1.InverterQuantity_DIAGNOSTIC_CODE, "newWarnSubCode"},
}

func decodeInverterReading(row map[string]any, serial, timezone string) (inverterReading, error) {
	at, err := parseGrowattTimestamp(row["time"], timezone)
	if err != nil {
		return inverterReading{}, err
	}
	telemetry := &v1.InverterTelemetry{Serial: serial, ObservedAt: at.Format(time.RFC3339)}
	for _, field := range inverterFields {
		if value, ok := parseNumber(row[field.source]); ok {
			telemetry.Measurements = append(telemetry.Measurements, &v1.InverterMeasurement{Quantity: field.quantity, Channel: field.channel, Value: value})
		}
	}
	return inverterReading{telemetry: telemetry, readAt: at}, nil
}
