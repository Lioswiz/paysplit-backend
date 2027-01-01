package webhook

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"strings"
	"testing"
)

func TestSquadV2Authenticator(t *testing.T) {
	const secret = "sandbox_sk_synthetic_test_only"

	const payload = `{
        "version":"v2",
        "transaction_reference":"REF-TEST-001",
        "virtual_account_number":"0123456789",
        "currency":"NGN",
        "principal_amount":"600000.00",
        "settled_amount":"599750.00",
        "customer_identifier":"PAYSPLITTEST001",
        "transaction_indicator":"C"
    }`

	const signed = "REF-TEST-001|0123456789|NGN|600000.00|599750.00|PAYSPLITTEST001"

	sign := func(message string) string {
		mac := hmac.New(
			sha512.New,
			[]byte(secret),
		)

		_, _ = mac.Write([]byte(message))

		return hex.EncodeToString(mac.Sum(nil))
	}

	signature := sign(signed)

	authenticate, err := NewSquadV2Authenticator(
		secret,
	)

	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		payload   string
		signature string
		wantErr   bool
	}{
		{
			name:      "valid V2 notification",
			payload:   payload,
			signature: signature,
		},
		{
			name:      "uppercase signature",
			payload:   payload,
			signature: strings.ToUpper(signature),
		},
		{
			name:    "missing signature",
			payload: payload,
			wantErr: true,
		},
		{
			name:      "incorrect signature",
			payload:   payload,
			signature: strings.Repeat("0", 128),
			wantErr:   true,
		},
		{
			name: "modified payment reference",
			payload: strings.Replace(
				payload,
				"REF-TEST-001",
				"REF-TEST-002",
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name: "modified account number",
			payload: strings.Replace(
				payload,
				"0123456789",
				"9876543210",
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name: "modified principal amount",
			payload: strings.Replace(
				payload,
				"600000.00",
				"900000.00",
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name: "modified settled amount",
			payload: strings.Replace(
				payload,
				"599750.00",
				"699750.00",
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name: "modified customer identifier",
			payload: strings.Replace(
				payload,
				"PAYSPLITTEST001",
				"PAYSPLITTEST002",
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name: "unsupported currency",
			payload: strings.Replace(
				payload,
				"NGN",
				"USD",
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name:      "full body signature rejected",
			payload:   payload,
			signature: sign(payload),
			wantErr:   true,
		},
		{
			name: "unsupported V3 notification",
			payload: strings.Replace(
				payload,
				`"v2"`,
				`"v3"`,
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name: "unsupported V1 notification",
			payload: strings.Replace(
				payload,
				`"v2"`,
				`"v1"`,
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name: "duplicate transaction reference",
			payload: strings.Replace(
				payload,
				"{",
				`{"transaction_reference":"REF-TEST-001",`,
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name: "case ambiguous duplicate field",
			payload: strings.Replace(
				payload,
				"{",
				`{"TRANSACTION_REFERENCE":"REF-TEST-001",`,
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name:      "trailing JSON object",
			payload:   payload + `{}`,
			signature: signature,
			wantErr:   true,
		},
		{
			name: "numeric amount instead of string",
			payload: strings.Replace(
				payload,
				`"600000.00"`,
				`600000.00`,
				1,
			),
			signature: signature,
			wantErr:   true,
		},
		{
			name:      "malformed JSON",
			payload:   `{`,
			signature: signature,
			wantErr:   true,
		},
		{
			name: "unsigned indicator not trusted",
			payload: strings.Replace(
				payload,
				`"transaction_indicator":"C"`,
				`"transaction_indicator":"D"`,
				1,
			),
			signature: signature,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event, err := authenticate(
				[]byte(tt.payload),
				tt.signature,
			)

			if (err != nil) != tt.wantErr {
				t.Fatalf("Unexpected error: %v", err)
			}

			if tt.wantErr {
				return
			}

			if event.Provider != "squad" ||
				event.EventType !=
					SquadVirtualAccountNotification ||
				event.EventReference != "REF-TEST-001" ||
				event.TransactionReference !=
					"REF-TEST-001" {

				t.Fatal("Invalid authenticated metadata")
			}
		})
	}
}

func TestSquadV2AuthenticatorRejectsUnsafeKeys(
	t *testing.T,
) {
	keys := []string{
		"",
		"sandbox_sk_",
		"live_sk_synthetic_test_only",
	}

	for _, key := range keys {
		if _, err := NewSquadV2Authenticator(
			key,
		); err == nil {
			t.Fatal("Unsafe key accepted")
		}
	}
}
