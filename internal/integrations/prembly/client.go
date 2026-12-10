package prembly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const BaseURL = "https://api.prembly.com"

type Client struct {
	baseURL    string
	secretKey  string
	httpClient *http.Client
}

type FaceMatchData struct {
	Status       *bool    `json:"status"`
	Message      string   `json:"message"`
	ResponseCode string   `json:"response_code"`
	Confidence   *float64 `json:"confidence"`
}

type VerificationResponse struct {
	FaceData *FaceMatchData `json:"face_data"`

	Data struct {
		Confidence           *float64       `json:"confidence"`
		ConfidencePercentage *float64       `json:"confidence_in_percentage"`
		FaceData             *FaceMatchData `json:"face_data"`
	} `json:"data"`

	Verification struct {
		Status    string `json:"status"`
		Reference string `json:"reference"`
		ID        string `json:"verification_id"`
	} `json:"verification"`

	Status         bool   `json:"status"`
	ResponseCode   string `json:"response_code"`
	Message        string `json:"message"`
	VerificationID string `json:"verification_id"`
	Sandbox        bool   `json:"-"`
}

type APIError struct {
	StatusCode   int
	ResponseCode string
}

func (e *APIError) Error() string {
	return fmt.Sprintf(
		"Prembly request failed: HTTP %d",
		e.StatusCode,
	)
}

func NewClient(
	baseURL, secretKey, mode string,
) (*Client, error) {

	if mode != "sandbox" {
		return nil, errors.New(
			"only sandbox mode is currently supported",
		)
	}

	if !strings.HasPrefix(secretKey, "test_sk_") {
		return nil, errors.New(
			"valid Prembly sandbox key required",
		)
	}

	baseURL = strings.TrimRight(baseURL, "/")

	if baseURL != BaseURL {
		return nil, errors.New(
			"invalid Prembly API base URL",
		)
	}

	return &Client{
		baseURL:   baseURL,
		secretKey: secretKey,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(
				req *http.Request,
				via []*http.Request,
			) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *Client) request(
	ctx context.Context,
	path string,
	payload any,
) (*VerificationResponse, error) {

	body, err := json.Marshal(payload)

	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+path,
		bytes.NewReader(body),
	)

	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-API-Key", c.secretKey)

	resp, err := c.httpClient.Do(req)

	if err != nil {
		return nil, errors.New(
			"Prembly provider unavailable",
		)
	}

	defer resp.Body.Close()

	data, err := io.ReadAll(
		io.LimitReader(resp.Body, 2*1024*1024+1),
	)

	if err != nil {
		return nil, errors.New(
			"unable to read provider response",
		)
	}

	if len(data) > 2*1024*1024 {
		return nil, errors.New(
			"provider response exceeds size limit",
		)
	}

	var result VerificationResponse

	decodeErr := json.Unmarshal(data, &result)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{
			StatusCode:   resp.StatusCode,
			ResponseCode: result.ResponseCode,
		}
	}

	if decodeErr != nil {
		return nil, errors.New(
			"invalid provider response",
		)
	}

	if result.ResponseCode == "" {
		return nil, errors.New(
			"missing verification response code",
		)
	}

	result.Sandbox = true

	return &result, nil
}

func (r *VerificationResponse) Successful() bool {
	return r.Status && r.ResponseCode == "00"
}
