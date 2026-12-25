# Source health

Written by AI on 2026.11.06 by model gpt-6-astra.

Registry health follows collection, not plugin construction. Before the first
read it is DEGRADED with "Awaiting first source read". All of a plugin's `*_scrape_success` gauges must be 1,
collection must have completed within three minutes, and the oldest reported
`*_last_success_timestamp_seconds` must be within 15 minutes. This accommodates
the existing five-minute Growatt and ten-minute Daikin fetch intervals.
Configuration failures remain ERROR.

`ListPlugins` and `DescribePlugin` expose `last_success` as a protobuf Timestamp.
It is absent before any successful read and does not advance on a failure.
Plugins without a last-success gauge use the successful collection time; cached
collectors must supply the actual fetch timestamp. RPC reads do not update this
collection-based health. Source timestamps remain separate from fetch timestamps.

Collectors must emit no source values on read failure, and omit fields absent
from a successful response. Diagnostic success and last-success metrics remain.
The core observes these existing metrics; Weheat, Roborock and new plugins need
no additional health interface. Collector instances are shared and serialized
across HTTP endpoints.

VictoriaMetrics scrapes `/metrics/core` and `/metrics/<plugin_id>` independently.
One timed-out source therefore cannot discard another source's scrape. The
aggregate `/metrics` endpoint remains available for manual inspection and still
waits for all sources.

Growatt resolves the requested plant through `device/list` and reads its single
MIN inverter. Multiple inverters and unsupported device types return an explicit
error rather than choosing or summing account devices. Power older than 15 minutes
is absent from metrics and the optional RPC power field; energy totals and the
source timestamp remain available. This covers overnight inverter inactivity.

OAuth refresh is scheduled before the token's final minute, preventing the
30-second unavailable-token interval seen before each Tado refresh.

`scripts/source-alert.sh`, run on a timer that the host sets, sends to a chat webhook:

- one alert when a plugin, or a single device, has had no good read for six hours;
- one when a node's registry has not answered for 15 minutes;
- one when each of them recovers.

What it last saw survives restarts in `/var/lib/gohome-source-alert`; a source with no recorded success gets six hours
from its first observation. Old Growatt device data does not trigger an alert while API reads succeed. The service
loads the webhook URL through a systemd credential.

To see its decisions without sending or changing anything:

```sh
GOHOME_GRPC_ADDR=<host>:9000 GOHOME_VM_URL=http://<host>/vm bash scripts/source-alert.sh --dry-run
```

Run it on the host to use the saved observations, with the host's `GOHOME_REMOTE_REGISTRIES` and
`GOHOME_ALERT_IGNORED_DEVICES` for the same result.

Read-only live failure/recovery probe (provide a sensor URL and an unreachable URL):

```sh
AIRGRADIENT_LIVE_URL=... AIRGRADIENT_DOWN_URL=... devenv shell -- \
  go test ./plugins/airgradient -run TestLiveSourceFailureRemovesReadings -v
```
