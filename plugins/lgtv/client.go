package lgtv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	lgtvv1 "github.com/joshp123/gohome/proto/gen/plugins/lgtv/v1"
	"golang.org/x/crypto/ssh"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	defaultSSHPort      = 22
	defaultSSHUser      = "root"
	sshDialTimeout      = 3 * time.Second
	lgtvRequestTimeout  = 10 * time.Second
	maxProbeOutputBytes = 1 << 20
)

// probeScript runs strictly read-only luna-send queries in one SSH exec channel.
// Redirecting stdin from /dev/null is required under golang.org/x/crypto/ssh
// because Dropbear signals immediate pipe EOF when no stdin is attached, which
// causes luna-send to exit before printing its response.
const probeScript = `exec </dev/null
printf "__GOHOME_SECTION:power__\n"
/usr/bin/luna-send -w 2000 -n 1 luna://com.webos.service.tvpower/power/getPowerState "{}" 2>/dev/null || true
printf "\n__GOHOME_SECTION:foreground__\n"
/usr/bin/luna-send -w 2000 -n 1 luna://com.webos.applicationManager/getForegroundAppInfo "{}" 2>/dev/null || true
printf "\n__GOHOME_SECTION:video__\n"
/usr/bin/luna-send -w 2000 -n 1 luna://com.webos.service.videooutput/getStatus "{}" 2>/dev/null || true
printf "\n__GOHOME_SECTION:picture__\n"
/usr/bin/luna-send -w 2000 -n 1 luna://com.webos.settingsservice/getSystemSettings "{\"category\":\"picture\",\"keys\":[\"pictureMode\",\"backlight\",\"contrast\",\"brightness\",\"colorTemperature\",\"colorGamut\",\"energySaving\",\"sharpness\",\"hdrDynamicToneMapping\"]}" 2>/dev/null || true
printf "\n__GOHOME_SECTION:oled_utt__\n"
/usr/bin/luna-send -w 2000 -n 1 luna://com.webos.service.oledepl/getOledPanelUTT "{\"subscribe\":false}" 2>/dev/null || true
printf "\n__GOHOME_SECTION:pixel_refresher__\n"
/usr/bin/luna-send -w 2000 -n 1 luna://com.webos.service.oledepl/getPixelRefresherInfoList "{}" 2>/dev/null || true
printf "\n__GOHOME_SECTION:panel_temp__\n"
/usr/bin/luna-send -w 2000 -n 1 luna://com.webos.service.oledepl/getPanelTemperature "{}" 2>/dev/null || true
printf "\n__GOHOME_SECTION:audio__\n"
/usr/bin/luna-send -w 2000 -n 1 luna://com.webos.service.audio/master/getVolume "{}" 2>/dev/null || true
printf "\n__GOHOME_SECTION:device_info__\n"
/usr/bin/luna-send -w 2000 -n 1 luna://com.webos.service.tv.systemproperty/getSystemInfo "{\"keys\":[\"modelName\",\"firmwareVersion\",\"sdkVersion\"]}" 2>/dev/null || true
printf "\n__GOHOME_SECTION:inputs__\n"
/usr/bin/luna-send -w 2000 -n 1 luna://com.webos.service.eim/getAllInputStatus "{}" 2>/dev/null || true
printf "\n__GOHOME_END__\n"`

var errHostUnreachable = errors.New("lgtv host unreachable")

// ProbeRunner executes the read-only telemetry probe command against the television.
// Returning errHostUnreachable indicates the TV is powered off or in deep standby.
type ProbeRunner func(ctx context.Context, command string) (string, error)

// Client reads telemetry from a rooted LG webOS television over local SSH.
type Client struct {
	host              string
	port              uint32
	user              string
	sshKeyFile        string
	deviceName        string
	hostKeyCB         ssh.HostKeyCallback
	hostKeyAlgorithms []string
	runner            ProbeRunner
}

// NewClient constructs an LG webOS SSH telemetry client.
func NewClient(host string, port uint32, user, sshKeyFile, hostKey, deviceName string) (*Client, error) {
	trimmedHost := strings.TrimSpace(host)
	if trimmedHost == "" {
		return nil, fmt.Errorf("lgtv host is required")
	}
	if port == 0 {
		port = defaultSSHPort
	}
	if port > 65535 {
		return nil, fmt.Errorf("lgtv port %d out of range", port)
	}
	trimmedUser := strings.TrimSpace(user)
	if trimmedUser == "" {
		trimmedUser = defaultSSHUser
	}
	trimmedKeyFile := strings.TrimSpace(sshKeyFile)
	if trimmedKeyFile == "" {
		return nil, fmt.Errorf("lgtv ssh_key_file is required")
	}
	trimmedName := strings.TrimSpace(deviceName)
	if trimmedName == "" {
		trimmedName = trimmedHost
	}

	hostKeyCB := ssh.InsecureIgnoreHostKey() //nolint:gosec // optional LAN default when no pinned host_key is configured
	var hostKeyAlgos []string
	if trimmedHostKey := strings.TrimSpace(hostKey); trimmedHostKey != "" {
		parsedKey, _, _, _, err := ssh.ParseAuthorizedKey([]byte(trimmedHostKey))
		if err != nil {
			return nil, fmt.Errorf("parse lgtv host_key: %w", err)
		}
		hostKeyCB = ssh.FixedHostKey(parsedKey)
		hostKeyAlgos = hostKeyAlgorithmsFor(parsedKey)
	}

	c := &Client{
		host:              trimmedHost,
		port:              port,
		user:              trimmedUser,
		sshKeyFile:        trimmedKeyFile,
		deviceName:        trimmedName,
		hostKeyCB:         hostKeyCB,
		hostKeyAlgorithms: hostKeyAlgos,
	}
	c.runner = c.runSSHProbe
	return c, nil
}

// FetchTelevisionStatus polls the television over SSH and parses the telemetry snapshot.
// When the TV is powered off and unreachable on TCP, it returns an off-state snapshot with nil error.
func (c *Client) FetchTelevisionStatus(ctx context.Context) (*lgtvv1.TelevisionStatus, error) {
	now := time.Now()
	output, err := c.runner(ctx, probeScript)
	if errors.Is(err, errHostUnreachable) {
		return &lgtvv1.TelevisionStatus{
			DeviceName:    c.deviceName,
			Host:          c.host,
			PowerState:    lgtvv1.TelevisionPowerState_TELEVISION_POWER_STATE_OFF,
			PowerStateRaw: "Off",
			ObservedAt:    timestamppb.New(now),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseProbeOutput(c.deviceName, c.host, output, now)
}

func (c *Client) readSigner() (ssh.Signer, error) {
	rawKey, err := os.ReadFile(c.sshKeyFile)
	if err != nil {
		return nil, fmt.Errorf("read lgtv ssh key file: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(rawKey)
	if err != nil {
		return nil, fmt.Errorf("parse lgtv ssh key file: %w", err)
	}
	return signer, nil
}

func (c *Client) runSSHProbe(ctx context.Context, command string) (string, error) {
	// Validate the key file before dialing so misconfigured or missing secrets always fail loudly.
	signer, err := c.readSigner()
	if err != nil {
		return "", err
	}

	address := net.JoinHostPort(c.host, strconv.Itoa(int(c.port)))
	dialer := &net.Dialer{Timeout: sshDialTimeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("dial lgtv %s: %w", address, ctx.Err())
		}
		// A name that does not resolve says nothing about the TV. Any other failure to connect (refused, host
		// unreachable, dial timeout) means it is off.
		var lookupErr *net.DNSError
		if errors.As(err, &lookupErr) {
			return "", fmt.Errorf("resolve lgtv %s: %w", address, err)
		}
		return "", fmt.Errorf("%w (%s: %w)", errHostUnreachable, address, err)
	}

	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		deadline = time.Now().Add(lgtvRequestTimeout)
	}
	_ = rawConn.SetDeadline(deadline)

	sshConfig := &ssh.ClientConfig{
		User:              c.user,
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback:   c.hostKeyCB,
		HostKeyAlgorithms: c.hostKeyAlgorithms,
	}

	clientConn, chans, reqs, err := ssh.NewClientConn(rawConn, address, sshConfig)
	if err != nil {
		_ = rawConn.Close()
		return "", fmt.Errorf("ssh handshake with lgtv %s: %w", address, err)
	}
	sshClient := ssh.NewClient(clientConn, chans, reqs)
	defer func() { _ = sshClient.Close() }()

	session, err := sshClient.NewSession()
	if err != nil {
		return "", fmt.Errorf("open ssh session on lgtv %s: %w", address, err)
	}
	defer func() { _ = session.Close() }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	session.Stdout = &limitedBuffer{buf: &stdout, limit: maxProbeOutputBytes}
	session.Stderr = &limitedBuffer{buf: &stderr, limit: 16 << 10}

	done := make(chan error, 1)
	go func() {
		done <- session.Run(command)
	}()

	select {
	case <-ctx.Done():
		_ = sshClient.Close()
		return "", fmt.Errorf("lgtv ssh probe canceled: %w", ctx.Err())
	case runErr := <-done:
		if runErr != nil {
			return "", fmt.Errorf("run lgtv probe on %s: %w (stderr: %s)", address, runErr, strings.TrimSpace(stderr.String()))
		}
		return stdout.String(), nil
	}
}

func hostKeyAlgorithmsFor(pub ssh.PublicKey) []string {
	if pub.Type() == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA}
	}
	return []string{pub.Type()}
}

type limitedBuffer struct {
	buf   *bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	remaining := l.limit - l.buf.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = l.buf.Write(p[:remaining])
		return len(p), nil
	}
	return l.buf.Write(p)
}
