package roborock

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"reflect"
	"testing"
	"time"
)

const testLocalKey = "0123456789abcdef"

// startVacuum answers the local protocol on 127.0.0.1 the way a vacuum does: hello, then one
// answer per request. It returns the requests it received.
func startVacuum(t *testing.T, answer func(method string) any) <-chan requestMessage {
	t.Helper()
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", localPort))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	requests := make(chan requestMessage, 100)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveVacuum(conn, answer, requests)
		}
	}()
	return requests
}

func serveVacuum(conn net.Conn, answer func(method string) any, requests chan<- requestMessage) {
	defer conn.Close()
	decoder := newMessageDecoder(testLocalKey, 0, nil)
	buf := make([]byte, 4096)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return
		}
		messages, err := decoder.Feed(buf[:n])
		if err != nil {
			return
		}
		for _, message := range messages {
			reply := RoborockMessage{Version: LocalProtocolV1, Seq: message.Seq, Protocol: ProtocolHelloResponse}
			if message.Protocol == ProtocolGeneralReq {
				var outer struct {
					DPS map[string]string `json:"dps"`
				}
				var request requestMessage
				_ = json.Unmarshal(message.Payload, &outer)
				_ = json.Unmarshal([]byte(outer.DPS["101"]), &request)
				requests <- request
				inner, _ := json.Marshal(map[string]any{"id": request.RequestID, "result": answer(request.Method)})
				reply.Protocol = ProtocolGeneralResp
				reply.Payload, _ = json.Marshal(map[string]any{"dps": map[string]string{"102": string(inner)}})
			}
			frame, err := encodeMessage(reply, testLocalKey, 0, nil)
			if err != nil {
				return
			}
			_, _ = conn.Write(frame)
		}
	}
}

func clientForVacuum() *Client {
	return &Client{
		cfg:           Config{IPOverrides: map[string]string{"vac": "127.0.0.1"}},
		homeData:      &HomeData{},
		devices:       map[string]HomeDataDevice{"vac": {DUID: "vac", Name: "Vacuum", LocalKey: testLocalKey}},
		channels:      map[string]*LocalChannel{},
		ipCache:       map[string]string{},
		localFailedAt: map[string]time.Time{},
		mapCache:      map[string]mapSnapshot{},
	}
}

func TestCommandsGoOverTheLocalConnection(t *testing.T) {
	requests := startVacuum(t, func(string) any { return []string{"ok"} })
	client := clientForVacuum()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := client.Locate(ctx, "vac"); err != nil {
		t.Fatal(err)
	}
	if got := <-requests; got.Method != "find_me" {
		t.Fatalf("locate sent as %s %v", got.Method, got.Params)
	}
	if err := client.CleanSegment(ctx, "vac", []int{16, 17}, 2); err != nil {
		t.Fatal(err)
	}
	got := <-requests
	want := []any{map[string]any{"segments": []any{16.0, 17.0}, "repeat": 2.0}}
	if got.Method != "app_segment_clean" || !reflect.DeepEqual(got.Params, want) {
		t.Fatalf("segment clean sent as %s %v", got.Method, got.Params)
	}
}
