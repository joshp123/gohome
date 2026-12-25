package weheat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	weheatapi "github.com/joshp123/weheat-golang"

	"github.com/joshp123/gohome/internal/oauth"
	configv1 "github.com/joshp123/gohome/proto/gen/config/v1"
	weheatv1 "github.com/joshp123/gohome/proto/gen/plugins/weheat/v1"
)

// Third-party clients must use this prefix; the API refuses /api/v1 without it.
const apiBaseURL = "https://api.weheat.nl/third_party"

// Client reads Weheat's third-party API.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

func NewClient(decl oauth.Declaration, oauthCfg *configv1.OAuthConfig) (*Client, error) {
	manager, err := oauth.StartManager(decl, "", oauthCfg)
	if err != nil {
		return nil, err
	}
	return &Client{baseURL: apiBaseURL, httpClient: manager.HTTPClient(&http.Client{})}, nil
}

func (c *Client) ListHeatPumps(ctx context.Context, state *int32) ([]weheatapi.ReadAllHeatPump, error) {
	query := url.Values{}
	if state != nil {
		query.Set("State", strconv.Itoa(int(*state)))
	}
	page, err := readJSON[weheatapi.ReadAllHeatPumpPagedResponse](ctx, c, "/api/v1/heat-pumps", query)
	return page.Data, err
}

func (c *Client) LatestLog(ctx context.Context, id string) (*latestLog, error) {
	entry, err := readJSON[latestLog](ctx, c, "/api/v1/heat-pumps/"+url.PathEscape(id)+"/logs/latest", nil)
	return &entry, err
}

func (c *Client) LogViews(ctx context.Context, id string, query *weheatv1.HistoryQuery) ([]json.RawMessage, error) {
	return readJSON[[]json.RawMessage](ctx, c, "/api/v1/heat-pumps/"+url.PathEscape(id)+"/logs", historyValues(query))
}

func (c *Client) EnergyTotals(ctx context.Context, id string) (*energyTotals, error) {
	totals, err := readJSON[energyTotals](ctx, c, "/api/v1/energy-logs/"+url.PathEscape(id)+"/total", nil)
	return &totals, err
}

func (c *Client) EnergyLogs(ctx context.Context, id string, query *weheatv1.HistoryQuery) ([]energyLog, error) {
	return readJSON[[]energyLog](ctx, c, "/api/v1/energy-logs/"+url.PathEscape(id), historyValues(query))
}

func historyValues(query *weheatv1.HistoryQuery) url.Values {
	values := url.Values{"interval": {query.GetInterval()}}
	if start := query.GetStartTime(); start != nil {
		values.Set("startTime", start.AsTime().Format(time.RFC3339))
	}
	if end := query.GetEndTime(); end != nil {
		values.Set("endTime", end.AsTime().Format(time.RFC3339))
	}
	return values
}

// readJSON decodes into gohome's own types: the vendor library drops newer fields and turns absent
// readings into zeroes.
func readJSON[T any](ctx context.Context, c *Client, path string, query url.Values) (T, error) {
	var out T
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return out, err
	}
	req.URL.RawQuery = query.Encode()
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("weheat read %s: HTTP %d", path, resp.StatusCode)
	}
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out, err
}
