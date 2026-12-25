package growatt

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	apiPrefix   = "v1/"
	apiV4Prefix = "v4/"
	timeLayout  = "2006-01-02 15:04:05"
)

// APIError surfaces Growatt error codes.
type APIError struct {
	Code int
	Msg  string
}

func (e APIError) Error() string {
	return fmt.Sprintf("growatt api error %d: %s", e.Code, e.Msg)
}

// Client talks to the Growatt OpenAPI.
type Client struct {
	baseURL      string
	token        string
	http         *http.Client
	plantID      int64
	plantCacheMu sync.Mutex
	plantCache   []Plant
}

func NewClient(cfg Config) (*Client, error) {
	tokenBytes, err := os.ReadFile(cfg.TokenFile)
	if err != nil {
		return nil, fmt.Errorf("read growatt token file: %w", err)
	}
	token := strings.TrimSpace(string(tokenBytes))
	if token == "" {
		return nil, fmt.Errorf("growatt token is empty")
	}

	return &Client{
		baseURL: cfg.BaseURL,
		token:   token,
		http:    &http.Client{Timeout: 15 * time.Second},
		plantID: cfg.PlantID,
	}, nil
}

func (c *Client) ListPlants(ctx context.Context) ([]Plant, error) {
	var data struct {
		Plants []struct {
			PlantID int64  `json:"plant_id"`
			Name    string `json:"name"`
			Status  int32  `json:"status"`
		} `json:"plants"`
	}

	if err := c.getJSON(ctx, "plant/list", nil, &data); err != nil {
		return nil, err
	}

	plants := make([]Plant, 0, len(data.Plants))
	for _, plant := range data.Plants {
		plants = append(plants, Plant{
			ID:     plant.PlantID,
			Name:   plant.Name,
			Status: plant.Status,
		})
	}
	c.plantCacheMu.Lock()
	c.plantCache = plants
	c.plantCacheMu.Unlock()
	return plants, nil
}

// ResolvePlant finds the requested plant, else the configured one, else the account's only one. It asks Growatt once
// and then remembers the list.
func (c *Client) ResolvePlant(ctx context.Context, requestedID int64) (Plant, error) {
	id := requestedID
	if id == 0 {
		id = c.plantID
	}
	c.plantCacheMu.Lock()
	known := c.plantCache
	c.plantCacheMu.Unlock()
	if plant, err := choosePlant(known, id); err == nil {
		return plant, nil
	}
	plants, err := c.ListPlants(ctx)
	if err != nil {
		return Plant{}, err
	}
	return choosePlant(plants, id)
}

func choosePlant(plants []Plant, id int64) (Plant, error) {
	if id == 0 {
		if len(plants) != 1 {
			return Plant{}, fmt.Errorf("the account has %d plants; set plant_id", len(plants))
		}
		return plants[0], nil
	}
	for _, plant := range plants {
		if plant.ID == id {
			return plant, nil
		}
	}
	return Plant{}, fmt.Errorf("plant_id %d not found", id)
}

func (c *Client) readPlant(ctx context.Context, requestedID int64) (*plantReading, error) {
	plant, err := c.ResolvePlant(ctx, requestedID)
	if err != nil {
		return nil, err
	}
	energy, err := c.EnergyOverview(ctx, plant.ID)
	if err != nil {
		return nil, err
	}
	return &plantReading{plant: plant, energy: energy}, nil
}

func (c *Client) EnergyOverview(ctx context.Context, plantID int64) (PlantEnergy, error) {
	params := map[string]string{"plant_id": strconv.FormatInt(plantID, 10)}

	var raw map[string]any
	if err := c.getJSON(ctx, "plant/data", params, &raw); err != nil {
		return PlantEnergy{}, err
	}

	timezone, _ := raw["timezone"].(string)
	inverter, err := c.plantInverterReading(ctx, plantID, timezone)
	if err != nil {
		return PlantEnergy{}, err
	}
	energy := PlantEnergy{Inverter: inverter, Timezone: timezone}
	for field, total := range map[string]**float64{
		"today_energy":   &energy.TodayEnergyKWh,
		"monthly_energy": &energy.MonthlyEnergyKWh,
		"yearly_energy":  &energy.YearlyEnergyKWh,
		"total_energy":   &energy.TotalEnergyKWh,
	} {
		if value, ok := parseNumber(raw[field]); ok {
			*total = &value
		}
	}
	return energy, nil
}

func (c *Client) getJSON(ctx context.Context, path string, params map[string]string, out any) error {
	return c.doJSON(ctx, http.MethodGet, apiPrefix, path, params, out)
}

func (c *Client) postJSON(ctx context.Context, path string, params map[string]string, out any) error {
	return c.doJSON(ctx, http.MethodPost, apiV4Prefix, path, params, out)
}

func (c *Client) doJSON(ctx context.Context, method, prefix, path string, params map[string]string, out any) error {
	endpoint := c.baseURL + prefix + path
	reqURL, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("parse url: %w", err)
	}
	if params != nil {
		query := reqURL.Query()
		for key, value := range params {
			query.Set(key, value)
		}
		reqURL.RawQuery = query.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, method, reqURL.String(), nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("token", c.token)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("growatt http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var wrapper struct {
		ErrorCode int             `json:"error_code"`
		ErrorMsg  string          `json:"error_msg"`
		Code      *int            `json:"code"`
		Message   string          `json:"message"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&wrapper); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	if wrapper.ErrorCode != 0 {
		return APIError{Code: wrapper.ErrorCode, Msg: wrapper.ErrorMsg}
	}
	if wrapper.Code != nil && *wrapper.Code != 0 {
		return APIError{Code: *wrapper.Code, Msg: wrapper.Message}
	}
	if err := json.Unmarshal(wrapper.Data, out); err != nil {
		return fmt.Errorf("decode data: %w", err)
	}
	return nil
}

// plantInverterReading reads the plant's one inverter. Growatt's device type 7 is the MIN family, called "min" by
// the v4 API.
func (c *Client) plantInverterReading(ctx context.Context, plantID int64, timezone string) (inverterReading, error) {
	var list struct {
		Count   int `json:"count"`
		Devices []struct {
			SN   string `json:"device_sn"`
			Type int    `json:"type"`
		} `json:"devices"`
	}
	if err := c.getJSON(ctx, "device/list", map[string]string{"plant_id": strconv.FormatInt(plantID, 10), "page": "1", "perpage": "100"}, &list); err != nil {
		return inverterReading{}, err
	}
	if list.Count != 1 || len(list.Devices) != 1 {
		return inverterReading{}, fmt.Errorf("plant must contain exactly one inverter; found %d", list.Count)
	}
	device := list.Devices[0]
	if device.Type != 7 || device.SN == "" {
		return inverterReading{}, fmt.Errorf("unsupported Growatt device type %d", device.Type)
	}

	var latest struct {
		Rows []map[string]any `json:"min"`
	}
	if err := c.postJSON(ctx, "new-api/queryLastData", map[string]string{"deviceSn": device.SN, "deviceType": "min"}, &latest); err != nil {
		return inverterReading{}, err
	}
	if len(latest.Rows) == 0 {
		return inverterReading{}, fmt.Errorf("growatt returned no reading for the inverter")
	}
	row := latest.Rows[0]
	reading, err := decodeInverterReading(row, device.SN, timezone)
	if err != nil {
		return inverterReading{}, err
	}
	var ok bool
	if reading.outputWatts, ok = parseNumber(row["pac"]); !ok {
		return inverterReading{}, fmt.Errorf("growatt inverter reading has no output power (pac)")
	}
	return reading, nil
}

// parseGrowattTimestamp reads a time that Growatt gives without an offset, in the plant's timezone.
func parseGrowattTimestamp(value any, timezone string) (time.Time, error) {
	text, ok := value.(string)
	if !ok {
		return time.Time{}, fmt.Errorf("growatt reading has no time")
	}
	location, err := plantLocation(timezone)
	if err != nil {
		return time.Time{}, err
	}
	return time.ParseInLocation(timeLayout, text, location)
}

// plantLocation understands zone names and the offsets Growatt gives, such as "GMT+1" and "GMT+5:30". Without a
// timezone it is the host's own.
func plantLocation(timezone string) (*time.Location, error) {
	if timezone == "" {
		return time.Local, nil
	}
	if offset, ok := strings.CutPrefix(strings.Replace(timezone, "UTC", "GMT", 1), "GMT"); ok && offset != "" {
		duration := offset + "h"
		if hours, minutes, ok := strings.Cut(offset, ":"); ok {
			duration = hours + "h" + minutes + "m"
		}
		if east, err := time.ParseDuration(duration); err == nil && east.Abs() < 24*time.Hour {
			return time.FixedZone(timezone, int(east.Seconds())), nil
		}
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("unknown plant timezone %q", timezone)
	}
	return location, nil
}

// parseNumber reads a number that Growatt sends either as JSON or as text. A missing, null or unreadable value is absent.
func parseNumber(value any) (float64, bool) {
	number, ok := value.(float64)
	if text, isText := value.(string); isText {
		parsed, err := strconv.ParseFloat(text, 64)
		number, ok = parsed, err == nil
	}
	return number, ok && !math.IsNaN(number) && !math.IsInf(number, 0)
}
