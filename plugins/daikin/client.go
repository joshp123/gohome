package daikin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/joshp123/gohome/internal/oauth"
	"github.com/joshp123/gohome/internal/rate"
	configv1 "github.com/joshp123/gohome/proto/gen/config/v1"
)

const (
	apiBaseURL      = "https://api.onecta.daikineurope.com"
	gatewayCacheTTL = 10 * time.Minute
	// Refused reads count against the 200 requests a day too.
	retryAfterRefusedRead = 5 * time.Minute
	// Daikin's cloud needs a few seconds to show a write.
	writeSettlingTime = 10 * time.Second
)

// RateLimits holds the limits Daikin reported with its last answer.
type RateLimits struct {
	Minute          int
	Day             int
	RemainingMinute int
	RemainingDay    int
	RetryAfter      int
	ResetAfter      int
	LastStatusCode  int
}

// Client talks to the Daikin Onecta REST API.
type Client struct {
	baseURL    string
	httpClient *http.Client

	// mu allows one request at a time, and guards what the last ones returned.
	mu              sync.Mutex
	lastWriteAt     time.Time
	lastGatewayAt   time.Time
	lastGatewayRaw  []json.RawMessage
	lastRefusedAt   time.Time
	lastRefusedRead error
	rateLimits      RateLimits
}

func NewClient(bootstrapFile string, decl oauth.Declaration, oauthCfg *configv1.OAuthConfig) (*Client, error) {
	manager, err := oauth.StartManager(decl, bootstrapFile, oauthCfg)
	if err != nil {
		return nil, err
	}
	return &Client{
		baseURL:    apiBaseURL,
		httpClient: manager.HTTPClient(rate.WrapHTTP("daikin", &http.Client{Timeout: 15 * time.Second})),
	}, nil
}

// Devices returns the Daikin units from the gateway devices endpoint.
func (c *Client) Devices(ctx context.Context) ([]Device, error) {
	states, err := c.DeviceStates(ctx)
	if err != nil {
		return nil, err
	}

	devices := make([]Device, 0, len(states))
	for _, state := range states {
		devices = append(devices, state.Device)
	}

	return devices, nil
}

// DeviceStates returns parsed device state for metrics and inspection.
func (c *Client) DeviceStates(ctx context.Context) ([]DeviceState, error) {
	raw, err := c.gatewayDevicesRaw(ctx)
	if err != nil {
		return nil, err
	}

	states := make([]DeviceState, 0, len(raw))
	for _, item := range raw {
		var entry deviceStateEntry
		if err := json.Unmarshal(item, &entry); err != nil {
			return nil, fmt.Errorf("decode daikin unit: %w", err)
		}
		states = append(states, entry.toDeviceState())
	}

	return states, nil
}

// RateLimits returns the last observed rate limit headers.
func (c *Client) RateLimits() RateLimits {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rateLimits
}

func (c *Client) lastSuccessfulRead() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastGatewayAt
}

// DeviceStateJSON returns one unit as Daikin sent it. It needs only the unit's id, so it still answers
// when another field has changed type.
func (c *Client) DeviceStateJSON(ctx context.Context, deviceID string) (string, error) {
	raw, err := c.gatewayDevicesRaw(ctx)
	if err != nil {
		return "", err
	}

	for _, item := range raw {
		var unit struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(item, &unit); err != nil {
			return "", fmt.Errorf("decode daikin unit id: %w", err)
		}
		if unit.ID == deviceID {
			return string(item), nil
		}
	}

	return "", fmt.Errorf("device %q not found", deviceID)
}

type characteristicPatchPayload struct {
	Value any    `json:"value"` // a string or a number, as the characteristic requires
	Path  string `json:"path,omitempty"`
}

// SetOnOff updates onOffMode for the given management point.
func (c *Client) SetOnOff(ctx context.Context, deviceID, embeddedID, onOffMode string) error {
	return c.patchCharacteristic(ctx, deviceID, embeddedID, "onOffMode", characteristicPatchPayload{Value: onOffMode})
}

// SetOperationMode updates operationMode for the given management point.
func (c *Client) SetOperationMode(ctx context.Context, deviceID, embeddedID, mode string) error {
	return c.patchCharacteristic(ctx, deviceID, embeddedID, "operationMode", characteristicPatchPayload{Value: mode})
}

// SetTemperature updates the setpoint for the given operation mode and setpoint key.
func (c *Client) SetTemperature(ctx context.Context, deviceID, embeddedID, operationMode, setpoint string, temperature float64) error {
	path := fmt.Sprintf("/operationModes/%s/setpoints/%s", operationMode, setpoint)
	return c.patchCharacteristic(ctx, deviceID, embeddedID, "temperatureControl", characteristicPatchPayload{Value: temperature, Path: path})
}

func (c *Client) resolveClimateControlID(ctx context.Context, deviceID string) (string, error) {
	devices, err := c.Devices(ctx)
	if err != nil {
		return "", err
	}
	for _, device := range devices {
		if device.ID == deviceID {
			if device.ClimateControlID == "" {
				return "", fmt.Errorf("device %q has no climateControl management point", deviceID)
			}
			return device.ClimateControlID, nil
		}
	}
	return "", fmt.Errorf("device %q not found", deviceID)
}

func (c *Client) gatewayDevicesRaw(ctx context.Context) ([]json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	settling := time.Since(c.lastWriteAt) < writeSettlingTime
	fresh := time.Since(c.lastGatewayAt) < gatewayCacheTTL && c.lastGatewayAt.After(c.lastWriteAt)
	if !c.lastGatewayAt.IsZero() && (settling || fresh) {
		return c.lastGatewayRaw, nil
	}
	if time.Since(c.lastRefusedAt) < retryAfterRefusedRead {
		return nil, fmt.Errorf("%w (next try at %s)", c.lastRefusedRead, c.lastRefusedAt.Add(retryAfterRefusedRead).UTC().Format(time.RFC3339))
	}

	body, err := c.send(ctx, http.MethodGet, "/v1/gateway-devices", nil)
	if err != nil {
		return nil, err
	}
	var devices []json.RawMessage
	if err := json.Unmarshal(body, &devices); err != nil {
		return nil, fmt.Errorf("decode devices: %w", err)
	}
	c.lastGatewayRaw = devices
	c.lastGatewayAt = time.Now()
	return devices, nil
}

func (c *Client) patchCharacteristic(ctx context.Context, deviceID, embeddedID, characteristic string, payload characteristicPatchPayload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	path := fmt.Sprintf("/v1/gateway-devices/%s/management-points/%s/characteristics/%s", deviceID, embeddedID, characteristic)
	if _, err := c.send(ctx, http.MethodPatch, path, body); err != nil {
		return err
	}
	c.lastWriteAt = time.Now()
	return nil
}

// send makes one request; the caller holds mu.
func (c *Client) send(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	c.rateLimits = RateLimits{
		Minute:          headerInt(resp, "X-RateLimit-Limit-minute"),
		Day:             headerInt(resp, "X-RateLimit-Limit-day"),
		RemainingMinute: headerInt(resp, "X-RateLimit-Remaining-minute"),
		RemainingDay:    headerInt(resp, "X-RateLimit-Remaining-day"),
		RetryAfter:      headerInt(resp, "retry-after"),
		ResetAfter:      headerInt(resp, "ratelimit-reset"),
		LastStatusCode:  resp.StatusCode,
	}

	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read daikin answer: %w", err)
	}
	if resp.StatusCode >= 300 {
		err := fmt.Errorf("daikin api error %d: %s", resp.StatusCode, strings.TrimSpace(string(answer)))
		if method == http.MethodGet {
			c.lastRefusedAt, c.lastRefusedRead = time.Now(), err
		}
		return nil, err
	}
	return answer, nil
}

func headerInt(resp *http.Response, key string) int {
	value, err := strconv.Atoi(resp.Header.Get(key))
	if err != nil {
		return 0
	}
	return value
}
