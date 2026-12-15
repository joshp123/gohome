package config

import (
	"fmt"
	"os"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	configv1 "github.com/joshp123/gohome/proto/gen/config/v1"
)

const (
	SchemaVersion                      = 1
	DefaultPath                        = "/etc/gohome/config.pbtxt"
	DefaultGRPCAddr                    = "0.0.0.0:9000"
	DefaultHTTPAddr                    = "0.0.0.0:8080"
	DefaultOAuthPrefix                 = "gohome/oauth"
	DefaultOAuthRefreshIntervalSeconds = 600
)

// Load parses the textproto config file, applies defaults, and validates.
func Load(path string) (*configv1.Config, error) {
	var (
		data []byte
		err  error
	)

	data, err = os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	cfg := &configv1.Config{}
	if err = prototext.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	applyDefaults(cfg)
	if err = Validate(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func applyDefaults(cfg *configv1.Config) {
	if cfg.Core == nil {
		cfg.Core = &configv1.CoreConfig{}
	}
	if cfg.Core.GrpcAddr == "" {
		cfg.Core.GrpcAddr = DefaultGRPCAddr
	}
	if cfg.Core.HttpAddr == "" {
		cfg.Core.HttpAddr = DefaultHTTPAddr
	}

	if cfg.Oauth == nil {
		cfg.Oauth = &configv1.OAuthConfig{}
	}
	if cfg.Oauth.BlobPrefix == "" {
		cfg.Oauth.BlobPrefix = DefaultOAuthPrefix
	}
	if cfg.Oauth.RefreshEnabled == nil {
		cfg.Oauth.RefreshEnabled = proto.Bool(true)
	}
	if cfg.Oauth.RefreshIntervalSeconds == 0 {
		cfg.Oauth.RefreshIntervalSeconds = DefaultOAuthRefreshIntervalSeconds
	}
}

// Validate enforces required invariants beyond proto typing.
func Validate(cfg *configv1.Config) error {
	if cfg == nil {
		return fmt.Errorf("config is required")
	}
	if cfg.SchemaVersion != SchemaVersion {
		return fmt.Errorf("schema_version must be %d", SchemaVersion)
	}

	if cfg.Core == nil {
		return fmt.Errorf("core config is required")
	}
	if cfg.Core.GrpcAddr == "" {
		return fmt.Errorf("core.grpc_addr is required")
	}
	if cfg.Core.HttpAddr == "" {
		return fmt.Errorf("core.http_addr is required")
	}

	// Tado, Daikin and Weheat keep their rotating OAuth tokens in the blob store.
	if cfg.Tado != nil || cfg.Daikin != nil || cfg.Weheat != nil {
		if cfg.Oauth == nil {
			return fmt.Errorf("oauth config is required")
		}
		if cfg.Oauth.BlobEndpoint == "" {
			return fmt.Errorf("oauth.blob_endpoint is required")
		}
		if cfg.Oauth.BlobBucket == "" {
			return fmt.Errorf("oauth.blob_bucket is required")
		}
		if cfg.Oauth.BlobAccessKeyFile == "" {
			return fmt.Errorf("oauth.blob_access_key_file is required")
		}
		if cfg.Oauth.BlobSecretKeyFile == "" {
			return fmt.Errorf("oauth.blob_secret_key_file is required")
		}
	}

	if cfg.Tado != nil && cfg.Tado.BootstrapFile == "" {
		return fmt.Errorf("tado.bootstrap_file is required")
	}
	if cfg.Daikin != nil && cfg.Daikin.BootstrapFile == "" {
		return fmt.Errorf("daikin.bootstrap_file is required")
	}
	if cfg.Growatt != nil && cfg.Growatt.TokenFile == "" {
		return fmt.Errorf("growatt.token_file is required")
	}
	if cfg.Roborock != nil && cfg.Roborock.BootstrapFile == "" {
		return fmt.Errorf("roborock.bootstrap_file is required")
	}
	if cfg.Sonos != nil && cfg.Sonos.BaseUrl == "" {
		return fmt.Errorf("sonos.base_url is required")
	}
	if cfg.Hikvision != nil && cfg.Hikvision.BaseUrl == "" {
		return fmt.Errorf("hikvision.base_url is required")
	}
	if cfg.Hikvision != nil && cfg.Hikvision.CredentialsFile == "" {
		return fmt.Errorf("hikvision.credentials_file is required")
	}
	if cfg.Casambi != nil && cfg.Casambi.BridgeAddress == "" {
		return fmt.Errorf("casambi.bridge_address is required")
	}
	if cfg.Brother != nil && cfg.Brother.BaseUrl == "" {
		return fmt.Errorf("brother.base_url is required")
	}
	if cfg.Unifi != nil && cfg.Unifi.BaseUrl == "" {
		return fmt.Errorf("unifi.base_url is required")
	}
	if cfg.Unifi != nil && cfg.Unifi.ApiKeyFile == "" && cfg.Unifi.CredentialsFile == "" {
		return fmt.Errorf("unifi.credentials_file or unifi.api_key_file is required")
	}
	if cfg.Lgtv != nil && cfg.Lgtv.Host == "" {
		return fmt.Errorf("lgtv.host is required")
	}
	if cfg.Lgtv != nil && cfg.Lgtv.SshKeyFile == "" {
		return fmt.Errorf("lgtv.ssh_key_file is required")
	}
	// weheat uses hardcoded public client credentials; no bootstrap file needed.

	return nil
}

// EnabledPlugins maps enabled plugin IDs based on config presence.
func EnabledPlugins(cfg *configv1.Config) map[string]bool {
	enabled := make(map[string]bool)
	if cfg == nil {
		return enabled
	}
	if cfg.Tado != nil {
		enabled["tado"] = true
	}
	if cfg.Daikin != nil {
		enabled["daikin"] = true
	}
	if cfg.Growatt != nil {
		enabled["growatt"] = true
	}
	if cfg.Roborock != nil {
		enabled["roborock"] = true
	}
	if cfg.P1Homewizard != nil {
		enabled["p1_homewizard"] = true
	}
	if cfg.Airgradient != nil {
		enabled["airgradient"] = true
	}
	if cfg.Weheat != nil {
		enabled["weheat"] = true
	}
	if cfg.Shelly != nil {
		enabled["shelly"] = true
	}
	if cfg.Hikvision != nil {
		enabled["hikvision"] = true
	}
	if cfg.Sonos != nil {
		enabled["sonos"] = true
	}
	if cfg.Casambi != nil {
		enabled["casambi"] = true
	}
	if cfg.Brother != nil {
		enabled["brother"] = true
	}
	if cfg.Unifi != nil {
		enabled["unifi"] = true
	}
	if cfg.Lgtv != nil {
		enabled["lgtv"] = true
	}
	if cfg.Internet != nil {
		enabled["internet"] = true
	}
	return enabled
}

// BootstrapPathForProvider resolves the bootstrap file path from config.
func BootstrapPathForProvider(cfg *configv1.Config, provider string) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("config is required")
	}
	switch provider {
	case "tado":
		if cfg.Tado == nil || cfg.Tado.BootstrapFile == "" {
			return "", fmt.Errorf("tado bootstrap_file is required")
		}
		return cfg.Tado.BootstrapFile, nil
	case "daikin":
		if cfg.Daikin == nil || cfg.Daikin.BootstrapFile == "" {
			return "", fmt.Errorf("daikin bootstrap_file is required")
		}
		return cfg.Daikin.BootstrapFile, nil
	case "roborock":
		if cfg.Roborock == nil || cfg.Roborock.BootstrapFile == "" {
			return "", fmt.Errorf("roborock bootstrap_file is required")
		}
		return cfg.Roborock.BootstrapFile, nil
	case "weheat":
		// weheat uses hardcoded public client credentials; no bootstrap file.
		return "", fmt.Errorf("weheat does not use a bootstrap file")
	default:
		return "", fmt.Errorf("unknown provider %q", provider)
	}
}
