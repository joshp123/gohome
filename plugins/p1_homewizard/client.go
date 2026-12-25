package p1_homewizard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const requestTimeout = 10 * time.Second

type Client struct {
	baseURL    string
	httpClient *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), httpClient: &http.Client{Timeout: requestTimeout}}
}

func (c *Client) Info(ctx context.Context) (Info, error) {
	var info Info
	err := c.getJSON(ctx, "/api", &info)
	return info, err
}

func (c *Client) Data(ctx context.Context) (Data, error) {
	var data Data
	err := c.getJSON(ctx, "/api/v1/data", &data)
	return data, err
}

func (c *Client) RawData(ctx context.Context) ([]byte, error) {
	return c.getBytes(ctx, "/api/v1/data")
}

func (c *Client) Telegram(ctx context.Context) (string, error) {
	telegram, err := c.getBytes(ctx, "/api/v1/telegram")
	return string(telegram), err
}

// TelegramMetrics reads what only the raw telegram carries.
func (c *Client) TelegramMetrics(ctx context.Context) (TelegramMetrics, error) {
	telegram, err := c.Telegram(ctx)
	if err != nil {
		return TelegramMetrics{}, err
	}
	metrics, ok := ParseTelegram(telegram)
	if !ok {
		return TelegramMetrics{}, errors.New("the telegram has no reading this plugin knows")
	}
	return metrics, nil
}

func (c *Client) getJSON(ctx context.Context, path string, dest any) error {
	bytes, err := c.getBytes(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(bytes, dest); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func (c *Client) getBytes(ctx context.Context, path string) ([]byte, error) {
	endpoint, err := url.JoinPath(c.baseURL, path)
	if err != nil {
		return nil, fmt.Errorf("build url: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", endpoint, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("request %s: %s", endpoint, strings.TrimSpace(string(payload)))
	}

	return payload, nil
}
