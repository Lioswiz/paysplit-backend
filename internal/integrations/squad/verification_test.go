package squad

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type verificationTransport func(
	*http.Request,
) (*http.Response, error)

func (f verificationTransport) RoundTrip(
	r *http.Request,
) (*http.Response, error) {
	return f(r)
}

func TestVerifyVirtualAccountTransaction(t *testing.T) {
	const valid = `{
		"status":200,
		"success":true,
		"data":{
			"count":1,
			"rows":[{
				"transaction_reference":"TESTREF001",
				"virtual_account_number":"1234567890",
				"principal_amount":"100000.00",
				"settled_amount":"99750.00",
				"fee_charged":"250.00",
				"currency":"NGN",
				"transaction_indicator":"C",
				"merchant_settlement_date":null,
				"customer":{
					"customer_identifier":"TESTCUSTOMER001"
				}
			}]
		}
	}`

	tests := []struct {
		name  string
		body  string
		valid bool
	}{
		{"valid transaction", valid, true},
		{"wrong reference", strings.Replace(
			valid, "TESTREF001", "OTHERREF", 1,
		), false},
		{"wrong customer", strings.Replace(
			valid, "TESTCUSTOMER001", "OTHERCUSTOMER", 1,
		), false},
		{"wrong account", strings.Replace(
			valid, "1234567890", "0987654321", 1,
		), false},
		{"wrong currency", strings.Replace(
			valid, `"NGN"`, `"USD"`, 1,
		), false},
		{"debit transaction", strings.Replace(
			valid, `"C"`, `"D"`, 1,
		), false},
		{"ambiguous reference", strings.Replace(
			valid, `"count":1`, `"count":2`, 1,
		), false},
		{"provider failure",
			`{"status":500,"success":false,"data":{}}`,
			false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClient(
				"sandbox",
				SandboxBaseURL,
				"sandbox_sk_unit_test",
			)

			if err != nil {
				t.Fatal(err)
			}

			client.http.Transport = verificationTransport(
				func(req *http.Request) (*http.Response, error) {
					if req.URL.Path !=
						"/virtual-account/merchant/transactions/all" {
						t.Fatal("Incorrect provider endpoint")
					}

					if req.URL.Query().Get(
						"transactionReference",
					) != "TESTREF001" {
						t.Fatal("Incorrect transaction reference")
					}

					return &http.Response{
						StatusCode: 200,
						Body: io.NopCloser(
							strings.NewReader(tt.body),
						),
					}, nil
				},
			)

			result, err := client.VerifyVirtualAccountTransaction(
				context.Background(),
				"TESTREF001",
				"TESTCUSTOMER001",
				"1234567890",
			)

			if (err == nil) != tt.valid {
				t.Fatalf("Unexpected verification result: %v", err)
			}

			if tt.valid &&
				result.MerchantSettlementDate != nil {
				t.Fatal("Unsettled transaction incorrectly marked settled")
			}
		})
	}
}
