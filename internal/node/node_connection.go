// Package node finds the gohome nodes and the one that runs a plugin, for gohome-cli and gohome-act.
package node

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joshp123/gohome/internal/config"
	registryv1 "github.com/joshp123/gohome/proto/gen/registry/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// A node that does not answer in this time counts as down, so that it does not use up the time of the others.
const connectTimeout = 5 * time.Second

// Node is one gohome that answered.
type Node struct {
	Address string
	Conn    *grpc.ClientConn
	Plugins []*registryv1.PluginSummary
}

func Connect(address string) (*Node, error) {
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	reply, err := registryv1.NewRegistryClient(conn).ListPlugins(ctx, &registryv1.ListPluginsRequest{})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	return &Node{Address: address, Conn: conn, Plugins: reply.GetPlugins()}, nil
}

// ConnectToPlugin connects to the first node that runs the plugin.
func ConnectToPlugin(addresses []string, pluginID string) (*Node, error) {
	failures := []error{fmt.Errorf("no node that answers runs plugin %q (tried %s)", pluginID, strings.Join(addresses, ", "))}
	for _, address := range addresses {
		node, err := Connect(address)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if node.plugin(pluginID) != nil {
			return node, nil
		}
		_ = node.Conn.Close()
	}
	return nil, errors.Join(failures...)
}

// PluginError says why a plugin that the node runs cannot answer: its configuration was refused at start.
func (n *Node) PluginError(pluginID string) error {
	if plugin := n.plugin(pluginID); plugin.GetStatus() == "ERROR" {
		return fmt.Errorf("plugin %q on %s did not start: %s", pluginID, n.Address, plugin.GetHealthMessage())
	}
	return nil
}

func (n *Node) plugin(id string) *registryv1.PluginSummary {
	for _, plugin := range n.Plugins {
		if strings.EqualFold(plugin.GetPluginId(), id) {
			return plugin
		}
	}
	return nil
}

// Addresses gives the nodes to try: the --addrs flag, else GOHOME_GRPC_ADDRS or GOHOME_GRPC_ADDR, else this machine's
// own gohome config, else the host called gohome.
func Addresses(flagValue string) []string {
	for _, list := range []string{flagValue, os.Getenv("GOHOME_GRPC_ADDRS"), os.Getenv("GOHOME_GRPC_ADDR")} {
		var addresses []string
		for _, address := range strings.Split(list, ",") {
			if address = strings.TrimSpace(address); address != "" {
				addresses = append(addresses, address)
			}
		}
		if len(addresses) > 0 {
			return addresses
		}
	}
	if grpcAddress, _ := localConfigAddresses(); grpcAddress != "" {
		return []string{grpcAddress}
	}
	return []string{"gohome:9000"}
}

// HTTPPort is the node's HTTP port, for its pictures and metrics: what this machine's config says when that config is
// the node's own, else the default.
func HTTPPort(grpcAddress string) string {
	localGRPC, localHTTP := localConfigAddresses()
	if _, port, found := strings.Cut(localHTTP, ":"); found && localGRPC == grpcAddress {
		return port
	}
	return "8080"
}

func localConfigAddresses() (grpcAddress, httpAddress string) {
	paths := []string{config.DefaultPath}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".config", "gohome", "config.pbtxt"))
	}
	for _, path := range paths {
		if cfg, err := config.Load(path); err == nil && cfg.GetCore().GetGrpcAddr() != "" {
			return cfg.Core.GrpcAddr, cfg.Core.HttpAddr
		}
	}
	return "", ""
}
