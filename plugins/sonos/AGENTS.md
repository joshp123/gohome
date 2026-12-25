# Sonos - Agent Context

## What This Is
Read-only view of the Sonos system over its local UPnP interface (port 1400, no login).

## Capabilities
- List zones and their players, with each player's home-theatre channels
- Read each zone's transport state, volume, mute and loaded track

## Limits
- Read-only. The plugin sends only these SOAP actions: `ZoneGroupTopology#GetZoneGroupState`,
  `AVTransport#GetTransportInfo`, `AVTransport#GetPositionInfo`, `RenderingControl#GetVolume`,
  `RenderingControl#GetMute`, and the Get actions behind `GetDiagnostics`. It cannot play, pause, seek or change volume.
- Volume is the coordinator's, which for a home-theatre zone is the zone's volume.
- Local network only.

## Methods
- `GetZones`: zones, coordinator, and players (UUID, name, host, software version, channels, satellite).
  Channels: `LF,RF` front (the home-theatre player), `LR`/`RR` rear surrounds, `SW` sub.
- `GetPlayback`: per zone: state, volume (0-100), muted, and the track when one is loaded.
  A track URI starting `x-sonos-htastream:` is TV audio over HDMI, so a PLAYING zone with that URI means the TV is on.
- `GetDiagnostics`: per zone: tone, sub, surround and calibration settings, transport details, and `read_errors`.
  Each reading fails on its own: what could be read stays.

## State
Metrics (Prometheus), read on every scrape:
- `gohome_sonos_scrape_success`
- `gohome_sonos_last_success_timestamp_seconds`
- `gohome_sonos_zone_reachable{zone}`
- `gohome_sonos_transport_state{zone,state}` (1 for the current state of: playing, paused, stopped, transitioning, no_media)
- `gohome_sonos_volume{zone}`
- `gohome_sonos_muted{zone}`

The rest have the prefix `gohome_sonos_` and the label `{zone}` unless stated:
- `bass`, `treble`: raw -10 to 10 settings.
- `loudness`, `output_fixed`, `room_calibration_enabled`, `room_calibration_available`,
  `crossfade`, `surround_enabled`, `sub_enabled`, `night_mode`, `speech_enhance_enabled`: 0/1.
- `sub_gain`, `audio_delay`, `dialog_level`, `surround_mode`, `surround_level`,
  `music_surround_level`, `height_channel_level`: raw vendor settings.
- `audio_input_format`: raw HTAudioIn code.
- `track_number`, `queue_tracks`: what the loaded medium reports, not tracks ever played.
- `transport_speed`: playback-speed multiplier.
- `track_duration_seconds`, `media_duration_seconds`, `track_position_seconds`, `sleep_timer_remaining_seconds`:
  seconds; unknown/stream duration and inactive sleep timer absent.
- `play_mode{zone,mode}`, `transport_status{zone,status}`: 1 for the current state.

Track titles are only in `GetPlayback`, never in metric labels. A failed read emits no values
for what failed, so a gap means unknown, not stopped. A failed diagnostic read sets `scrape_success` to 0 and leaves out only its own fields.

## Errors
- `Unavailable`: the player did not answer, or answered with a UPnP fault.

## Required Config
Canonical config file: `/etc/gohome/config.pbtxt` (textproto).

Fields:
- `sonos.base_url` (required): any player's UPnP address; the topology names the rest.

Example:
```
sonos {
  base_url: "http://192.0.2.10:1400"
}
```

## What is left out

Written by AI on 2026.11.08 by model gpt-6-astra. Revised on 2026.12.25 by model claude opus 5.6.

- Track titles and URIs stay out of time-series labels.
- Absolute time, absolute counters and recording mode: a real player reports NOT_IMPLEMENTED or a signed-integer maximum.
- Headphone state, decibel volume and running alarm: a real player rejects GetHeadphoneConnected, GetVolumeDB and GetRunningAlarmProperties.
- Libraries, favourites, playlists, scheduled alarms and artwork are content, not measurements.
- Network and account identifiers, LED and button configuration, and capabilities are static.
- There is no playback history: the players' UPnP service descriptions have no endpoint for it, and the queue is not history.

Each scrape sends 26 local Get requests per zone, plus one for the topology.
No cloud requests, subscriptions or control operations.

Source contracts: each player's `/xml/AVTransport1.xml`, `/xml/RenderingControl1.xml`
and `/xml/DeviceProperties1.xml`; EQ names follow
[SoCo](https://github.com/SoCo/SoCo/blob/master/soco/core.py).
