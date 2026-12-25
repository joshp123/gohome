package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/joshp123/gohome/internal/node"
	"github.com/joshp123/gohome/internal/render"
	airgradientv1 "github.com/joshp123/gohome/proto/gen/plugins/airgradient/v1"
	brotherv1 "github.com/joshp123/gohome/proto/gen/plugins/brother/v1"
	casambiv1 "github.com/joshp123/gohome/proto/gen/plugins/casambi/v1"
	daikinv1 "github.com/joshp123/gohome/proto/gen/plugins/daikin/v1"
	growattv1 "github.com/joshp123/gohome/proto/gen/plugins/growatt/v1"
	internetv1 "github.com/joshp123/gohome/proto/gen/plugins/internet/v1"
	lgtvv1 "github.com/joshp123/gohome/proto/gen/plugins/lgtv/v1"
	p1v1 "github.com/joshp123/gohome/proto/gen/plugins/p1_homewizard/v1"
	shellyv1 "github.com/joshp123/gohome/proto/gen/plugins/shelly/v1"
	sonosv1 "github.com/joshp123/gohome/proto/gen/plugins/sonos/v1"
	tadov1 "github.com/joshp123/gohome/proto/gen/plugins/tado/v1"
	unifiv1 "github.com/joshp123/gohome/proto/gen/plugins/unifi/v1"
	weheatv1 "github.com/joshp123/gohome/proto/gen/plugins/weheat/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

// deviceCommand is one plugin's commands. The first read is the default.
type deviceCommand struct {
	name     string
	pluginID string
	reads    []deviceRead
	writes   []string // done by gohome-act; named here to point to it
}

type deviceRead struct {
	name      string
	arguments string // what it takes after its name, for the usage; empty means nothing
	run       runRead
}

type runRead func(ctx context.Context, n *node.Node, out render.Renderer, args []string) error

var deviceCommands = []deviceCommand{
	{name: "p1", pluginID: "p1_homewizard", reads: []deviceRead{
		{"status", "", read(p1v1.NewP1HomewizardServiceClient, p1v1.P1HomewizardServiceClient.GetReading, showP1Reading)},
		{"info", "", read(p1v1.NewP1HomewizardServiceClient, p1v1.P1HomewizardServiceClient.GetInfo, showP1Info)},
	}},
	{name: "weheat", pluginID: "weheat", reads: []deviceRead{
		{"status", "", read(weheatv1.NewWeheatServiceClient, weheatv1.WeheatServiceClient.GetLatestTelemetry, showWeheatTelemetry)},
		{"energy", "", read(weheatv1.NewWeheatServiceClient, weheatv1.WeheatServiceClient.GetEnergySummary, showWeheatEnergy)},
	}},
	{name: "tado", pluginID: "tado", reads: []deviceRead{
		{"zones", "", read(tadov1.NewTadoServiceClient, tadov1.TadoServiceClient.ListZones, showTadoZones)},
	}, writes: []string{"set"}},
	{name: "daikin", pluginID: "daikin", reads: []deviceRead{
		{"status", "[unit_id]", daikinStatus},
		{"list", "", read(daikinv1.NewDaikinServiceClient, daikinv1.DaikinServiceClient.ListUnits, showDaikinUnits)},
	}, writes: []string{"power", "temp"}},
	{name: "growatt", pluginID: "growatt", reads: []deviceRead{
		{"status", "", read(growattv1.NewGrowattServiceClient, growattv1.GrowattServiceClient.GetPlantStatus, showGrowattPlant)},
	}},
	{name: "roborock", pluginID: "roborock", reads: []deviceRead{
		{"status", "[--device id]", roborockStatus},
		{"rooms", "[--device id]", roborockRooms},
		{"map", "[--device id] [--labels names|segments] [--path=false]", roborockMap},
	}, writes: []string{"clean", "dock", "locate"}},
	{name: "airgradient", pluginID: "airgradient", reads: []deviceRead{
		{"current", "", read(airgradientv1.NewAirGradientServiceClient, airgradientv1.AirGradientServiceClient.GetCurrent, showAirQuality)},
		{"snapshot", "", read(airgradientv1.NewAirGradientServiceClient, airgradientv1.AirGradientServiceClient.GetSnapshot, func(out render.Renderer, reply *airgradientv1.GetSnapshotResponse) error {
			return out.WriteLine(reply.GetJson())
		})},
		{"metrics", "", read(airgradientv1.NewAirGradientServiceClient, airgradientv1.AirGradientServiceClient.GetMetrics, func(out render.Renderer, reply *airgradientv1.GetMetricsResponse) error {
			return out.WriteRaw(reply.GetOpenmetrics())
		})},
		{"config", "", read(airgradientv1.NewAirGradientServiceClient, airgradientv1.AirGradientServiceClient.GetConfig, func(out render.Renderer, reply *airgradientv1.GetConfigResponse) error {
			return out.WriteLine(reply.GetJson())
		})},
	}},
	{name: "shelly", pluginID: "shelly", reads: []deviceRead{
		{"list", "", read(shellyv1.NewShellyServiceClient, shellyv1.ShellyServiceClient.ListCovers, showShellyCovers)},
	}},
	{name: "sonos", pluginID: "sonos", reads: []deviceRead{
		{"status", "", read(sonosv1.NewSonosServiceClient, sonosv1.SonosServiceClient.GetPlayback, showSonosPlayback)},
		{"zones", "", read(sonosv1.NewSonosServiceClient, sonosv1.SonosServiceClient.GetZones, showSonosZones)},
	}},
	{name: "casambi", pluginID: "casambi", reads: []deviceRead{
		{"lights", "", read(casambiv1.NewCasambiServiceClient, casambiv1.CasambiServiceClient.ListLights, showCasambiLights)},
		{"scenes", "", read(casambiv1.NewCasambiServiceClient, casambiv1.CasambiServiceClient.ListScenes, showCasambiScenes)},
		{"switches", "", read(casambiv1.NewCasambiServiceClient, casambiv1.CasambiServiceClient.ListSwitches, showCasambiSwitches)},
	}},
	{name: "hikvision", pluginID: "hikvision", reads: []deviceRead{
		{"camera", "", hikvisionCamera},
		{"snapshot", "<file.jpg>", hikvisionSnapshot},
		{"events", "", hikvisionEvents},
		{"alarms", "[24h]", hikvisionAlarms},
		{"frame", "<RFC 3339 time> <file.jpg>", hikvisionFrame},
	}},
	{name: "brother", pluginID: "brother", reads: []deviceRead{
		{"status", "", read(brotherv1.NewBrotherServiceClient, brotherv1.BrotherServiceClient.GetPrinterStatus, showPrinterStatus)},
	}},
	{name: "unifi", pluginID: "unifi", reads: []deviceRead{
		{"status", "", read(unifiv1.NewUniFiServiceClient, unifiv1.UniFiServiceClient.GetSiteSummary, showUnifiSite)},
	}},
	{name: "lgtv", pluginID: "lgtv", reads: []deviceRead{
		{"status", "", read(lgtvv1.NewLgtvServiceClient, lgtvv1.LgtvServiceClient.GetTelevisionStatus, showTelevision)},
	}},
	{name: "internet", pluginID: "internet", reads: []deviceRead{
		{"status", "", read(internetv1.NewInternetServiceClient, internetv1.InternetServiceClient.GetInternetStatus, showInternet)},
	}},
}

// read is a command that calls one RPC with an empty request. It prints the whole reply with --json, else what show makes of it.
func read[Client, Request any, Reply proto.Message](
	newClient func(grpc.ClientConnInterface) Client,
	method func(Client, context.Context, *Request, ...grpc.CallOption) (Reply, error),
	show func(render.Renderer, Reply) error,
) runRead {
	return func(ctx context.Context, n *node.Node, out render.Renderer, _ []string) error {
		reply, err := method(newClient(n.Conn), ctx, new(Request))
		return showReply(out, reply, err, show)
	}
}

func showReply[Reply proto.Message](out render.Renderer, reply Reply, err error, show func(render.Renderer, Reply) error) error {
	if err != nil {
		return err
	}
	if out.Format == render.FormatJSON {
		return out.WriteProto(reply)
	}
	return show(out, reply)
}

// usageError is a mistake in what was typed. It exits with ExitUsageError.
type usageError struct{ error }

func usageErrorf(format string, args ...any) error {
	return usageError{fmt.Errorf(format, args...)}
}

func (command deviceCommand) usage() string {
	reads := make([]string, 0, len(command.reads))
	for _, read := range command.reads {
		reads = append(reads, strings.TrimSpace(read.name+" "+read.arguments))
	}
	return command.name + " <" + strings.Join(reads, " | ") + ">"
}

func (command deviceCommand) run(ctx context.Context, out render.Renderer, addresses, args []string) error {
	name := command.reads[0].name
	if len(args) > 0 {
		name, args = args[0], args[1:]
	}
	if slices.Contains(command.writes, name) {
		return usageErrorf("gohome-cli only reads. gohome-act %s %s does this, if its policy allows it", command.name, name)
	}
	index := slices.IndexFunc(command.reads, func(read deviceRead) bool { return read.name == name })
	if index < 0 {
		return usageErrorf("unknown command %q; usage: %s", name, command.usage())
	}
	chosen := command.reads[index]
	if chosen.arguments == "" && len(args) > 0 {
		return usageErrorf("takes no arguments, got %q", strings.Join(args, " "))
	}

	n, err := node.ConnectToPlugin(addresses, command.pluginID)
	if err != nil {
		return err
	}
	defer func() { _ = n.Conn.Close() }()
	if err := n.PluginError(command.pluginID); err != nil {
		return err
	}
	return chosen.run(ctx, n, out, args)
}

func exitCode(err error) int {
	var usage usageError
	switch {
	case err == nil:
		return render.ExitOK
	case errors.As(err, &usage):
		return render.ExitUsageError
	default:
		return render.ExitRuntimeError
	}
}
