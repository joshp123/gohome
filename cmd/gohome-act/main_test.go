package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joshp123/gohome/internal/render"
	tadov1 "github.com/joshp123/gohome/proto/gen/plugins/tado/v1"
	registryv1 "github.com/joshp123/gohome/proto/gen/registry/v1"
	"google.golang.org/grpc"
)

type fakeTado struct {
	tadov1.UnimplementedTadoServiceServer
	registryv1.UnimplementedRegistryServer
	set []float64
}

func (f *fakeTado) ListPlugins(context.Context, *registryv1.ListPluginsRequest) (*registryv1.ListPluginsResponse, error) {
	return &registryv1.ListPluginsResponse{Plugins: []*registryv1.PluginSummary{{PluginId: "tado"}}}, nil
}

func (f *fakeTado) ListZones(context.Context, *tadov1.ListZonesRequest) (*tadov1.ListZonesResponse, error) {
	return &tadov1.ListZonesResponse{Zones: []*tadov1.Zone{{Id: "1", Name: "Living Room"}}}, nil
}

func (f *fakeTado) SetTemperature(_ context.Context, req *tadov1.SetTemperatureRequest) (*tadov1.SetTemperatureResponse, error) {
	f.set = append(f.set, req.GetTemperatureCelsius())
	return &tadov1.SetTemperatureResponse{}, nil
}

// Every command here goes to a fake node on this machine.
func TestWritesReachTheDeviceOnlyThroughThePolicy(t *testing.T) {
	fake := &fakeTado{}
	server := grpc.NewServer()
	tadov1.RegisterTadoServiceServer(server, fake)
	registryv1.RegisterRegistryServer(server, fake)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	dir := t.TempDir()
	auditLog := filepath.Join(dir, "audit.jsonl")
	policy := filepath.Join(dir, "policy.pbtxt")
	rules := `rate_limit_state_path: "` + filepath.Join(dir, "rate.json") + `"
rules { plugin_id: "tado" action: "set_temperature" allowed_targets: "*" tier: ACTION_TIER_BOUNDED_REVERSIBLE
  numeric_bounds { min_value: 16 max_value: 24 } rate_limit { max_calls: 2 window_seconds: 600 } }`
	if err := os.WriteFile(policy, []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	act := func(args ...string) int {
		return run(append([]string{"--addrs", listener.Addr().String(), "--policy", policy}, args...))
	}
	logged := []string{"--audit-log", auditLog, "--reason", "cold"}

	for name, refused := range map[string][]string{
		"a trailing --dry-run":  append(logged, "tado", "set", "living_room", "21", "--dry-run"),
		"a temperature of NaN":  append(logged, "tado", "set", "living_room", "NaN"),
		"30 degrees":            append(logged, "tado", "set", "living_room", "30"),
		"an extra argument":     append(logged, "tado", "set", "living", "room", "21"),
		"a write without a log": {"tado", "set", "living_room", "21"},
	} {
		if code := act(refused...); code == render.ExitOK || len(fake.set) != 0 {
			t.Fatalf("%s: exit %d, device got %v", name, code, fake.set)
		}
	}
	// The write without a log counted against the limit of two.
	if code := act(append(logged, "tado", "set", "Living Room", "21")...); code != render.ExitOK || len(fake.set) != 1 {
		t.Fatalf("allowed write: exit %d, device got %v", code, fake.set)
	}
	// Another spelling of the same room is not a new allowance.
	if code := act(append(logged, "tado", "set", "living-room", "22")...); code != render.ExitPolicyDenied || len(fake.set) != 1 {
		t.Fatalf("over the limit: exit %d, device got %v", code, fake.set)
	}
	log, err := os.ReadFile(auditLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"outcome":"executed"`, `"outcome":"rate_limited"`, `"outcome":"policy_denied"`, `"reason":"cold"`} {
		if !strings.Contains(string(log), want) {
			t.Errorf("audit log lacks %s:\n%s", want, log)
		}
	}
}
