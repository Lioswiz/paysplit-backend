package squad

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type bankDiagnosticTransport struct {
	base http.RoundTripper
	t    *testing.T
}

func (d bankDiagnosticTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {

	response, err := d.base.RoundTrip(req)

	if err != nil {
		return nil, err
	}

	if response.StatusCode >= 200 &&
		response.StatusCode < 300 {
		return response, nil
	}

	d.t.Logf(
		"Diagnostic HTTP status: %d",
		response.StatusCode,
	)

	const limit = 32 * 1024

	raw, readErr := io.ReadAll(
		io.LimitReader(response.Body, limit+1),
	)

	response.Body.Close()

	response.Body = io.NopCloser(
		bytes.NewReader(raw),
	)

	if readErr != nil {
		d.t.Log("Diagnostic: response read failed")
		return response, nil
	}

	if len(raw) > limit {
		d.t.Log("Diagnostic: oversized error response")
		return response, nil
	}

	if len(raw) == 0 {
		d.t.Log("Diagnostic: empty error response")
		return response, nil
	}

	d.t.Logf(
		"Diagnostic response size: %d bytes",
		len(raw),
	)

	var result map[string]json.RawMessage

	if err := json.Unmarshal(raw, &result); err != nil {
		d.t.Log("Diagnostic: non-JSON error response")
		return response, nil
	}

	d.t.Log("Diagnostic: JSON error response received")

	fields := []string{
		"status",
		"success",
		"message",
		"error",
		"errors",
		"data",
		"code",
		"error_code",
		"response_code",
		"description",
	}

	for _, field := range fields {

		value, exists := result[field]

		if !exists {
			continue
		}

		d.t.Logf(
			"Diagnostic field present: %s",
			field,
		)

		if field == "status" {
			var status int

			if json.Unmarshal(value, &status) == nil &&
				status >= 100 && status <= 599 {
				d.t.Logf(
					"Diagnostic provider status: %d",
					status,
				)
			}
		}

		if field == "success" {
			var success bool

			if string(value) != "null" &&
				json.Unmarshal(value, &success) == nil {
				d.t.Logf(
					"Diagnostic provider success: %t",
					success,
				)
			}
		}
	}

	message := strings.ToLower(string(raw))

	categories := []struct {
		keyword  string
		category string
	}{
		{"bank_code", "BANK_CODE_FIELD"},
		{"bank code", "BANK_CODE_REFERENCE"},
		{"account_number", "ACCOUNT_NUMBER_FIELD"},
		{"account number", "ACCOUNT_NUMBER_REFERENCE"},
		{"invalid bank", "INVALID_BANK"},
		{"invalid account", "INVALID_ACCOUNT"},
		{"not found", "RECORD_NOT_FOUND"},
		{"not supported", "UNSUPPORTED_OPERATION"},
		{"unsupported", "UNSUPPORTED_OPERATION"},
		{"required", "REQUIRED_FIELD"},
		{"missing", "MISSING_FIELD"},
		{"validation", "VALIDATION_ERROR"},
		{"kyc", "KYC_REFERENCE"},
		{"merchant", "MERCHANT_REFERENCE"},
		{"permission", "PERMISSION_REFERENCE"},
		{"unauthorized", "AUTHORIZATION_ERROR"},
		{"not authorized", "AUTHORIZATION_ERROR"},
		{"not enabled", "SERVICE_NOT_ENABLED"},
		{"not activated", "SERVICE_NOT_ACTIVATED"},
		{"not allowed", "OPERATION_NOT_ALLOWED"},
		{"restricted", "RESTRICTION_REFERENCE"},
		{"insufficient", "INSUFFICIENT_FUNDS_OR_LIMIT"},
		{"balance", "BALANCE_REFERENCE"},
		{"sandbox", "SANDBOX_REFERENCE"},
		{"timeout", "PROVIDER_TIMEOUT"},
		{"unavailable", "SERVICE_UNAVAILABLE"},
		{"name enquiry", "NAME_ENQUIRY_REFERENCE"},
		{"lookup", "LOOKUP_REFERENCE"},
		{"ip address", "IP_ADDRESS_REFERENCE"},
		{"whitelist", "WHITELIST_REFERENCE"},
		{"failed", "PROVIDER_FAILURE"},
		{"bad request", "BAD_REQUEST"},
	}

	matched := false

	for _, item := range categories {
		if strings.Contains(message, item.keyword) {
			d.t.Logf(
				"Diagnostic category: %s",
				item.category,
			)
			matched = true
		}
	}

	if !matched {
		d.t.Log("Diagnostic category: UNCLASSIFIED")
	}

	return response, nil
}
