package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/joshp123/gohome/internal/node"
	"github.com/joshp123/gohome/internal/render"
	hikvisionv1 "github.com/joshp123/gohome/proto/gen/plugins/hikvision/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func hikvisionCamera(ctx context.Context, n *node.Node, out render.Renderer, _ []string) error {
	reply, err := hikvisionv1.NewHikvisionServiceClient(n.Conn).GetCamera(ctx, &hikvisionv1.GetCameraRequest{})
	if err != nil {
		return err
	}
	return out.WriteProto(reply.GetCamera())
}

func hikvisionSnapshot(ctx context.Context, n *node.Node, out render.Renderer, args []string) error {
	if len(args) != 1 {
		return usageErrorf("needs the file to write, such as camera.jpg")
	}
	reply, err := hikvisionv1.NewHikvisionServiceClient(n.Conn).GetSnapshot(ctx, &hikvisionv1.GetSnapshotRequest{})
	if err != nil {
		return err
	}
	return writePicture(out, args[0], reply.GetJpeg(), "captured", reply.GetCapturedAt().AsTime())
}

func hikvisionFrame(_ context.Context, n *node.Node, out render.Renderer, args []string) error {
	if len(args) != 2 {
		return usageErrorf("usage: frame <RFC 3339 time> <file.jpg>")
	}
	at, err := time.Parse(time.RFC3339Nano, args[0])
	if err != nil {
		return usageError{err}
	}
	// The camera plays the recording back, which takes longer than other reads.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reply, err := hikvisionv1.NewHikvisionServiceClient(n.Conn).GetFrame(ctx, &hikvisionv1.GetFrameRequest{At: timestamppb.New(at)})
	if err != nil {
		return err
	}
	return writePicture(out, args[1], reply.GetJpeg(), "recorded", reply.GetAt().AsTime())
}

func writePicture(out render.Renderer, path string, jpeg []byte, verb string, at time.Time) error {
	if err := os.WriteFile(path, jpeg, 0o600); err != nil {
		return err
	}
	return out.WriteLine(fmt.Sprintf("wrote %s (%d bytes, %s %s)", path, len(jpeg), verb, localTime(at)))
}

// hikvisionEvents prints events until Ctrl-C.
func hikvisionEvents(_ context.Context, n *node.Node, out render.Renderer, _ []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	stream, err := hikvisionv1.NewHikvisionServiceClient(n.Conn).WatchEvents(ctx, &hikvisionv1.WatchEventsRequest{})
	if err != nil {
		return err
	}
	for {
		event, err := stream.Recv()
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if out.Format == render.FormatJSON {
			_ = out.WriteProtoCompact(event)
			continue
		}
		_ = out.WriteLine(fmt.Sprintf("%s\t%s\t%s\t%s",
			localTime(event.GetReceivedAt().AsTime()),
			enumWord(event.GetKind().String(), "EVENT_KIND_"),
			enumWord(event.GetState().String(), "EVENT_STATE_"),
			enumWord(event.GetTarget().String(), "DETECTION_TARGET_")))
	}
}

func hikvisionAlarms(ctx context.Context, n *node.Node, out render.Renderer, args []string) error {
	since := 24 * time.Hour
	if len(args) > 0 {
		parsed, err := time.ParseDuration(args[0])
		if err != nil || len(args) > 1 {
			return usageErrorf("takes one duration, such as 24h")
		}
		since = parsed
	}
	reply, err := hikvisionv1.NewHikvisionServiceClient(n.Conn).ListAlarms(ctx, &hikvisionv1.ListAlarmsRequest{Since: timestamppb.New(time.Now().Add(-since))})
	return showReply(out, reply, err, func(out render.Renderer, reply *hikvisionv1.ListAlarmsResponse) error {
		var rows [][]string
		for _, alarm := range reply.GetAlarms() {
			rows = append(rows, alarmRow(alarm))
		}
		return out.WriteTable([]string{"STARTED", "KIND", "STATE", "DURATION"}, rows)
	})
}

func alarmRow(alarm *hikvisionv1.Alarm) []string {
	duration := "under way"
	if alarm.GetDuration() != nil {
		duration = alarm.GetDuration().AsDuration().String()
	}
	return []string{
		localTime(alarm.GetStartedAt().AsTime()),
		enumWord(alarm.GetKind().String(), "EVENT_KIND_"),
		enumWord(alarm.GetState().String(), "EVENT_STATE_"),
		duration,
	}
}

func enumWord(name, prefix string) string {
	return strings.ToLower(strings.TrimPrefix(name, prefix))
}
