package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/fullstorydev/grpcurl"
	"github.com/jhump/protoreflect/grpcreflect"
	"github.com/joshp123/gohome/internal/node"
	"github.com/joshp123/gohome/internal/render"
	registryv1 "github.com/joshp123/gohome/proto/gen/registry/v1"
)

const requestTimeout = 15 * time.Second

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	flags := flag.NewFlagSet("gohome-cli", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	jsonOutput := flags.Bool("json", false, "")
	addrs := flags.String("addrs", "", "")
	err := flags.Parse(args)
	args = flags.Args()

	format := render.FormatText
	if *jsonOutput {
		format = render.FormatJSON
	}
	out := render.NewRenderer(os.Stdout, os.Stderr, format)
	switch {
	case errors.Is(err, flag.ErrHelp):
		writeRootUsage(out)
		return render.ExitOK
	case err != nil:
		out.WriteError("gohome-cli", err, render.ExitUsageError)
		return render.ExitUsageError
	case len(args) == 0:
		writeRootUsage(out)
		return render.ExitUsageError
	}

	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	addresses := node.Addresses(*addrs)
	switch args[0] {
	case "plugins":
		err = pluginsCommand(ctx, out, addresses, args[1:])
	case "services":
		err = listServices(ctx, out, addresses, args[1:])
	case "methods":
		err = listMethods(ctx, out, addresses, args[1:])
	case "call":
		err = callMethod(ctx, out, addresses, args[1:])
	default:
		index := slices.IndexFunc(deviceCommands, func(command deviceCommand) bool { return command.name == args[0] })
		if index < 0 {
			err = usageErrorf("unknown command; gohome-cli --help lists them")
		} else {
			err = deviceCommands[index].run(ctx, out, addresses, args[1:])
		}
	}
	code := exitCode(err)
	if err != nil {
		out.WriteError(strings.Join(args[:min(2, len(args))], " "), err, code)
	}
	return code
}

func pluginsCommand(ctx context.Context, out render.Renderer, addresses, args []string) error {
	switch {
	case len(args) == 1 && args[0] == "list":
		return listPlugins(out, addresses)
	case len(args) == 2 && args[0] == "describe":
		return describePlugin(ctx, out, addresses, args[1])
	default:
		return usageErrorf("usage: plugins <list | describe <plugin_id>>")
	}
}

type pluginNodeEntry struct {
	Node        string `json:"node"`
	PluginID    string `json:"plugin_id"`
	DisplayName string `json:"display_name"`
	Version     string `json:"version"`
	Status      string `json:"status"`
}

// listPlugins prints what it found and still fails when a node did not answer, because its plugins are missing.
func listPlugins(out render.Renderer, addresses []string) error {
	entries := []pluginNodeEntry{}
	var failures []error
	for _, address := range addresses {
		n, err := node.Connect(address)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		_ = n.Conn.Close()
		for _, plugin := range n.Plugins {
			entries = append(entries, pluginNodeEntry{
				Node:        address,
				PluginID:    plugin.GetPluginId(),
				DisplayName: plugin.GetDisplayName(),
				Version:     plugin.GetVersion(),
				Status:      plugin.GetStatus(),
			})
		}
	}
	slices.SortStableFunc(entries, func(a, b pluginNodeEntry) int { return strings.Compare(a.PluginID, b.PluginID) })
	if len(failures) == len(addresses) {
		return errors.Join(failures...)
	}
	if out.Format == render.FormatJSON {
		_ = out.WriteJSON(entries)
	} else {
		var rows [][]string
		for _, e := range entries {
			rows = append(rows, []string{e.PluginID, e.DisplayName, e.Status, e.Node})
		}
		_ = out.WriteTable([]string{"PLUGIN", "NAME", "STATUS", "NODE"}, rows)
	}
	return errors.Join(failures...)
}

func describePlugin(ctx context.Context, out render.Renderer, addresses []string, pluginID string) error {
	n, err := node.ConnectToPlugin(addresses, pluginID)
	if err != nil {
		return err
	}
	defer func() { _ = n.Conn.Close() }()
	reply, err := registryv1.NewRegistryClient(n.Conn).DescribePlugin(ctx, &registryv1.DescribePluginRequest{PluginId: pluginID})
	if err != nil {
		return err
	}
	plugin := reply.GetPlugin()
	return showReply(out, plugin, nil, func(out render.Renderer, plugin *registryv1.PluginDescriptor) error {
		var f fieldList
		f.add("id", "%s", plugin.GetPluginId())
		f.add("name", "%s", plugin.GetDisplayName())
		f.add("version", "%s", plugin.GetVersion())
		f.add("status", "%s", plugin.GetStatus())
		f.addText("health", plugin.GetHealthMessage())
		if plugin.GetLastSuccess() != nil {
			f.add("last_success", "%s", plugin.GetLastSuccess().AsTime().Format(time.RFC3339))
		}
		f.addText("services", strings.Join(plugin.GetServices(), ", "))
		_ = out.WriteKeyValues(f)
		if plugin.GetAgentsMd() != "" {
			_ = out.WriteLine("\n" + plugin.GetAgentsMd())
		}
		return nil
	})
}

// listServices, like listPlugins, prints what it found and still fails when a node did not answer.
func listServices(ctx context.Context, out render.Renderer, addresses, args []string) error {
	if len(args) > 0 {
		return usageErrorf("services takes no arguments")
	}
	type serviceEntry struct {
		Node    string `json:"node"`
		Service string `json:"service"`
	}
	var entries []serviceEntry
	var rows [][]string
	var failures []error
	for _, address := range addresses {
		n, err := node.Connect(address)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		services, err := grpcurl.ListServices(reflectionSource(ctx, n))
		_ = n.Conn.Close()
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", address, err))
			continue
		}
		for _, service := range services {
			entries = append(entries, serviceEntry{Node: address, Service: service})
			rows = append(rows, []string{service, address})
		}
	}
	if len(entries) == 0 {
		return errors.Join(failures...)
	}
	if out.Format == render.FormatJSON {
		_ = out.WriteJSON(entries)
	} else {
		_ = out.WriteTable([]string{"SERVICE", "NODE"}, rows)
	}
	return errors.Join(failures...)
}

// connectToService connects to the first node that serves the gRPC service.
func connectToService(ctx context.Context, addresses []string, service string) (*node.Node, grpcurl.DescriptorSource, error) {
	failures := []error{fmt.Errorf("no node that answers has service %q (tried %s)", service, strings.Join(addresses, ", "))}
	for _, address := range addresses {
		n, err := node.Connect(address)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		source := reflectionSource(ctx, n)
		if _, err := source.FindSymbol(service); err == nil {
			return n, source, nil
		}
		_ = n.Conn.Close()
	}
	return nil, nil, errors.Join(failures...)
}

func listMethods(ctx context.Context, out render.Renderer, addresses, args []string) error {
	if len(args) != 1 {
		return usageErrorf("usage: methods <service>")
	}
	n, source, err := connectToService(ctx, addresses, args[0])
	if err != nil {
		return err
	}
	defer func() { _ = n.Conn.Close() }()
	methods, err := grpcurl.ListMethods(source, args[0])
	if err != nil {
		return err
	}
	if out.Format == render.FormatJSON {
		return out.WriteJSON(methods)
	}
	return out.WriteLine(strings.Join(methods, "\n"))
}

// callMethod calls any RPC, including the ones that change devices.
func callMethod(ctx context.Context, out render.Renderer, addresses, args []string) error {
	const usage = "usage: call <service/method> [--data '<json>'], or the JSON on standard input"
	flags := flag.NewFlagSet("call", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	data := flags.String("data", "", "")
	// The flag package stops at the method, so read the flags on both sides of it.
	if err := flags.Parse(args); err != nil || flags.NArg() == 0 {
		return usageErrorf(usage)
	}
	method := flags.Arg(0)
	if err := flags.Parse(flags.Args()[1:]); err != nil || flags.NArg() > 0 {
		return usageErrorf(usage)
	}
	service, _, found := strings.Cut(method, "/")
	if !found {
		return usageErrorf(usage)
	}
	var request io.Reader = strings.NewReader(*data)
	if *data == "" {
		request = os.Stdin
		if info, err := os.Stdin.Stat(); err != nil || info.Mode()&os.ModeCharDevice != 0 {
			request = strings.NewReader("{}")
		}
	}

	n, source, err := connectToService(ctx, addresses, service)
	if err != nil {
		return err
	}
	defer func() { _ = n.Conn.Close() }()
	parser, formatter, err := grpcurl.RequestParserAndFormatter(grpcurl.FormatJSON, source, request, grpcurl.FormatOptions{})
	if err != nil {
		return usageError{err}
	}
	handler := &grpcurl.DefaultEventHandler{Out: os.Stdout, Formatter: formatter}
	if err := grpcurl.InvokeRPC(ctx, source, n.Conn, method, nil, handler, parser.Next); err != nil {
		return err
	}
	return handler.Status.Err()
}

func reflectionSource(ctx context.Context, n *node.Node) grpcurl.DescriptorSource {
	return grpcurl.DescriptorSourceFromServer(ctx, grpcreflect.NewClientAuto(ctx, n.Conn))
}

func writeRootUsage(out render.Renderer) {
	var devices []string
	for _, command := range deviceCommands {
		devices = append(devices, command.usage())
	}
	out.WriteHelp("gohome-cli [--json] [--addrs host1:9000,host2:9000] <command> [args]", []render.HelpSection{
		{Heading: "Read-only device commands (gohome-act does writes)", Lines: devices},
		{
			Heading: "Discovery",
			Lines: []string{
				"plugins list",
				"plugins describe <plugin_id>",
				"services",
				"methods <service>",
				"call <service/method> [--data '{}']   any RPC, including ones that change devices, past gohome-act's policy",
			},
		},
	})
}
