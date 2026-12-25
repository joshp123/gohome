---
name: gohome
description: Use when Openclaw needs to test or operate GoHome (Home Assistant clone) via gRPC discovery, metrics, and Grafana.
---

# GoHome Skill

This skill teaches Openclaw how to discover capabilities and validate the GoHome stack
using the repo CLI, Prometheus metrics, and Grafana.

## Quick start

Set the target host and ports (optional; defaults read from config or MagicDNS):

```sh
export GOHOME_HOST="gohome"
export GOHOME_HTTP_BASE="http://${GOHOME_HOST}:8080"
export GOHOME_GRPC_ADDR="${GOHOME_HOST}:9000"
```

A deployment can have several gohome nodes. List them all and `gohome-cli` finds the one that runs a plugin:

```sh
export GOHOME_GRPC_ADDRS="${GOHOME_HOST}:9000,<other node>:9000"
```

Use the CLI on PATH (preferred, installed by the nix-openclaw plugin):

```sh
gohome-cli services
```

Use the CLI from source if needed:

```sh
go run ./cmd/gohome-cli services
```

If Go is not available, build with Nix and run the CLI from the result:

```sh
nix build .#packages.x86_64-linux.default
./result/bin/gohome-cli services
```

## Discovery flow (read-only)

1) List plugins:

```sh
gohome-cli plugins list
```

2) Describe a plugin:

```sh
gohome-cli plugins describe tado
```

3) List methods for a service:

```sh
gohome-cli methods gohome.plugins.tado.v1.TadoService
```

4) Call a safe RPC (read-only):

```sh
jq -n '{}' | gohome-cli call \
  gohome.plugins.tado.v1.TadoService/ListZones
```

## Friendly CLI (agent-friendly)

Roborock:

```sh
gohome-cli roborock status
gohome-cli roborock rooms
gohome-cli roborock map --labels names
```

## Sending maps to users (Telegram/messaging)

When user asks for a map, send it as an image they can see inline. Use the MEDIA: syntax with the gohome map URL:

```
MEDIA:http://gohome:8080/roborock/map.png?device_name=<device name>&labels=names

Robot on dock. Battery 100%.
```

This sends the map image directly in the chat. Options:
- `labels=names` — room names (recommended)
- `labels=segments` — segment IDs
- no labels param — clean map

Do NOT just describe the map or show it in a code block — send it as a MEDIA: image so users can see it.

Tado:

```sh
gohome-cli tado zones
```

Weheat (read-only):

```sh
gohome-cli weheat status
gohome-cli weheat energy
```

Sonos (read-only: what's playing and at what volume; it cannot play, pause or change volume):

```sh
gohome-cli sonos status
```

## Metrics validation

Confirm the Tado scraper is healthy and metrics are present:

```sh
curl -s "${GOHOME_HTTP_BASE}/metrics/tado" | rg -n "gohome_tado_"
```

Expect:
- `gohome_tado_scrape_success 1`
- zone temperature + humidity metrics

Confirm Weheat metrics:

```sh
curl -s "${GOHOME_HTTP_BASE}/metrics/weheat" | rg -n "gohome_weheat_"
```

Expect:
- `gohome_weheat_scrape_success 1`
- per-heat-pump log + energy metrics

## Grafana access

Grafana is proxied under:

```
http://${GOHOME_HOST}/grafana/
```

Use MagicDNS (`gohome`) or set `GOHOME_HOST` to the tailnet FQDN if needed.

## Changing devices (requires explicit approval)

`gohome-act` changes devices, within the limits of a policy file and with an audit log. Run it only after the user
approves the action. Flags go before the command.

```sh
gohome-act --dry-run tado set <zone> <temperature>
gohome-act --reason "<why>" tado set <zone> <temperature>
gohome-act daikin temp <unit> <heating|cooling|auto> <temperature>
gohome-act daikin power <unit> <on|off>
gohome-act roborock clean <room|--all>
gohome-act roborock dock
gohome-act roborock locate
```

It reads `/etc/gohome/actuation-policy.pbtxt` (or `--policy`, or `GOHOME_ACTUATION_POLICY`) and refuses everything
without one. `gohome-cli call` can reach the same RPCs with no policy and no log: use it to read, not as a way round a
refusal.

## Troubleshooting

- If DNS fails, verify MagicDNS is enabled and run `tailscale status`.
- If metrics are missing, check `gohome_tado_scrape_success` / `gohome_weheat_scrape_success` and token validity.
- Prefer `jq -n` to build JSON for gRPC calls; it avoids quoting mistakes.
- `gohome-cli` reads `/etc/gohome/config.pbtxt` (or `~/.config/gohome/config.pbtxt`) for default host info.
