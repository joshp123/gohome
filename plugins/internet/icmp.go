package internet

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"
)

func icmpChecksum(b []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(b[i : i+2]))
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

// pingIPv4 sends one unprivileged ICMP Echo Request using SOCK_DGRAM IPPROTO_ICMP.
func pingIPv4(ipStr string, seq uint16, timeout time.Duration) (time.Duration, error) {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, syscall.IPPROTO_ICMP)
	if err != nil {
		return 0, fmt.Errorf("open unprivileged ICMP socket: %w", err)
	}
	defer func() { _ = syscall.Close(fd) }()

	tv := syscall.NsecToTimeval(timeout.Nanoseconds())
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv); err != nil {
		return 0, fmt.Errorf("set ICMP receive timeout: %w", err)
	}

	pkt := make([]byte, 16)
	pkt[0] = 8 // Echo Request
	pkt[1] = 0
	binary.BigEndian.PutUint16(pkt[6:8], seq)
	copy(pkt[8:], "gohome!!")
	binary.BigEndian.PutUint16(pkt[2:4], icmpChecksum(pkt))

	var dst syscall.SockaddrInet4
	copy(dst.Addr[:], net.ParseIP(ipStr).To4())

	start := time.Now()
	if err := syscall.Sendto(fd, pkt, 0, &dst); err != nil {
		return 0, fmt.Errorf("send ICMP echo to %s: %w", ipStr, err)
	}

	buf := make([]byte, 256)
	for {
		n, _, err := syscall.Recvfrom(fd, buf, 0)
		rtt := time.Since(start)
		if errors.Is(err, syscall.EINTR) && rtt < timeout {
			continue // Linux does not restart a receive that has SO_RCVTIMEO, and Go's own signals interrupt it.
		}
		if err != nil {
			return 0, fmt.Errorf("recv ICMP reply from %s: %w", ipStr, err)
		}
		payload := buf[:n]
		// macOS prepends the IPv4 header on SOCK_DGRAM ICMP sockets; Linux strips it.
		if len(payload) >= 20 && (payload[0]>>4) == 4 {
			ihl := int(payload[0]&0x0f) * 4
			if ihl >= 20 && len(payload) >= ihl+8 {
				payload = payload[ihl:]
			}
		}
		if len(payload) < 8 {
			continue
		}
		if payload[0] == 0 { // Echo Reply
			replySeq := binary.BigEndian.Uint16(payload[6:8])
			if replySeq == seq {
				return rtt, nil
			}
		}
		if rtt >= timeout {
			return 0, fmt.Errorf("ICMP reply timeout for %s", ipStr)
		}
	}
}
