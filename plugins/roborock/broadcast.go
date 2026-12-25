package roborock

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
)

var errNotOnBroadcast = errors.New("not found on broadcast")

// deviceAddress is what a vacuum announces about itself on the home network.
type deviceAddress struct {
	DUID string `json:"duid"`
	IP   string `json:"ip"`
}

// discoverDevice listens for the vacuum's own broadcasts until ctx ends.
func discoverDevice(ctx context.Context, deviceID string) (string, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 58866})
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	deadline, _ := ctx.Deadline()
	_ = conn.SetReadDeadline(deadline)

	buf := make([]byte, 2048)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return "", fmt.Errorf("device %s %w", deviceID, errNotOnBroadcast)
		}
		if err != nil {
			return "", err
		}
		address, err := decodeBroadcast(buf[:n])
		if err == nil && address.DUID == deviceID && address.IP != "" {
			return address.IP, nil
		}
	}
}

func decodeBroadcast(data []byte) (deviceAddress, error) {
	const headerLen, checksumLen = 3 + 4 + 2 + 2, 4
	if len(data) < headerLen+checksumLen {
		return deviceAddress{}, errors.New("broadcast too short")
	}
	payloadEnd := headerLen + int(binary.BigEndian.Uint16(data[9:11]))
	if payloadEnd+checksumLen > len(data) {
		return deviceAddress{}, errors.New("broadcast payload out of range")
	}
	encrypted := data[headerLen:payloadEnd]

	var payload []byte
	var err error
	if LocalProtocolVersion(data[:3]) == LocalProtocolL01 {
		payload, err = gcmDecrypt(sha256Bytes([]byte(broadcastToken)), sha256Bytes(data[:9])[:12], nil, encrypted)
	} else {
		payload, err = aesEcbDecrypt(encrypted, []byte(broadcastToken))
	}
	if err != nil {
		return deviceAddress{}, err
	}
	var address deviceAddress
	err = json.Unmarshal(payload, &address)
	return address, err
}
