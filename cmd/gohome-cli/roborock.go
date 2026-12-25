package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joshp123/gohome/internal/node"
	"github.com/joshp123/gohome/internal/render"
	roborockv1 "github.com/joshp123/gohome/proto/gen/plugins/roborock/v1"
)

// roborockFlags has the --device flag that every Roborock command takes.
func roborockFlags(name string) (*flag.FlagSet, *string) {
	flags := flag.NewFlagSet("roborock "+name, flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	return flags, flags.String("device", "", "Device id; needed only with several vacuums")
}

func parseOnlyFlags(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return usageError{err}
	}
	if flags.NArg() > 0 {
		return usageErrorf("unexpected argument %q", flags.Arg(0))
	}
	return nil
}

func roborockStatus(ctx context.Context, n *node.Node, out render.Renderer, args []string) error {
	flags, device := roborockFlags("status")
	if err := parseOnlyFlags(flags, args); err != nil {
		return err
	}
	reply, err := roborockv1.NewRoborockServiceClient(n.Conn).GetStatus(ctx, &roborockv1.DeviceStatusRequest{DeviceId: *device})
	return showReply(out, reply, err, func(out render.Renderer, reply *roborockv1.GetStatusResponse) error {
		status := reply.GetStatus()
		var f fieldList
		f.add("state", "%s", status.GetState())
		f.add("battery_percent", "%d%%", status.GetBatteryPercent())
		if status.GetErrorCode() != "0" {
			f.addText("error_code", status.GetErrorCode())
		}
		return out.WriteKeyValues(f)
	})
}

func roborockRooms(ctx context.Context, n *node.Node, out render.Renderer, args []string) error {
	flags, device := roborockFlags("rooms")
	if err := parseOnlyFlags(flags, args); err != nil {
		return err
	}
	reply, err := roborockv1.NewRoborockServiceClient(n.Conn).ListRooms(ctx, &roborockv1.ListRoomsRequest{DeviceId: *device})
	return showReply(out, reply, err, func(out render.Renderer, reply *roborockv1.ListRoomsResponse) error {
		var rows [][]string
		for _, room := range reply.GetRooms() {
			rows = append(rows, []string{room.GetLabel(), fmt.Sprint(room.GetSegmentId())})
		}
		return out.WriteTable([]string{"ROOM", "ID"}, rows)
	})
}

func roborockMap(ctx context.Context, n *node.Node, out render.Renderer, args []string) error {
	flags, device := roborockFlags("map")
	labels := flags.String("labels", "", "Room labels: names or segments")
	path := flags.Bool("path", true, "Show the cleaning trace")
	if err := parseOnlyFlags(flags, args); err != nil {
		return err
	}
	reply, err := roborockv1.NewRoborockServiceClient(n.Conn).ListDevices(ctx, &roborockv1.ListDevicesRequest{})
	if err != nil {
		return err
	}
	name, err := roborockDeviceName(reply.GetDevices(), *device)
	if err != nil {
		return err
	}
	query := url.Values{"device_name": {name}, "path": {strconv.FormatBool(*path)}}
	if *labels != "" {
		query.Set("labels", *labels)
	}
	mapURL := nodeHTTPBase(n.Address) + "/roborock/map.png?" + query.Encode()
	if out.Format == render.FormatJSON {
		return out.WriteJSON(struct {
			URL string `json:"url"`
		}{URL: mapURL})
	}
	return out.WriteLine(mapURL)
}

func roborockDeviceName(devices []*roborockv1.Device, id string) (string, error) {
	if id == "" && len(devices) == 1 {
		return devices[0].GetName(), nil
	}
	if id == "" {
		return "", usageErrorf("the account has %d vacuums; pass --device <id>", len(devices))
	}
	for _, device := range devices {
		if device.GetId() == id {
			return device.GetName(), nil
		}
	}
	return "", fmt.Errorf("device id %q not found", id)
}

// nodeHTTPBase is the web address of the node that answered.
func nodeHTTPBase(grpcAddress string) string {
	if value := os.Getenv("GOHOME_HTTP_BASE"); value != "" {
		return strings.TrimRight(value, "/")
	}
	host, _, err := net.SplitHostPort(grpcAddress)
	if err != nil || host == "" || host == "0.0.0.0" { // this machine's own config, which a map link's reader may not be on
		host = "gohome"
	}
	return "http://" + net.JoinHostPort(host, node.HTTPPort(grpcAddress))
}
