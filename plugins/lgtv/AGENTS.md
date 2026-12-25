# LG webOS TV Plugin

Read-only telemetry from a rooted LG webOS television over local SSH using `luna-send`.

## What This Is

Polls a single rooted LG webOS TV on the local network in one batched, read-only SSH exec session per scrape. Exports power state, active foreground app or HDMI input, video output signal (resolution, refresh rate, HDR mode, Game Mode, ALLM, FreeSync), active picture settings, OLED panel health (cumulative panel hours, short/long pixel refresh counters, panel temperature), audio volume/output, and HDMI input signal state.

When the TV is powered off or in deep standby and refuses or times out the TCP connection on port 22, the plugin reports `power_state = off` (`reachable = false`) as a successful scrape rather than an error. SSH key errors, authentication rejections, and host-key mismatches fail the scrape.

## Capabilities

- Read current power state, foreground app/HDMI input, video signal lock, HDR/VRR/game-mode flags, picture settings, OLED panel usage/refreshes/temperature, audio output/volume, and HDMI port signal states via `GetTelevisionStatus`.
- Export low-cardinality Prometheus metrics for VictoriaMetrics and Grafana.

## Limits

- Strictly read-only: never launches apps, switches inputs, changes picture or audio settings, or sends power commands.
- Requires root SSH key authentication on the TV (`luna-send` on webOS).

## RPCs

- `gohome.plugins.lgtv.v1.LgtvService/GetTelevisionStatus`: returns the current `TelevisionStatus` snapshot (or `TELEVISION_POWER_STATE_OFF` with `reachable=false` when the TV is powered off on the LAN).

## Metrics

- `gohome_lgtv_scrape_success`
- `gohome_lgtv_last_success_timestamp_seconds`
- `gohome_lgtv_info{device,model,firmware,sdk}`
- `gohome_lgtv_power_on{device}`
- `gohome_lgtv_screen_on{device}`
- `gohome_lgtv_power_state{device,state="off|active|screen_off|active_standby|suspend"}`
- `gohome_lgtv_foreground_app_info{device,app_id}`
- `gohome_lgtv_signal_locked{device}`
- `gohome_lgtv_video_width_pixels{device}`
- `gohome_lgtv_video_height_pixels{device}`
- `gohome_lgtv_video_frame_rate_hz{device}`
- `gohome_lgtv_video_game_mode{device}`
- `gohome_lgtv_video_allm_enabled{device}`
- `gohome_lgtv_video_freesync_enabled{device}`
- `gohome_lgtv_video_hdr_mode_info{device,hdr_type}`
- `gohome_lgtv_picture_mode_info{device,mode,dynamic_range,input}`
- `gohome_lgtv_picture_backlight_percent{device}`
- `gohome_lgtv_picture_contrast{device}`
- `gohome_lgtv_picture_brightness{device}`
- `gohome_lgtv_picture_sharpness{device}`
- `gohome_lgtv_picture_color_temperature{device}`
- `gohome_lgtv_oled_panel_usage_hours{device}`
- `gohome_lgtv_oled_pixel_refresh_total{device,kind="short|long"}`
- `gohome_lgtv_oled_pixel_refresh_last_hours{device,kind="short|long"}`
- `gohome_lgtv_oled_panel_temperature_celsius{device}`
- `gohome_lgtv_audio_volume{device}`
- `gohome_lgtv_audio_muted{device}`
- `gohome_lgtv_audio_output_info{device,output}`
- `gohome_lgtv_hdmi_input_signal{device,port,id}`

## Errors

- Missing/unreadable SSH key file or invalid key format: fails the scrape (`gohome_lgtv_scrape_success=0`).
- SSH authentication failure or pinned host-key mismatch: fails the scrape (`gohome_lgtv_scrape_success=0`).
- A hostname that does not resolve: fails the scrape. The name must resolve while the TV is off; otherwise use an IP address.
- The TV answers, but its power state is missing or unknown: `power_on`, `screen_on` and `power_state` are absent and the scrape succeeds.
- TCP connection refused / host unreachable / dial timeout: treated as normal TV power-off / standby (`gohome_lgtv_power_on=0`, `gohome_lgtv_scrape_success=1`).
