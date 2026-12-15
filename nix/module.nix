{ config, lib, pkgs, ... }:

with lib;

let
  cfg = config.services.gohome;

  enabledPlugins = builtins.attrNames (filterAttrs (_: v: v != null) cfg.plugins);

  # Tado, Daikin and Weheat keep their rotating OAuth tokens in the blob store.
  usesOAuthBlob = cfg.plugins.tado != null || cfg.plugins.daikin != null || cfg.plugins.weheat != null;
  pluginTags = map (name: "gohome_plugin_${name}") enabledPlugins;

  gohomePkg = pkgs.callPackage ./package.nix {
    version = cfg.packageVersion;
    buildTags = pluginTags;
    buildCommit =
      if config.system.configurationRevision == null
      then "unknown"
      else config.system.configurationRevision;
  };

  escapeTextproto = value:
    replaceStrings [ "\\" "\"" "\n" "\r" "\t" ] [ "\\\\" "\\\"" "\\n" "\\r" "\\t" ] (toString value);

  textprotoString = value: "\"${escapeTextproto value}\"";
  textprotoMapString = field: attrs:
    lib.concatStringsSep "\n" (lib.mapAttrsToList (k: v: ''
      ${field} {
        key: ${textprotoString k}
        value: ${textprotoString v}
      }
    '') attrs);

  textprotoMapUIntString = field: attrs:
    lib.concatStringsSep "\n" (lib.mapAttrsToList (k: v: ''
      ${field} {
        key: ${k}
        value: ${textprotoString v}
      }
    '') attrs);

  textprotoProfile = field: profile: let
    lines = []
      ++ lib.optional (profile.fanPower != null) "      fan_power: ${toString profile.fanPower}"
      ++ lib.optional (profile.mopMode != null) "      mop_mode: ${toString profile.mopMode}"
      ++ lib.optional (profile.mopIntensity != null) "      mop_intensity: ${toString profile.mopIntensity}"
      ++ lib.optional (profile.repeat != null) "      repeat: ${toString profile.repeat}"
      ++ lib.optional (profile.cleanOrderMode != null) "      clean_order_mode: ${toString profile.cleanOrderMode}";
  in lib.optionalString (lines != []) ''
      ${field} {
${lib.concatStringsSep "\n" lines}
      }
  '';

  p1TariffLine = field: value:
    if value == null
    then ""
    else "      ${field}: ${toString value}\n";

  configText = ''
    schema_version: 1
    core {
      grpc_addr: ${textprotoString "${cfg.listenAddress}:${toString cfg.grpcPort}"}
      http_addr: ${textprotoString "${cfg.listenAddress}:${toString cfg.httpPort}"}
    }
    oauth {
      blob_endpoint: ${textprotoString cfg.oauth.blobEndpoint}
      blob_bucket: ${textprotoString cfg.oauth.blobBucket}
      blob_prefix: ${textprotoString cfg.oauth.blobPrefix}
      blob_access_key_file: ${textprotoString cfg.oauth.blobAccessKeyFile}
      blob_secret_key_file: ${textprotoString cfg.oauth.blobSecretKeyFile}
      refresh_enabled: ${if cfg.oauth.refreshEnabled then "true" else "false"}
      refresh_interval_seconds: ${toString cfg.oauth.refreshIntervalSeconds}
  '' + optionalString (cfg.oauth.blobRegion != null) ''
      blob_region: ${textprotoString cfg.oauth.blobRegion}
  '' + ''
    }
  '' + optionalString (cfg.plugins.tado != null) (''
    tado {
      bootstrap_file: ${textprotoString cfg.plugins.tado.bootstrapFile}
  '' + optionalString (cfg.plugins.tado.homeId != null) ''
      home_id: ${toString cfg.plugins.tado.homeId}
  '' + ''
    }
  '') + optionalString (cfg.plugins.daikin != null) ''
    daikin {
      bootstrap_file: ${textprotoString cfg.plugins.daikin.bootstrapFile}
    }
  '' + optionalString (cfg.plugins.growatt != null) (''
    growatt {
      token_file: ${textprotoString cfg.plugins.growatt.tokenFile}
      region: ${textprotoString (if cfg.plugins.growatt.region == null then "other_regions" else cfg.plugins.growatt.region)}
  '' + optionalString (cfg.plugins.growatt.plantId != null) ''
      plant_id: ${toString cfg.plugins.growatt.plantId}
  '' + ''
    }
  '') + optionalString (cfg.plugins.roborock != null) (''
    roborock {
      bootstrap_file: ${textprotoString cfg.plugins.roborock.bootstrapFile}
      cloud_fallback: ${if cfg.plugins.roborock.cloudFallback then "true" else "false"}
  '' + optionalString (cfg.plugins.roborock.deviceIpOverrides != {}) ''
${textprotoMapString "device_ip_overrides" cfg.plugins.roborock.deviceIpOverrides}
  '' + optionalString (cfg.plugins.roborock.segmentNames != {}) ''
${textprotoMapUIntString "segment_names" cfg.plugins.roborock.segmentNames}
  '' + optionalString (cfg.plugins.roborock.defaultProfile != null) ''
${textprotoProfile "default_profile" cfg.plugins.roborock.defaultProfile}
  '' + ''
    }
  '') + optionalString (cfg.plugins.p1_homewizard != null) ''
    p1_homewizard {
      base_url: ${textprotoString cfg.plugins.p1_homewizard.baseUrl}
${p1TariffLine "tariff_import_t1_eur_per_kwh" cfg.plugins.p1_homewizard.tariffImportT1EurPerKwh}
${p1TariffLine "tariff_import_t2_eur_per_kwh" cfg.plugins.p1_homewizard.tariffImportT2EurPerKwh}
${p1TariffLine "tariff_export_t1_eur_per_kwh" cfg.plugins.p1_homewizard.tariffExportT1EurPerKwh}
${p1TariffLine "tariff_export_t2_eur_per_kwh" cfg.plugins.p1_homewizard.tariffExportT2EurPerKwh}
    }
  '' + optionalString (cfg.plugins.airgradient != null) ''
    airgradient {
      base_url: ${textprotoString cfg.plugins.airgradient.baseUrl}
    }
  '' + optionalString (cfg.plugins.sonos != null) ''
    sonos {
      base_url: ${textprotoString cfg.plugins.sonos.baseUrl}
    }
  '' + optionalString (cfg.plugins.weheat != null) (''
    weheat {
  '' + optionalString (cfg.plugins.weheat.baseUrl != null) ''
      base_url: ${textprotoString cfg.plugins.weheat.baseUrl}
  '' + ''
    }
  '') + optionalString (cfg.plugins.shelly != null) ''
    shelly {
${lib.concatMapStringsSep "\n" (cover: ''
      covers {
        device_id: ${textprotoString cover.deviceId}
        address: ${textprotoString cover.address}
        name: ${textprotoString cover.name}
      }'') (lib.sortOn (cover: cover.name)
        (lib.mapAttrsToList (deviceId: cover: cover // { inherit deviceId; }) cfg.plugins.shelly.covers))}
    }
  '' + optionalString (cfg.plugins.hikvision != null) ''
    hikvision {
      base_url: ${textprotoString cfg.plugins.hikvision.baseUrl}
      credentials_file: ${textprotoString cfg.plugins.hikvision.credentialsFile}
      ${optionalString cfg.plugins.hikvision.alarmLogPolling.enable
        "alarm_poll_seconds: ${toString cfg.plugins.hikvision.alarmLogPolling.intervalSeconds}"}
    }
  '' + optionalString (cfg.plugins.casambi != null) ''
    casambi {
      bridge_address: ${textprotoString cfg.plugins.casambi.bridgeAddress}
    }
  '' + optionalString (cfg.plugins.brother != null) ''
    brother {
      base_url: ${textprotoString cfg.plugins.brother.baseUrl}
    }
  '' + optionalString (cfg.plugins.unifi != null) (''
    unifi {
      base_url: ${textprotoString cfg.plugins.unifi.baseUrl}
      site: ${textprotoString cfg.plugins.unifi.site}
      insecure_skip_verify: ${if cfg.plugins.unifi.insecureSkipVerify then "true" else "false"}
  '' + optionalString (cfg.plugins.unifi.apiKeyFile != null) ''
      api_key_file: ${textprotoString cfg.plugins.unifi.apiKeyFile}
  '' + optionalString (cfg.plugins.unifi.credentialsFile != null) ''
      credentials_file: ${textprotoString cfg.plugins.unifi.credentialsFile}
  '' + optionalString (cfg.plugins.unifi.tlsCertSha256 != null) ''
      tls_cert_sha256: ${textprotoString cfg.plugins.unifi.tlsCertSha256}
  '' + ''
    }
  '') + optionalString (cfg.plugins.lgtv != null) (''
    lgtv {
      host: ${textprotoString cfg.plugins.lgtv.host}
      port: ${toString cfg.plugins.lgtv.port}
      user: ${textprotoString cfg.plugins.lgtv.user}
      ssh_key_file: ${textprotoString cfg.plugins.lgtv.sshKeyFile}
  '' + optionalString (cfg.plugins.lgtv.hostKey != null) ''
      host_key: ${textprotoString cfg.plugins.lgtv.hostKey}
  '' + optionalString (cfg.plugins.lgtv.name != null) ''
      name: ${textprotoString cfg.plugins.lgtv.name}
  '' + ''
    }
  '') + optionalString (cfg.plugins.internet != null) (''
    internet {
  '' + optionalString (cfg.plugins.internet.gatewayAddress != null) ''
      gateway_address: ${textprotoString cfg.plugins.internet.gatewayAddress}
  '' + lib.concatMapStringsSep "" (t: ''
      external_targets {
        name: ${textprotoString t.name}
        address: ${textprotoString t.address}
      }
  '') cfg.plugins.internet.externalTargets + ''
      icmp_interval_seconds: ${toString cfg.plugins.internet.icmpIntervalSeconds}
      icmp_timeout_milliseconds: ${toString cfg.plugins.internet.icmpTimeoutMilliseconds}
  '' + optionalString (cfg.plugins.internet.dnsResolver != null) ''
      dns_resolver: ${textprotoString cfg.plugins.internet.dnsResolver}
  '' + lib.concatMapStringsSep "" (d: ''
      dns_probe_domains: ${textprotoString d}
  '') cfg.plugins.internet.dnsProbeDomains + ''
      dns_interval_seconds: ${toString cfg.plugins.internet.dnsIntervalSeconds}
      https_url: ${textprotoString cfg.plugins.internet.httpsUrl}
      https_target_name: ${textprotoString cfg.plugins.internet.httpsTargetName}
      https_interval_seconds: ${toString cfg.plugins.internet.httpsIntervalSeconds}
      outage_threshold_seconds: ${toString cfg.plugins.internet.outageThresholdSeconds}
      state_file: ${textprotoString cfg.plugins.internet.stateFile}
    }
  '');

in
{
  imports = [
    ./nginx.nix
    ./grafana.nix
    ./victoriametrics.nix
    ./tailscale.nix
  ];

  options.services.gohome = {
    enable = mkEnableOption "GoHome";

    packageVersion = mkOption {
      type = types.str;
      default = "0.1.0";
      description = "GoHome package version";
    };

    listenAddress = mkOption {
      type = types.str;
      default = "0.0.0.0";
      description = "Listen address for gRPC and HTTP";
    };

    grpcPort = mkOption {
      type = types.port;
      default = 9000;
      description = "gRPC port";
    };

    httpPort = mkOption {
      type = types.port;
      default = 8080;
      description = "HTTP port (health, metrics and the plugins' HTTP routes)";
    };

    monitoring.enable = mkOption {
      type = types.bool;
      default = true;
      description = ''
        Run VictoriaMetrics, Grafana and the nginx in front of them on this machine. Turn
        it off where another gohome's VictoriaMetrics scrapes this one.
      '';
    };

    remotePlugins = mkOption {
      type = types.attrsOf types.str;
      default = { };
      example = { shelly = "192.0.2.5:9001"; };
      description = ''
        Plugins that run in another gohome, mapped to that gohome's HTTP address
        (host:port). VictoriaMetrics here scrapes their metrics from it with the labels
        they would have here.
      '';
    };

    grafanaEnvFile = mkOption {
      type = types.nullOr types.path;
      default = null;
      description = "Optional EnvironmentFile for Grafana overrides (e.g., GF_SERVER_DOMAIN/GF_SERVER_ROOT_URL) to avoid committing tailnet URLs.";
    };

    oauth = {
      blobEndpoint = mkOption {
        type = types.nullOr types.str;
        default = null;
        description = "S3-compatible endpoint for OAuth state blob mirror (e.g., Hetzner Object Storage endpoint)";
      };

      blobBucket = mkOption {
        type = types.nullOr types.str;
        default = null;
        description = "Bucket name for OAuth state blob mirror";
      };

      blobPrefix = mkOption {
        type = types.str;
        default = "gohome/oauth";
        description = "Prefix for OAuth state objects in blob storage";
      };

      blobAccessKeyFile = mkOption {
        type = types.nullOr types.path;
        default = null;
        description = "Path to blob access key (read-only secret)";
      };

      blobSecretKeyFile = mkOption {
        type = types.nullOr types.path;
        default = null;
        description = "Path to blob secret key (read-only secret)";
      };

      blobRegion = mkOption {
        type = types.nullOr types.str;
        default = null;
        description = "Optional blob region";
      };

      refreshEnabled = mkOption {
        type = types.bool;
        default = true;
        description = "Enable OAuth background refresh loop.";
      };

      refreshIntervalSeconds = mkOption {
        type = types.int;
        default = 600;
        description = "OAuth refresh interval (seconds).";
      };
    };

    plugins.tado = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          bootstrapFile = mkOption {
            type = types.path;
            description = "Path to bootstrap Tado OAuth credentials (read-only secret)";
          };

          homeId = mkOption {
            type = types.nullOr types.int;
            default = null;
            description = "Optional homeId override (if /me contains multiple homes)";
          };
        };
      });
      default = null;
      description = "Tado plugin config (presence enables the plugin)";
    };

    plugins.daikin = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          bootstrapFile = mkOption {
            type = types.path;
            description = "Path to bootstrap Daikin Onecta OAuth credentials (read-only secret)";
          };
        };
      });
      default = null;
      description = "Daikin Onecta plugin config (presence enables the plugin)";
    };

    plugins.growatt = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          tokenFile = mkOption {
            type = types.path;
            description = "Path to Growatt API token (read-only secret)";
          };

          region = mkOption {
            type = types.nullOr types.str;
            default = null;
            description = "Growatt API region (other_regions, north_america, australia_new_zealand, china)";
          };

          plantId = mkOption {
            type = types.nullOr types.int;
            default = null;
            description = "Optional Growatt plant_id (required if multiple plants)";
          };
        };
      });
      default = null;
      description = "Growatt plugin config (presence enables the plugin)";
    };

    plugins.roborock = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          bootstrapFile = mkOption {
            type = types.path;
            description = "Path to Roborock bootstrap JSON (read-only secret)";
          };

          cloudFallback = mkOption {
            type = types.bool;
            default = false;
            description = "Allow cloud fallback when local device is unreachable";
          };

          deviceIpOverrides = mkOption {
            type = types.attrsOf types.str;
            default = { };
            description = "Optional map of device_id -> LAN IP for local TCP without UDP broadcast";
          };

          segmentNames = mkOption {
            type = types.attrsOf types.str;
            default = { };
            description = "Optional map of segment_id -> human room name (numeric keys, e.g., \"18\" = \"kitchen\")";
          };

          defaultProfile = mkOption {
            type = types.nullOr (types.submodule {
              options = {
                fanPower = mkOption {
                  type = types.nullOr types.int;
                  default = null;
                  description = "Optional default fan power (numeric code) for smart plan reuse.";
                };
                mopMode = mkOption {
                  type = types.nullOr types.int;
                  default = null;
                  description = "Optional default mop mode (numeric code) for smart plan reuse.";
                };
                mopIntensity = mkOption {
                  type = types.nullOr types.int;
                  default = null;
                  description = "Optional default mop intensity (numeric code) for smart plan reuse.";
                };
                repeat = mkOption {
                  type = types.nullOr types.int;
                  default = null;
                  description = "Optional default repeat count for smart plan reuse.";
                };
                cleanOrderMode = mkOption {
                  type = types.nullOr types.int;
                  default = null;
                  description = "Optional clean order mode (numeric code) for smart plan reuse.";
                };
              };
            });
            default = null;
            description = "Optional default clean profile (fan/mop/repeat) used when no overrides are provided.";
          };
        };
      });
      default = null;
      description = "Roborock plugin config (presence enables the plugin)";
    };

    plugins.p1_homewizard = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          baseUrl = mkOption {
            type = types.str;
            example = "http://192.0.2.48";
            description = "P1 Homewizard base URL";
          };

          tariffImportT1EurPerKwh = mkOption {
            type = types.nullOr types.float;
            default = null;
            description = "Import tariff T1 in EUR per kWh";
          };

          tariffImportT2EurPerKwh = mkOption {
            type = types.nullOr types.float;
            default = null;
            description = "Import tariff T2 in EUR per kWh";
          };

          tariffExportT1EurPerKwh = mkOption {
            type = types.nullOr types.float;
            default = null;
            description = "Export tariff T1 in EUR per kWh";
          };

          tariffExportT2EurPerKwh = mkOption {
            type = types.nullOr types.float;
            default = null;
            description = "Export tariff T2 in EUR per kWh";
          };
        };
      });
      default = null;
      description = "P1 Homewizard plugin config (presence enables the plugin)";
    };

    plugins.airgradient = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          baseUrl = mkOption {
            type = types.str;
            example = "http://192.0.2.43";
            description = "AirGradient base URL";
          };
        };
      });
      default = null;
      description = "AirGradient plugin config (presence enables the plugin)";
    };

    plugins.sonos = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          baseUrl = mkOption {
            type = types.str;
            example = "http://192.0.2.10:1400";
            description = "Any Sonos player's UPnP address; the player names the rest of the system";
          };
        };
      });
      default = null;
      description = "Sonos plugin config, read-only (presence enables the plugin)";
    };

    plugins.weheat = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          baseUrl = mkOption {
            type = types.nullOr types.str;
            default = null;
            description = "Weheat API base URL (default https://api.weheat.nl)";
          };
        };
      });
      default = null;
      description = "Weheat plugin config (presence enables the plugin)";
    };

    plugins.shelly = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          covers = mkOption {
            type = types.attrsOf (types.submodule {
              options = {
                address = mkOption {
                  type = types.str;
                  description = "Relay host or IP on the home network, e.g. 192.0.2.30";
                };
                name = mkOption {
                  type = types.str;
                  description = "Human name for the shutter, used in the API, metrics and dashboards";
                };
              };
            });
            description = "Roller shutters keyed by the relay's device ID (e.g. Shelly2PMG3-AAAAAAAAAAAA)";
          };
        };
      });
      default = null;
      description = "Shelly shutter relays, read-only (presence enables the plugin)";
    };

    plugins.hikvision = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          baseUrl = mkOption {
            type = types.str;
            example = "http://192.0.2.20";
            description = "Camera origin, including the HTTP port when it is not 80";
          };

          credentialsFile = mkOption {
            type = types.path;
            description = "Path to a file holding one line, username:password, for the camera (read-only secret)";
          };

          alarmLogPolling = {
            enable = mkEnableOption "reading the camera's alarm log every intervalSeconds, for WatchAlarms and the alarm metrics. Off, gohome reads the log only on request (ListAlarms) and WatchAlarms answers FAILED_PRECONDITION";

            intervalSeconds = mkOption {
              type = types.ints.positive;
              default = 5;
              description = "Seconds between reads of the camera's alarm log, start to start, when alarmLogPolling.enable is set. A new alarm reaches gohome's watchers up to this long after the camera makes it readable in its log, plus the read itself (typically under 0.2 s); how long the camera takes to log an alarm is its own and comes on top. Each read is one log search on the camera.";
            };
          };
        };
      });
      default = null;
      description = "Hikvision camera plugin config, read-only (presence enables the plugin)";
    };

    plugins.casambi = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          bridgeAddress = mkOption {
            type = types.str;
            example = "bridge.example.ts.net:50061";
            description = "host:port of the light bridge's read-only gRPC API";
          };
        };
      });
      default = null;
      description = "Casambi lights via the light bridge, read-only (presence enables the plugin)";
    };

    plugins.brother = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          baseUrl = mkOption {
            type = types.str;
            example = "http://192.0.2.50";
            description = "Brother printer HTTP origin serving /etc/mnt_info.csv";
          };
        };
      });
      default = null;
      description = "Brother network printer telemetry, read-only (presence enables the plugin)";
    };

    plugins.unifi = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          baseUrl = mkOption {
            type = types.str;
            example = "https://192.0.2.1";
            description = "UniFi OS / Network controller origin";
          };
          apiKeyFile = mkOption {
            type = types.nullOr types.path;
            default = null;
            description = "Optional path to a read-only file holding a UniFi Network API key";
          };
          credentialsFile = mkOption {
            type = types.nullOr types.path;
            default = null;
            description = "Optional path to a one-line username:password file for local-only Viewer session auth (preferred)";
          };
          site = mkOption {
            type = types.str;
            default = "default";
            description = "UniFi site name";
          };
          insecureSkipVerify = mkOption {
            type = types.bool;
            default = false;
            description = "Skip TLS verification when tlsCertSha256 is unset";
          };
          tlsCertSha256 = mkOption {
            type = types.nullOr types.str;
            default = null;
            description = "Optional lowercase hex SHA-256 fingerprint of the controller leaf TLS certificate";
          };
        };
      });
      default = null;
      description = "UniFi network controller telemetry, read-only (presence enables the plugin)";
    };

    plugins.internet = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          gatewayAddress = mkOption {
            type = types.nullOr types.str;
            default = null;
            example = "192.0.2.1";
            description = "Local gateway IPv4 address probed to separate LAN stalls from WAN outages";
          };
          externalTargets = mkOption {
            type = types.listOf (types.submodule {
              options = {
                name = mkOption { type = types.str; };
                address = mkOption { type = types.str; };
              };
            });
            default = [ ];
            description = "External IPv4 targets probed concurrently (empty uses Cloudflare, Google, Quad9)";
          };
          icmpIntervalSeconds = mkOption {
            type = types.ints.positive;
            default = 2;
            description = "Seconds between concurrent ICMP probe rounds";
          };
          icmpTimeoutMilliseconds = mkOption {
            type = types.ints.positive;
            default = 1500;
            description = "Per-target ICMP echo timeout in milliseconds";
          };
          dnsResolver = mkOption {
            type = types.nullOr types.str;
            default = null;
            description = "Local DNS resolver IPv4 address (defaults to gatewayAddress)";
          };
          dnsProbeDomains = mkOption {
            type = types.listOf types.str;
            default = [ ];
            description = "Benign public domains rotated for synthetic DNS checks";
          };
          dnsIntervalSeconds = mkOption {
            type = types.ints.positive;
            default = 30;
            description = "Seconds between synthetic DNS checks";
          };
          httpsUrl = mkOption {
            type = types.str;
            default = "https://1.1.1.1/cdn-cgi/trace";
            description = "Lightweight HTTPS probe URL";
          };
          httpsTargetName = mkOption {
            type = types.str;
            default = "cloudflare";
            description = "Target label for the HTTPS probe";
          };
          httpsIntervalSeconds = mkOption {
            type = types.ints.positive;
            default = 30;
            description = "Seconds between lightweight HTTPS checks";
          };
          outageThresholdSeconds = mkOption {
            type = types.ints.positive;
            default = 10;
            description = "Consecutive seconds all external targets must fail before recording an outage";
          };
          stateFile = mkOption {
            type = types.str;
            default = "/var/lib/gohome/internet-outages.json";
            description = "Path to persist confirmed outage counts and recent outage records";
          };
        };
      });
      default = null;
      description = "Vendor-agnostic active internet and gateway prober (ICMP, DNS, HTTPS, outages)";
    };

    plugins.lgtv = mkOption {
      type = types.nullOr (types.submodule {
        options = {
          host = mkOption {
            type = types.str;
            example = "192.0.2.80";
            description = "Rooted LG webOS TV hostname or LAN IP address";
          };
          port = mkOption {
            type = types.port;
            default = 22;
            description = "SSH port on the TV";
          };
          user = mkOption {
            type = types.str;
            default = "root";
            description = "SSH username on the TV";
          };
          sshKeyFile = mkOption {
            type = types.path;
            description = "Path to a read-only SSH private key file accepted by the TV";
          };
          hostKey = mkOption {
            type = types.nullOr types.str;
            default = null;
            example = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExamplePinnedHostKey";
            description = "Optional pinned SSH host public key in authorized_keys format";
          };
          name = mkOption {
            type = types.nullOr types.str;
            default = null;
            example = "living-room-tv";
            description = "Optional human-friendly device name for metrics and RPC output";
          };
        };
      });
      default = null;
      description = "Rooted LG webOS TV telemetry over local SSH, read-only (presence enables the plugin)";
    };
  };

  config = mkIf cfg.enable {
    assertions = [
      {
        assertion = !usesOAuthBlob || (cfg.oauth.blobEndpoint != null && cfg.oauth.blobBucket != null
          && cfg.oauth.blobAccessKeyFile != null && cfg.oauth.blobSecretKeyFile != null);
        message = "services.gohome.oauth.blob{Endpoint,Bucket,AccessKeyFile,SecretKeyFile} are required for tado, daikin and weheat";
      }
      # Two copies of a plugin would write the same series into VictoriaMetrics.
      {
        assertion = intersectLists enabledPlugins (attrNames cfg.remotePlugins) == [ ];
        message = "services.gohome.remotePlugins lists plugins that also run here: ${concatStringsSep ", " (intersectLists enabledPlugins (attrNames cfg.remotePlugins))}";
      }
      {
        assertion = cfg.plugins.tado == null || cfg.plugins.tado.bootstrapFile != null;
        message = "services.gohome.plugins.tado.bootstrapFile is required when tado is enabled";
      }
      {
        assertion = cfg.plugins.daikin == null || cfg.plugins.daikin.bootstrapFile != null;
        message = "services.gohome.plugins.daikin.bootstrapFile is required when daikin is enabled";
      }
      {
        assertion = cfg.plugins.growatt == null || cfg.plugins.growatt.tokenFile != null;
        message = "services.gohome.plugins.growatt.tokenFile is required when growatt is enabled";
      }
      {
        assertion = cfg.plugins.shelly == null || cfg.plugins.shelly.covers != { };
        message = "services.gohome.plugins.shelly.covers must list at least one cover";
      }
      {
        assertion = cfg.plugins.roborock == null || cfg.plugins.roborock.bootstrapFile != null;
        message = "services.gohome.plugins.roborock.bootstrapFile is required when roborock is enabled";
      }
      {
        assertion = cfg.plugins.unifi == null || cfg.plugins.unifi.apiKeyFile != null || cfg.plugins.unifi.credentialsFile != null;
        message = "services.gohome.plugins.unifi requires either credentialsFile or apiKeyFile";
      }
    ];

    users.users.gohome = {
      isSystemUser = true;
      group = "gohome";
    };

    users.groups.gohome = { };

    systemd.services.gohome = let
      secretChecks =
        lib.optionals usesOAuthBlob [
          "${pkgs.coreutils}/bin/test -r ${cfg.oauth.blobAccessKeyFile}"
          "${pkgs.coreutils}/bin/test -r ${cfg.oauth.blobSecretKeyFile}"
        ]
        ++ lib.optional (cfg.plugins.tado != null) "${pkgs.coreutils}/bin/test -r ${cfg.plugins.tado.bootstrapFile}"
        ++ lib.optional (cfg.plugins.daikin != null) "${pkgs.coreutils}/bin/test -r ${cfg.plugins.daikin.bootstrapFile}"
        ++ lib.optional (cfg.plugins.growatt != null) "${pkgs.coreutils}/bin/test -r ${cfg.plugins.growatt.tokenFile}"
        ++ lib.optional (cfg.plugins.roborock != null) "${pkgs.coreutils}/bin/test -r ${cfg.plugins.roborock.bootstrapFile}"
        ++ lib.optional (cfg.plugins.hikvision != null) "${pkgs.coreutils}/bin/test -r ${cfg.plugins.hikvision.credentialsFile}"
        ++ lib.optional (cfg.plugins.unifi != null && cfg.plugins.unifi.apiKeyFile != null) "${pkgs.coreutils}/bin/test -r ${cfg.plugins.unifi.apiKeyFile}"
        ++ lib.optional (cfg.plugins.unifi != null && cfg.plugins.unifi.credentialsFile != null) "${pkgs.coreutils}/bin/test -r ${cfg.plugins.unifi.credentialsFile}"
        ++ lib.optional (cfg.plugins.lgtv != null) "${pkgs.coreutils}/bin/test -r ${cfg.plugins.lgtv.sshKeyFile}"
        ;
    in {
      description = "GoHome";
      wantedBy = [ "multi-user.target" ];
      after = [ "network.target" ];
      # gohome reads its config only at start, so a config change must restart it.
      restartTriggers = [ config.environment.etc."gohome/config.pbtxt".source ];
      # The camera plugin decodes pictures from the camera's recording with ffmpeg.
      path = lib.optional (cfg.plugins.hikvision != null) pkgs.ffmpeg-headless;

      serviceConfig = {
        User = "gohome";
        Group = "gohome";
        ExecStart = "${gohomePkg}/bin/gohome";
        Restart = "on-failure";
        ExecStartPre = secretChecks;
        RequiresMountsFor = [ "/run/agenix" ];
      };
    };

    environment.etc."gohome/config.pbtxt".text = configText;

    systemd.tmpfiles.rules = [
      "d /var/lib/gohome 0755 gohome gohome - -"
    ];

    environment.systemPackages = [
      gohomePkg
    ];
  };
}
