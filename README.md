# GoHome

GoHome is a minimal, Nix-declarative kernel for home automation written in Go. It collects telemetry from home devices and services, writes it to a Prometheus-compatible time-series database (VictoriaMetrics), backs declarative Grafana dashboards, and exposes optional typed gRPC APIs and CLIs for inspecting and mutating state.

It is designed for a single operator running NixOS. Configuration lives in Nix, secrets stay in files (such as [agenix](https://github.com/ryantm/agenix)), plugins compile into one binary via Go build tags, and there is no web control UI or runtime configuration editing.

## Architecture

### Kernel (`gohome`)

The `gohome` daemon is a single Go binary compiled with only the plugins enabled in Nix. At startup it reads `/etc/gohome/config.pbtxt` (rendered by the NixOS module) and serves two interfaces:

- HTTP (default port `8080`): `/health`, `/metrics` (aggregate), `/metrics/core`, isolated per-plugin endpoints at `/metrics/<plugin_id>`, and optional plugin HTTP routes (such as Hikvision camera snapshots and Roborock map PNGs).
- gRPC with reflection (default port `9000`): the core `gohome.registry.v1.Registry` service (`ListPlugins`, `DescribePlugin`) plus each enabled plugin's typed protobuf service.

Every plugin implements the compile-time `core.Plugin` contract (`internal/core/plugin.go`), including an embedded `AGENTS.md` served through `Registry/DescribePlugin` and collection-based health reporting (`HEALTHY`, `DEGRADED`, `ERROR` with `last_success` timestamps).

### Time-series database (VictoriaMetrics)

When `services.gohome.monitoring.enable` is `true` (the default), the NixOS module runs VictoriaMetrics (`127.0.0.1:8428`, mounted at `/vm`, 100-year retention). VictoriaMetrics scrapes `/metrics/core` and each `/metrics/<plugin_id>` independently (at 15s, 30s, or 60s intervals depending on the source) so one slow or failing integration cannot drop another source's readings.

`gohome backfill` imports historical readings directly into VictoriaMetrics for `growatt`.

### Declarative dashboards (Grafana)

The NixOS module runs Grafana (`127.0.0.1:3000`, mounted at `/grafana/`, with `grafana-image-renderer`) behind nginx and Tailscale HTTPS, and provisions VictoriaMetrics as the default Prometheus datasource. nginx also serves gohome's own HTTP routes under `/gohome/`, which is how a dashboard loads a camera picture or vacuum map.

GoHome ships no dashboards of its own (see [docs/adr/2026-11-12-dashboards-are-not-part-of-gohome.md](docs/adr/2026-11-12-dashboards-are-not-part-of-gohome.md)). Because a dashboard describes one specific house, each deployment declares its own dashboards in NixOS through `services.grafana.provision.dashboards` against the published metrics and plugin HTTP routes.

### Multi-node collection

One deployment can span multiple hosts. A second NixOS host, for example one on the home LAN for local-only devices, sets `services.gohome.monitoring.enable = false`. The Apple Home node is a Mac app, set up as [nodes/applehome/README.md](nodes/applehome/README.md) describes. The hub scrapes both through `services.gohome.remotePlugins` using the same `instance`, `job`, and `source` labels, keeping metrics and dashboards consistent across hosts.

### Access

gRPC, HTTP, Grafana and VictoriaMetrics have no login. Anyone who can reach the gRPC port can control devices, and anyone who can reach nginx can delete stored history through `/vm/`. `gohome-act`'s policy binds only calls made through `gohome-act`. Keep these ports on a private network such as a tailnet. With monitoring enabled, the module's firewall trusts only `tailscale0`; a node with monitoring off must set its own firewall.

### OAuth token rotation

Cloud integrations with rotating OAuth refresh tokens (`tado`, `daikin`, and `weheat`) share an OAuth manager (`internal/oauth`) that refreshes tokens in the background, stores them locally, and mirrors them to S3-compatible object storage so rebuilds preserve auth state. Local-only plugins and nodes do not require blob storage. `gohome oauth` runs initial sign-in flows.

## Plugins and nodes

### Go plugins (`plugins/`)

| Plugin | Mode | Transport / auth | What it exposes |
| --- | --- | --- | --- |
| `tado` | Read + Write | Cloud OAuth | Heating zones, temperatures, humidity; `SetTemperature` |
| `daikin` | Read + Write | Cloud OAuth | HVAC units, state, energy; `SetOnOff`, `SetOperationMode`, `SetTemperature` |
| `roborock` | Read + Write | Local TCP (cloud bootstrap) | Vacuum status, rooms, cleaning history, map PNG; clean, dock, locate, fan/mop controls |
| `p1_homewizard` | Read-only | Local HTTP | Dutch smart meter electricity power, import/export energy, tariffs, voltage sags/swells, and power-failure log |
| `weheat` | Read-only | Cloud OAuth | Heat pump telemetry, logs, and energy totals |
| `growatt` | Read-only | Cloud API token | Solar inverter plant status and generation telemetry |
| `airgradient` | Read-only | Local HTTP | Air-quality sensor readings and device config |
| `shelly` | Read-only | Local HTTP | Shelly 2PM Gen3 roller shutter positions and relay telemetry |
| `sonos` | Read-only | Local UPnP | Speaker zones, groups, volume, and playback state |
| `hikvision` | Read-only | Local ISAPI (Digest auth) | Camera status, live snapshots, recorded frames, alarm list, event stream |
| `casambi` | Read-only | Local gRPC bridge | Lights, scenes, switches, and switch presses |
| `brother` | Read-only | Local HTTP CSV | Printer toner, drum, page counts, paper jams, and recent errors |
| `unifi` | Read-only | Local HTTPS, Viewer login | LAN, Wi-Fi, WAN, device and per-client telemetry |
| `lgtv` | Read-only | Local SSH (rooted webOS) | Power state, foreground app, video signal, picture settings, OLED panel health, audio and HDMI inputs |
| `internet` | Read-only | ICMP, DNS and HTTPS probes | Gateway and internet reachability, latency, jitter and outages |

### Standalone nodes (`nodes/`)

| Node | Mode | Platform | What it exposes |
| --- | --- | --- | --- |
| `applehome` | Read-only | macOS (Swift / Mac Catalyst) | Reads HomeKit accessories via Apple's HomeKit framework and serves the GoHome registry, gRPC service, and `/metrics/applehome` for hub scraping |

## Optional APIs and CLIs

Most plugins are read-only telemetry collectors. Where you want to inspect live state or mutate devices that support writes, GoHome splits read and write tooling into two binaries.

### `gohome-cli` (read-only)

`gohome-cli` queries one or more GoHome nodes (`--addrs host1:9000,host2:9000`, `GOHOME_GRPC_ADDRS`, or `GOHOME_GRPC_ADDR`) and formats output as plain text or `--json`. All device subcommands are read-only. `gohome-cli call` is not: it calls any RPC, including ones that change devices, and no policy or audit log applies.

```bash
# Discover plugins, health, and embedded AGENTS.md across nodes
gohome-cli plugins list
gohome-cli plugins describe tado
gohome-cli services
gohome-cli methods gohome.plugins.p1_homewizard.v1.P1HomewizardService

# Read live device state
gohome-cli p1 status
gohome-cli tado zones
gohome-cli daikin list
gohome-cli roborock status
gohome-cli --json unifi status
```

### `gohome-act` (optional, policy-gated writes)

`gohome-act` executes state-mutating RPCs (`tado`, `daikin`, and `roborock`). Before dialing any device, it evaluates a deny-by-default `ActuationPolicy` protobuf text file, `/etc/gohome/actuation-policy.pbtxt`. The NixOS module does not create that file: supply it yourself, for example with `environment.etc`, starting from [docs/actuation-policy.example.pbtxt](docs/actuation-policy.example.pbtxt). Without it `gohome-act` refuses every command.

- Target allowlists (anything unlisted is denied)
- Numeric bounds (such as minimum and maximum temperatures)
- Rolling per-rule rate limits
- Action tiers (`ACTION_TIER_BOUNDED_REVERSIBLE` and `ACTION_TIER_HIGH_IMPACT_APPROVAL_REQUIRED`), with `--away` escalation and optional approval leases via `agent-keyring`
- `--dry-run` evaluation and an append-only JSONL audit log of every allowed and denied attempt. A write that cannot be logged is refused

```bash
# Check policy without contacting a device
gohome-act --policy ./docs/actuation-policy.example.pbtxt policy check tado set_temperature living_room 21
gohome-act --dry-run tado set living_room 21

# Execute a policy-gated write
gohome-act --reason "warm living room" tado set living_room 21
gohome-act daikin temp study heating 21
gohome-act roborock clean kitchen
```

## NixOS configuration

This repository contains the GoHome product and NixOS module only; host configurations, secrets, and Grafana dashboards live in each deployment's own NixOS repository.

Setting an attribute under `services.gohome.plugins.<name>` configures that plugin and adds its Go build tag (`gohome_plugin_<name>`) to the compiled binary.

```nix
{
  inputs.gohome.url = "github:joshp123/gohome";

  outputs = { nixpkgs, gohome, ... }: {
    nixosConfigurations.myhost = nixpkgs.lib.nixosSystem {
      modules = [
        gohome.nixosModules.default
        ({ config, ... }: {
          services.gohome = {
            enable = true;
            tailscale.authKeyFile = config.age.secrets.tailscale-auth.path;

            plugins = {
              p1_homewizard.baseUrl = "http://192.0.2.48";
              airgradient.baseUrl = "http://192.0.2.43";
            };

            # Optional: scrape plugins running on another GoHome or Apple Home node
            remotePlugins = {
              shelly = "192.0.2.5:8080";
              applehome = "192.0.2.6:8080";
            };
          };

          # Provision your own declarative Grafana dashboards here
          services.grafana.provision.dashboards.settings.providers = [
            {
              name = "house";
              options.path = ./dashboards;
            }
          ];
        })
      ];
    };
  };
}
```

When enabling `tado`, `daikin`, or `weheat`, also configure `services.gohome.oauth` (`blobEndpoint`, `blobBucket`, `blobAccessKeyFile`, and `blobSecretKeyFile`). See [nix/module.nix](nix/module.nix) for all module and plugin options.

## Development

Enter the development shell with devenv:

```bash
devenv shell
```

Generate protobuf code, run tests, and run lint checks (`buf` and `golangci-lint`):

```bash
bash tools/generate.sh
go test ./...
go vet ./...
./scripts/check-lint
```

Run the server locally with selected plugins compiled in:

```bash
go run -tags gohome_plugin_p1_homewizard,gohome_plugin_airgradient \
  ./cmd/gohome -config /path/to/config.pbtxt
```

To add a plugin: define its protobuf contract under `proto/plugins/<name>.proto`, implement `core.Plugin`, Prometheus collectors, and `AGENTS.md` under `plugins/<name>/`, register its build tag in `internal/plugins/<name>.go` and `.golangci.yml`, list the proto in `tools/generate.sh`, and wire its typed config into `proto/config/v1/config.proto` and `nix/module.nix`. A row in `cmd/gohome-cli/device_commands.go` gives it a command.

## Documentation

- [docs/adr/2026-11-12-dashboards-are-not-part-of-gohome.md](docs/adr/2026-11-12-dashboards-are-not-part-of-gohome.md): why dashboards live in each deployment's NixOS config
- [docs/source-health.md](docs/source-health.md): collection-based plugin health and alerting
- [docs/actuation-policy.example.pbtxt](docs/actuation-policy.example.pbtxt): example deny-by-default write policy for `gohome-act`
- [docs/ops/oauth.md](docs/ops/oauth.md): OAuth token rotation and CLI sign-in
- [nodes/applehome/README.md](nodes/applehome/README.md): macOS Apple Home node build, signing, and deployment
- [PHILOSOPHY.md](PHILOSOPHY.md): original design notes

## Acknowledgements

Many GoHome plugins build on protocol research and API documentation published by the Home Assistant integration authors.

## License

AGPL-3.0

---

[For AI agents](https://jjpcodes.com/agents/gohome/)
