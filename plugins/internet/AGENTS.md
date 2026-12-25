# Internet Probe Plugin

Active probing of the home gateway and the internet beyond it.

## Capabilities

- Concurrent unprivileged ICMP probing (`SOCK_DGRAM` `IPPROTO_ICMP`) to the local gateway and diverse external anycast targets for sub-millisecond RTT histograms, jitter, and packet loss.
- Synthetic DNS resolution checks against the local resolver using benign public domains (never logs real user DNS queries).
- Lightweight HTTPS reachability check measuring true TTFB (first response byte) and total duration.
- Persisted outage detection distinguishing upstream WAN outages (gateway reachable, all external targets down) from local gateway/LAN failures. Completed outages survive restarts; one still open at a restart is counted from the restart.

## Limits

- Small probes only, about 200 bytes a second. Never runs bandwidth speedtests and never inspects or logs user traffic or visited sites.
- Requires unprivileged ICMP sockets (`net.ipv4.ping_group_range` covering the `gohome` user on Linux).

## RPCs

- `gohome.plugins.internet.v1.InternetService/GetInternetStatus`: returns current WAN/gateway reachability, per-target ICMP telemetry, DNS and HTTPS probe results, and persisted outage history.

## Metrics

- `gohome_internet_wan_up`
- `gohome_internet_gateway_up`
- `gohome_internet_icmp_rtt_milliseconds{target,role}` (histogram)
- `gohome_internet_icmp_rtt_last_milliseconds{target,role}`
- `gohome_internet_icmp_jitter_milliseconds{target,role}`
- `gohome_internet_icmp_probes_sent_total{target,role}`
- `gohome_internet_icmp_probes_failed_total{target,role}`
- `gohome_internet_dns_ok{resolver}`
- `gohome_internet_dns_lookup_milliseconds{resolver}`
- `gohome_internet_dns_checks_total{resolver}`
- `gohome_internet_dns_failures_total{resolver}`
- `gohome_internet_https_ok{target}`
- `gohome_internet_https_ttfb_milliseconds{target}`
- `gohome_internet_https_total_milliseconds{target}`
- `gohome_internet_https_checks_total{target}`
- `gohome_internet_https_failures_total{target}`
- `gohome_internet_outages_total{scope="wan|lan"}`
- `gohome_internet_last_outage_duration_seconds{scope="wan|lan"}`
- `gohome_internet_last_outage_timestamp_seconds{scope="wan|lan"}`
- `gohome_internet_scrape_success`
- `gohome_internet_last_success_timestamp_seconds`

## Errors

- The log names the scope and each target's error when an outage is confirmed, and the first of a run of DNS or HTTPS failures.
- A closed `ping_group_range` looks like a `lan` outage from the start. The logged error says `open unprivileged ICMP socket`.
