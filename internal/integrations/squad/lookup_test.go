package squad

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLookupIncomingVirtualAccountTransaction(
	t *testing.T,
) {
	const valid = `{
        "status":200,
        "success":true,
        "data":{
            "count":1,
            "rows":[{
                "transaction_reference":"REF-LOOKUP-001",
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
		name    string
		body    string
		wantErr error
	}{
		{
			name: "valid incoming transaction",
			body: valid,
		},
		{
			name: "missing transaction",
			body: `{
                "status":200,
                "success":true,
                "data":{"count":0,"rows":[]}
            }`,
			wantErr: ErrVirtualLookupMissing,
		},
		{
			name: "ambiguous transaction count",
			body: strings.Replace(
				valid, `"count":1`, `"count":2`, 1,
			),
			wantErr: ErrVirtualLookupAmbiguous,
		},
		{
			name: "inconsistent transaction count",
			body: strings.Replace(
				valid, `"count":1`, `"count":0`, 1,
			),
			wantErr: ErrVirtualLookupAmbiguous,
		},
		{
			name: "wrong transaction reference",
			body: strings.Replace(
				valid, "REF-LOOKUP-001", "OTHERREF", 1,
			),
			wantErr: ErrVirtualLookupInvalid,
		},
		{
			name: "missing customer identifier",
			body: strings.Replace(
				valid, "TESTCUSTOMER001", "", 1,
			),
			wantErr: ErrVirtualLookupInvalid,
		},
		{
			name: "invalid receiving account",
			body: strings.Replace(
				valid, "1234567890", "123456789A", 1,
			),
			wantErr: ErrVirtualLookupInvalid,
		},
		{
			name: "unsupported currency",
			body: strings.Replace(
				valid, `"NGN"`, `"USD"`, 1,
			),
			wantErr: ErrVirtualLookupInvalid,
		},
		{
			name: "outgoing debit",
			body: strings.Replace(
				valid, `"C"`, `"D"`, 1,
			),
			wantErr: ErrVirtualLookupInvalid,
		},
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

			calls := 0

			client.http.Transport = verificationTransport(
				func(req *http.Request) (*http.Response, error) {

					calls++

					if req.Method != http.MethodGet ||
						req.URL.Path !=
							"/virtual-account/merchant/transactions/all" ||
						req.URL.Query().Get(
							"transactionReference",
						) != "REF-LOOKUP-001" {

						t.Fatal("Incorrect provider lookup request")
					}

					return &http.Response{
						StatusCode: 200,
						Body: io.NopCloser(
							strings.NewReader(tt.body),
						),
					}, nil
				},
			)

			result, err :=
				client.LookupIncomingVirtualAccountTransaction(
					context.Background(),
					"REF-LOOKUP-001",
				)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"Expected %v, got %v",
					tt.wantErr,
					err,
				)
			}

			if calls != 1 {
				t.Fatal("Incorrect provider call count")
			}

			if tt.wantErr == nil &&
				(result.Reference != "REF-LOOKUP-001" ||
					result.Customer.Identifier !=
						"TESTCUSTOMER001" ||
					result.VirtualAccountNumber !=
						"1234567890" ||
					result.MerchantSettlementDate != nil) {

				t.Fatal("Incorrect provider transaction")
			}
		})
	}
}

func TestLookupRejectsInvalidReference(t *testing.T) {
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
			t.Fatal("Invalid reference reached provider")
			return nil, nil
		},
	)

	for _, reference := range []string{
		"",
		"REF WITH SPACES",
		"REF/INVALID",
		"REF?INVALID",
		strings.Repeat("A", 256),
	} {
		_, err := client.LookupIncomingVirtualAccountTransaction(
			context.Background(),
			reference,
		)

		if !errors.Is(err, ErrVirtualLookupInvalid) {
			t.Fatalf("Unexpected validation result: %v", err)
		}
	}
}
