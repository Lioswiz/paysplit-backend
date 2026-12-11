package squad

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

const SandboxBaseURL = "https://sandbox-api-d.squadco.com"

const maxResponseSize = 2 * 1024 * 1024

type Client struct {
	baseURL   string
	secretKey string
	http      *http.Client
}

type APIError struct {
	StatusCode int
}

func (e *APIError) Error() string {
	return fmt.Sprintf(
		"squad provider request failed (HTTP %d)",
		e.StatusCode,
	)
}

type envelope struct {
	Status  int             `json:"status"`
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
}

type VirtualAccount struct {
	BankCode             string `json:"bank_code"`
	VirtualAccountNumber string `json:"virtual_account_number"`
	CustomerIdentifier   string `json:"customer_identifier"`
	FirstName            string `json:"first_name"`
	LastName             string `json:"last_name"`
}

type Transaction struct {
	Reference              string          `json:"transaction_reference"`
	VirtualAccountNumber   string          `json:"virtual_account_number"`
	PrincipalAmount        string          `json:"principal_amount"`
	SettledAmount          string          `json:"settled_amount"`
	FeeCharged             string          `json:"fee_charged"`
	Currency               string          `json:"currency"`
	TransactionIndicator   string          `json:"transaction_indicator"`
	TransactionDate        string          `json:"transaction_date"`
	MerchantSettlementDate *string         `json:"merchant_settlement_date"`
	FrozenTransaction      json.RawMessage `json:"frozen_transaction"`

	Customer struct {
		Identifier string `json:"customer_identifier"`
	} `json:"customer"`
}

func NewClient(
	mode string,
	baseURL string,
	secretKey string,
) (*Client, error) {
	if mode != "sandbox" {
		return nil, errors.New(
			"only squad sandbox mode is permitted",
		)
	}

	baseURL = strings.TrimRight(
		strings.TrimSpace(baseURL), "/",
	)

	if baseURL != SandboxBaseURL {
		return nil, errors.New(
			"invalid squad sandbox base URL",
		)
	}

	secretKey = strings.TrimSpace(secretKey)

	if !strings.HasPrefix(secretKey, "sandbox_sk_") ||
		len(secretKey) <= len("sandbox_sk_") {
		return nil, errors.New(
			"valid squad sandbox secret key required",
		)
	}

	return &Client{
		baseURL:   baseURL,
		secretKey: secretKey,
		http: &http.Client{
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

func validIdentifier(value string) bool {
	if len(value) < 1 || len(value) > 100 {
		return false
	}

	for _, c := range value {
		if !(c >= 'a' && c <= 'z') &&
			!(c >= 'A' && c <= 'Z') &&
			!(c >= '0' && c <= '9') {
			return false
		}
	}

	return true
}

func (c *Client) get(
	ctx context.Context,
	path string,
	target any,
) error {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		c.baseURL+path,
		nil,
	)

	if err != nil {
		return errors.New("unable to create squad request")
	}

	req.Header.Set(
		"Authorization",
		"Bearer "+c.secretKey,
	)

	req.Header.Set("Accept", "application/json")

	response, err := c.http.Do(req)

	if err != nil {
		return errors.New("squad connection failed")
	}

	defer response.Body.Close()

	if response.StatusCode < 200 ||
		response.StatusCode >= 300 {
		return &APIError{
			StatusCode: response.StatusCode,
		}
	}

	raw, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			maxResponseSize+1,
		),
	)

	if err != nil || len(raw) > maxResponseSize {
		return errors.New("invalid squad response size")
	}

	var result envelope

	if err := json.Unmarshal(raw, &result); err != nil {
		return errors.New("invalid squad JSON response")
	}

	if !result.Success {
		return &APIError{
			StatusCode: response.StatusCode,
		}
	}

	if result.Status != 0 &&
		(result.Status < 200 || result.Status >= 300) {
		return &APIError{
			StatusCode: result.Status,
		}
	}

	if len(result.Data) == 0 ||
		string(result.Data) == "null" {
		return errors.New("missing squad response data")
	}

	if err := json.Unmarshal(
		result.Data,
		target,
	); err != nil {
		return errors.New("invalid squad response data")
	}

	return nil
}

func (c *Client) GetVirtualAccount(
	ctx context.Context,
	customerIdentifier string,
) (VirtualAccount, error) {
	var result VirtualAccount

	if !validIdentifier(customerIdentifier) {
		return result, errors.New(
			"invalid customer identifier",
		)
	}

	err := c.get(
		ctx,
		"/virtual-account/"+
			url.PathEscape(customerIdentifier),
		&result,
	)

	if err != nil {
		return VirtualAccount{}, err
	}

	if result.CustomerIdentifier != customerIdentifier ||
		len(result.VirtualAccountNumber) != 10 ||
		result.BankCode == "" {
		return VirtualAccount{}, errors.New(
			"invalid virtual account identity",
		)
	}

	for _, digit := range result.VirtualAccountNumber {
		if digit < '0' || digit > '9' {
			return VirtualAccount{}, errors.New(
				"invalid virtual account number",
			)
		}
	}

	return result, nil
}

func (c *Client) ListCustomerTransactions(
	ctx context.Context,
	customerIdentifier string,
) ([]Transaction, error) {
	result := make([]Transaction, 0)

	if !validIdentifier(customerIdentifier) {
		return nil, errors.New(
			"invalid customer identifier",
		)
	}

	err := c.get(
		ctx,
		"/virtual-account/customer/transactions/"+
			url.PathEscape(customerIdentifier),
		&result,
	)

	if err != nil {
		return nil, err
	}

	return result, nil
}
