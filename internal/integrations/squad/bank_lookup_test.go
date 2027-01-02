package squad

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type bankLookupTestTransport func(
	*http.Request,
) (*http.Response, error)

func (f bankLookupTestTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	return f(req)
}

func newBankLookupTestClient(
	t *testing.T,
	transport bankLookupTestTransport,
) *Client {
	t.Helper()

	client, err := NewClient(
		"sandbox",
		SandboxBaseURL,
		"sandbox_sk_synthetic_test",
	)

	if err != nil {
		t.Fatal(err)
	}

	client.http.Transport = transport

	return client
}

func bankLookupTestResponse(
	status int,
	body string,
) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestBankLookupSuccess(t *testing.T) {

	calls := 0

	client := newBankLookupTestClient(
		t,
		func(req *http.Request) (*http.Response, error) {

			calls++

			if req.Method != http.MethodPost {
				t.Fatal("Incorrect HTTP method")
			}

			if req.URL.String() !=
				SandboxBaseURL+"/payout/account/lookup" {
				t.Fatal("Incorrect lookup endpoint")
			}

			if req.Header.Get("Authorization") !=
				"Bearer sandbox_sk_synthetic_test" {
				t.Fatal("Incorrect authorization header")
			}

			if req.Header.Get("Content-Type") !=
				"application/json" {
				t.Fatal("Incorrect content type")
			}

			var payload map[string]string

			if err := json.NewDecoder(req.Body).
				Decode(&payload); err != nil {
				t.Fatal(err)
			}

			if len(payload) != 2 {
				t.Fatal("Unexpected request fields")
			}

			if payload["bank_code"] != "000013" {
				t.Fatal("Bank code changed")
			}

			if payload["account_number"] != "0123456789" {
				t.Fatal("Account number changed")
			}

			return bankLookupTestResponse(200, `{
                "status": 200,
                "success": true,
                "data": {
                    "account_number": "0123456789",
                    "account_name": "TEST BENEFICIARY"
                }
            }`), nil
		},
	)

	result, err := client.LookupBankAccount(
		context.Background(),
		"000013",
		"0123456789",
	)

	if err != nil {
		t.Fatal(err)
	}

	if calls != 1 {
		t.Fatal("Expected exactly one lookup")
	}

	if result.BankCode != "000013" ||
		result.AccountNumber != "0123456789" ||
		result.AccountName != "TEST BENEFICIARY" {
		t.Fatal("Incorrect bank lookup result")
	}

	t.Log("PASS: Bank lookup successful")
	t.Log("PASS: Leading zeros preserved")
	t.Log("PASS: Correct request authentication")
}

func TestBankLookupInvalidInput(t *testing.T) {

	client := newBankLookupTestClient(
		t,
		func(req *http.Request) (*http.Response, error) {
			t.Fatal("Invalid input reached HTTP transport")
			return nil, errors.New("unexpected request")
		},
	)

	cases := []struct {
		name    string
		bank    string
		account string
	}{
		{"empty_bank", "", "0123456789"},
		{"short_bank", "013", "0123456789"},
		{"long_bank", "0000013", "0123456789"},
		{"alphabetic_bank", "00001A", "0123456789"},
		{"bank_spaces", " 000013", "0123456789"},
		{"empty_account", "000013", ""},
		{"short_account", "000013", "123456789"},
		{"long_account", "000013", "01234567890"},
		{"alphabetic_account", "000013", "012345678A"},
		{"account_spaces", "000013", "0123456789 "},
		{"negative_account", "000013", "-123456789"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			result, err := client.LookupBankAccount(
				context.Background(),
				tc.bank,
				tc.account,
			)

			if !errors.Is(err, ErrInvalidBankDetails) {
				t.Fatalf("Expected invalid bank details, got %v", err)
			}

			if result != (BankAccountLookup{}) {
				t.Fatal("Invalid request returned account details")
			}
		})
	}
}

func TestBankLookupInvalidResponses(t *testing.T) {

	cases := []struct {
		name     string
		body     string
		expected error
	}{
		{
			"account_mismatch",
			`{"status":200,"success":true,"data":{
                "account_number":"9876543210",
                "account_name":"TEST BENEFICIARY"
            }}`,
			ErrBankLookupMismatch,
		},
		{
			"missing_account_number",
			`{"status":200,"success":true,"data":{
                "account_name":"TEST BENEFICIARY"
            }}`,
			ErrInvalidBankLookupResponse,
		},
		{
			"missing_account_name",
			`{"status":200,"success":true,"data":{
                "account_number":"0123456789"
            }}`,
			ErrInvalidBankLookupResponse,
		},
		{
			"blank_account_name",
			`{"status":200,"success":true,"data":{
                "account_number":"0123456789",
                "account_name":"   "
            }}`,
			ErrInvalidBankLookupResponse,
		},
		{
			"numeric_account_name",
			`{"status":200,"success":true,"data":{
                "account_number":"0123456789",
                "account_name":"123456789"
            }}`,
			ErrInvalidBankLookupResponse,
		},
		{
			"control_character",
			`{"status":200,"success":true,"data":{
                "account_number":"0123456789",
                "account_name":"TEST\nBENEFICIARY"
            }}`,
			ErrInvalidBankLookupResponse,
		},
		{
			"provider_rejected",
			`{"status":400,"success":false,"data":null}`,
			ErrBankLookupUnavailable,
		},
		{
			"contradictory_status",
			`{"status":500,"success":true,"data":{}}`,
			ErrBankLookupUnavailable,
		},
		{
			"missing_status",
			`{"success":true,"data":{}}`,
			ErrBankLookupUnavailable,
		},
		{
			"null_data",
			`{"status":200,"success":true,"data":null}`,
			ErrInvalidBankLookupResponse,
		},
		{
			"malformed_json",
			`{"status":`,
			ErrInvalidBankLookupResponse,
		},
		{
			"empty_response",
			"",
			ErrInvalidBankLookupResponse,
		},
		{
			"oversized_response",
			strings.Repeat("x", maxResponseSize+1),
			ErrInvalidBankLookupResponse,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			client := newBankLookupTestClient(
				t,
				func(req *http.Request) (*http.Response, error) {
					return bankLookupTestResponse(
						200,
						tc.body,
					), nil
				},
			)

			result, err := client.LookupBankAccount(
				context.Background(),
				"000013",
				"0123456789",
			)

			if !errors.Is(err, tc.expected) {
				t.Fatalf(
					"Expected %v, got %v",
					tc.expected,
					err,
				)
			}

			if result != (BankAccountLookup{}) {
				t.Fatal("Rejected response returned account details")
			}
		})
	}
}

func TestBankLookupHTTPFailures(t *testing.T) {

	statuses := []int{
		301, 400, 401, 403, 404,
		429, 500, 502, 503, 504,
	}

	for _, status := range statuses {

		t.Run(fmt.Sprintf("HTTP_%d", status), func(t *testing.T) {

			calls := 0

			client := newBankLookupTestClient(
				t,
				func(req *http.Request) (*http.Response, error) {

					calls++

					response := bankLookupTestResponse(
						status,
						`{"message":"PRIVATE_PROVIDER_INFORMATION"}`,
					)

					if status == 301 {
						response.Header.Set(
							"Location",
							"https://example.invalid/redirect",
						)
					}

					return response, nil
				},
			)

			result, err := client.LookupBankAccount(
				context.Background(),
				"000013",
				"0123456789",
			)

			var apiErr *APIError

			if !errors.As(err, &apiErr) {
				t.Fatalf("Expected APIError, got %v", err)
			}

			if apiErr.StatusCode != status {
				t.Fatal("Incorrect HTTP status")
			}

			if calls != 1 {
				t.Fatal("Unexpected retry or redirect")
			}

			if strings.Contains(
				err.Error(),
				"PRIVATE_PROVIDER_INFORMATION",
			) {
				t.Fatal("Provider response leaked through error")
			}

			if result != (BankAccountLookup{}) {
				t.Fatal("HTTP failure returned account details")
			}
		})
	}
}

func TestBankLookupTransportFailure(t *testing.T) {

	client := newBankLookupTestClient(
		t,
		func(req *http.Request) (*http.Response, error) {
			return nil, errors.New(
				"PRIVATE_TRANSPORT_INFORMATION",
			)
		},
	)

	result, err := client.LookupBankAccount(
		context.Background(),
		"000013",
		"0123456789",
	)

	if !errors.Is(err, ErrBankLookupUnavailable) {
		t.Fatalf("Unexpected transport error: %v", err)
	}

	if strings.Contains(
		err.Error(),
		"PRIVATE_TRANSPORT_INFORMATION",
	) {
		t.Fatal("Transport information leaked")
	}

	if result != (BankAccountLookup{}) {
		t.Fatal("Transport failure returned account details")
	}
}

func TestBankLookupCancelledContext(t *testing.T) {

	client := newBankLookupTestClient(
		t,
		func(req *http.Request) (*http.Response, error) {
			t.Fatal("Cancelled request reached transport")
			return nil, errors.New("unexpected request")
		},
	)

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	cancel()

	_, err := client.LookupBankAccount(
		ctx,
		"000013",
		"0123456789",
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Expected cancellation, got %v", err)
	}
}

func TestBankLookupUnsafeConfiguration(t *testing.T) {

	cases := []struct {
		name   string
		change func(*Client)
	}{
		{
			"wrong_base_url",
			func(c *Client) {
				c.baseURL = "https://example.invalid"
			},
		},
		{
			"missing_secret",
			func(c *Client) {
				c.secretKey = ""
			},
		},
		{
			"live_secret",
			func(c *Client) {
				c.secretKey = "live_sk_synthetic_test"
			},
		},
		{
			"missing_http_client",
			func(c *Client) {
				c.http = nil
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			client := newBankLookupTestClient(
				t,
				func(req *http.Request) (*http.Response, error) {
					t.Fatal("Unsafe configuration reached transport")
					return nil, errors.New("unexpected request")
				},
			)

			tc.change(client)

			_, err := client.LookupBankAccount(
				context.Background(),
				"000013",
				"0123456789",
			)

			if !errors.Is(err, ErrBankLookupUnavailable) {
				t.Fatalf("Unsafe configuration accepted: %v", err)
			}
		})
	}

	var client *Client

	_, err := client.LookupBankAccount(
		context.Background(),
		"000013",
		"0123456789",
	)

	if !errors.Is(err, ErrBankLookupUnavailable) {
		t.Fatal("Nil client was not rejected safely")
	}
}
