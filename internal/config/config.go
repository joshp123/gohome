package config

import (
	"fmt"
	"os"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/reflect/protoreflect"

	configv1 "github.com/joshp123/gohome/proto/gen/config/v1"
)

const (
	SchemaVersion      = 1
	DefaultPath        = "/etc/gohome/config.pbtxt"
	DefaultGRPCAddr    = "0.0.0.0:9000"
	DefaultHTTPAddr    = "0.0.0.0:8080"
	DefaultOAuthPrefix = "gohome/oauth"
)

// Load parses the textproto config file and applies defaults. Each plugin checks its own section,
// so a bad one shows up as that plugin's ERROR and the others keep reading.
func Load(path string) (*configv1.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	cfg := &configv1.Config{}
	if err = prototext.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	if cfg.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("schema_version must be %d", SchemaVersion)
	}
	applyDefaults(cfg)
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
}

// ConfiguredPluginIDs lists the plugins that have a config section. Each section's field name is the plugin's ID.
func ConfiguredPluginIDs(cfg *configv1.Config) []string {
	var ids []string
	cfg.ProtoReflect().Range(func(field protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		switch field.Name() {
		case "schema_version", "core", "oauth":
		default:
			ids = append(ids, string(field.Name()))
		}
		return true
	})
	return ids
}
