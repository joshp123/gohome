# Weheat - Agent Context

## What This Is
Weheat reads cloud telemetry from Weheat heat pumps (Sparrow/BlackBird/Flint). This plugin is **read-only**.

## Limits
- Cloud polling only (no LAN access).
- Needs a WeHeat account sign-in (OAuth). The client credentials are built in.
- No control endpoints discovered (read-only).
- Weheat refuses third-party access to raw log history; hourly history is available.

## Methods
- `ListHeatPumps`: list available heat pumps (optionally filter by device state).
- `GetLatestTelemetry`: the main readings of the most recent log, typed.
- `GetEnergySummary`: lifetime energy totals of the outdoor and indoor unit, typed.
- `GetLatestLog`: the most recent log as JSON with every field, also when the pump is offline.
- `GetLogViews`: hourly log aggregates for up to seven days, as Weheat's own JSON.
- `GetEnergyLogs`: energy per hour for up to seven days, as JSON.

`GetLatestTelemetry` and `GetEnergySummary` use the first heat pump when no ID is given.

## State
- Metrics: `gohome_weheat_log_*` for the latest log, `gohome_weheat_energy_log_*` for the latest hourly energy bucket, plus energy totals and scrape success.
- Use Grafana for history.

## Errors
- OAuth auth failures (refresh token invalid/expired)
- Heat pump not found
- API outages or rate limits

## Required Config
Canonical config file: `/etc/gohome/config.pbtxt` (textproto).

Fields:
- `weheat {}` (its presence enables the plugin; it has no settings)
- `oauth.blob_*` (required for refresh token persistence)

State file: `/var/lib/gohome/weheat-credentials.json`

## Signing in

Written by AI on 2026.11.16 by model claude opus 5.5.

gohome uses WeHeat's published Home Assistant client (`HomeAssistantAPI`),
built into the plugin, so WeHeat needs no bootstrap file and no agenix secret.
That client allows only the browser sign-in (auth-code) flow with PKCE, and
only Home Assistant's redirect address. WeHeat rejects `localhost`.

Sign in on the host, as root:

```
gohome oauth auth-code --provider weheat --redirect-url https://my.home-assistant.io/redirect/oauth --no-open
```

Open the printed URL and sign in to WeHeat. The browser ends on a
my.home-assistant.io page; paste that page's full address at the prompt (the
code is inside it). The command writes the state file and the blob copy. Then
`chown gohome:gohome` the state file and restart `gohome`: the running service
keeps the old token in memory.

A refresh that fails with `invalid_grant` "Stale token" means WeHeat revoked
every earlier sign-in (a password change, signing out everywhere, or WeHeat
itself). Retrying cannot recover it; sign in again. gohome logs refresh
failures. Upstream reference: Home Assistant's `weheat` integration
(`homeassistant/components/weheat`), which uses the same client.

## API access and historical data

Written by AI on 2026.11.06 by model gpt-6-astra.

Weheat requires third-party clients to use `/third_party/api/v1`; `/api/v1`
returns HTTP 403. Hourly logs and energy history are available in seven-day
request windows.

`gohome_weheat_log_*` contains live observations, including instantaneous power
in watts. `gohome_weheat_energy_log_*` contains the latest hourly energy bucket.
Missing fields and failed reads export no device values; cached reads do not
advance success timestamps. Offline logs or logs older than five minutes are
excluded, and hourly energy buckets must be within two hours.

`gohome_weheat_history_log_*` and `gohome_weheat_history_energy_*`, labelled
`interval="Hour"`, contain recovered hourly aggregates for a past date range.
Where the live energy counter was not read at both ends of an hour, a
dashboard can take that hour from this history. These are separate from live metrics: never splice averages into raw
series or interpolate missing instantaneous readings.

Weheat's API can return stale lifetime energy counters: they jump to lower
values and then stay unchanged while the pump's other readings go on changing.
The hourly history covers such a period.

## No-reading values

Weheat reports -1 for `tRoom` and `tRoomTarget` while it has no reading from the
room thermostat, and 255 for `dhwFlow` and `centralHeatingFlow` while that pump is
idle; gohome leaves those out.
The recovered hourly history (`history_log_t_room_*`, `history_log_t_room_target_*`)
averaged the -1 into real readings, so those hours showed false lows.
Hours whose minimum was -1 are removed from all six series.
Air temperatures pass through -1 for real and are kept.

## History recovery

Written by AI on 2026.12.25 by model claude opus 5.6.

`plugins/weheat/recover_history.py` fills gaps in the hourly history. It
reads through the hub's RPCs, so the running gohome stays the only OAuth client,
and never overwrites a stored sample. It saves Weheat's responses, the missing
samples and a report to a private directory; add `--import` once you have looked
at them.

```
python3 -B plugins/weheat/recover_history.py --host root@hub.example --vm 'http://<hub>/vm' --start <YYYY-MM-DD> --end <YYYY-MM-DD> --directory /private/history/weheat
```

## API coverage

Written by AI on 2026.11.08 by model gpt-6-astra.

Source: [Weheat's own third-party API documentation and debugger](https://api.weheat.nl/third_party/api/debugger).
Only GET requests under `/third_party` are supported here.

| What the API gives | Exported | Left out and why |
|---|---|---|
| Latest temperatures, power, flow, operation, DHW and cooling codes | Nullable `log_*` metrics | Missing and no-reading values |
| Last cooling time | `gohome_weheat_log_last_cooling_time_timestamp_seconds` | Absent when source timestamp is missing |
| Outdoor-unit lifetime energy, 11 fields | `energy_total_*_kwh` | None |
| Indoor-unit lifetime energy, six fields | `energy_total_ein_iu_*_kwh` | None when returned |
| Latest hourly energy and mean power, including indoor unit | `energy_log_*` | Missing buckets |
| Lifecycle state and status | `gohome_weheat_device_state`, `gohome_weheat_device_status` | None |
| Aggregated log history, including DHW/cooling diagnostics | `GetLogViews` preserves the complete vendor JSON | None |
| Device model, serial, name | Metric labels and RPC | Board/part identifiers and commissioning metadata are not measurements |
| User profile and notification preferences | Not collected | Personal account/UI data |

All use labels `heat_pump_id`, `serial_number`, `name`, `model`.
Indoor-unit lifetime energy uses kWh and suffixes `standby`, `heating`, `dhw`,
`heating_defrost`, `dhw_defrost`, `cooling`. State and status are vendor integer
codes, distinct from the operating mode in `log_state`.
