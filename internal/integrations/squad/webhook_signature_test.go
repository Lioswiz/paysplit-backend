package squad

import (
	"strings"
	"testing"
)

func TestVerifyWebhookSignature(t *testing.T) {

	secret := "sandbox_sk_unit_test"

	payload := []byte(`{"reference":"TEST-001"}`)

	signature := "b63de2361895678ba23b63f8a35ec9e6316a5ab38d43f41dc1a0bf83d9f10a6d7fcfbdd189112bfd1b9d6b5ae57dd2c23dad88a81575b5a4f4321a304c2b4e4b"

	tests := []struct {
		name      string
		key       string
		body      []byte
		signature string
		expected  bool
	}{
		{
			"valid signature",
			secret, payload, signature, true,
		},
		{
			"uppercase signature",
			secret, payload,
			strings.ToUpper(signature), true,
		},
		{
			"modified payload",
			secret,
			[]byte(`{"reference":"TEST-002"}`),
			signature, false,
		},
		{
			"incorrect secret",
			"sandbox_sk_wrong",
			payload, signature, false,
		},
		{
			"missing secret",
			"", payload, signature, false,
		},
		{
			"reject live key",
			"live_sk_test",
			payload, signature, false,
		},
		{
			"missing signature",
			secret, payload, "", false,
		},
		{
			"invalid hexadecimal signature",
			secret, payload,
			strings.Repeat("z", 128), false,
		},
		{
			"incorrect signature",
			secret, payload,
			strings.Repeat("0", 128), false,
		},
		{
			"empty payload",
			secret, nil, signature, false,
		},
		{
			"oversized payload",
			secret,
			make([]byte, 1024*1024+1),
			signature, false,
		},
		{
			"invalid signature length",
			secret, payload, "abc", false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			result := VerifyWebhookSignature(
				tt.key,
				tt.body,
				tt.signature,
			)

			if result != tt.expected {
				t.Fatalf(
					"expected %v, got %v",
					tt.expected,
					result,
				)
			}
		})
	}
}
