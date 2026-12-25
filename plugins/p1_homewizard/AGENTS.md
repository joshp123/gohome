# P1 Homewizard - Agent Context

## What This Is
P1 Homewizard exposes Dutch smart meter telemetry over a local HTTP API.

## Capabilities
- Read device info
- Read current power, energy totals, sag, swell and power-failure counts, and Wi-Fi signal strength
- Read raw DSMR telegram

## Limits
- Read-only (no control)
- Local LAN access only
- Costs are derived from configured tariffs and may be inaccurate

## Methods
- `GetInfo`: returns product metadata.
- `GetReading`: returns the typed reading and the power-failure log.
- `GetSnapshot`: returns the whole `/api/v1/data` reply, including fields the plugin does not decode.
- `GetTelegram`: returns raw DSMR telegram text.

## State
- Metrics: active power, import/export totals (kWh), tariff, current, sag/swell counts, power-fail counts, power-failure log,
  configured tariffs and costs, Wi-Fi strength, meter and firmware info, scrape health.
- The meter's telegram logs its long power failures. `power_failure_duration_seconds` holds each one at the time the power came
  back, and is sent again at every scrape. Read it with `last_over_time` or `max_over_time`, never `sum_over_time` or `count_over_time`.
- Costs are absent without tariffs, or when the meter does not supply a register that has one.

## Voltage and history

Written by AI on 2026.11.08 by model claude opus 5.5. Revised on 2026.12.25 by model claude opus 5.6.

The plugin does not decode mains voltage. [HomeWizard](https://api-documentation.homewizard.com/docs/v1/measurement/) sends
`active_voltage_l1_v` only when the smart meter supplies it; `GetSnapshot` shows whether yours does. Do not estimate voltage from
power and current or assume 230 V. Sag and swell counters count events, not hours or voltage.

[The local API has no history](https://api-documentation.homewizard.com/docs/introduction/), so nothing but the
power-failure log can be backfilled from the meter.

## Required Config

Canonical config file: `/etc/gohome/config.pbtxt` (textproto).

Fields:
- `p1_homewizard.base_url` (required)
- `p1_homewizard.tariff_import_t1_eur_per_kwh`
- `p1_homewizard.tariff_import_t2_eur_per_kwh`
- `p1_homewizard.tariff_export_t1_eur_per_kwh`
- `p1_homewizard.tariff_export_t2_eur_per_kwh`

An export tariff is what you are paid for each exported kWh. Make it negative if exporting costs you money.

Example:
```
p1_homewizard {
  base_url: "http://192.0.2.48"
  tariff_import_t1_eur_per_kwh: 0.30
  tariff_import_t2_eur_per_kwh: 0.25
  tariff_export_t1_eur_per_kwh: 0.10
  tariff_export_t2_eur_per_kwh: 0.08
}
```
