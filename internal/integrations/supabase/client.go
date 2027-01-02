package supabase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

type APIError struct {
	StatusCode int
}

func (e *APIError) Error() string {
	return "Supabase authentication request failed"
}

func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

func (c *Client) Request(
	ctx context.Context,
	method string,
	path string,
	accessToken string,
	payload any,
) (json.RawMessage, error) {

	if c.baseURL == "" || c.apiKey == "" {
		return nil, errors.New(
			"Supabase credentials are missing",
		)
	}

	var body io.Reader

	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}

		body = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		method,
		c.baseURL+"/auth/v1"+path,
		body,
	)

	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.apiKey)

	if accessToken != "" {
		req.Header.Set(
			"Authorization",
			"Bearer "+accessToken,
		)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, errors.New(
			"authentication provider unavailable",
		)
	}

	defer resp.Body.Close()

	data, err := io.ReadAll(
		io.LimitReader(resp.Body, 1024*1024),
	)

	if err != nil {
		return nil, err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{
			StatusCode: resp.StatusCode,
		}
	}

	return json.RawMessage(data), nil
}
