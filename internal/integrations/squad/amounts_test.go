package squad

import (
	"errors"
	"testing"
)

func TestParseAmountKobo(t *testing.T) {

	tests := []struct {
		name     string
		value    string
		unit     VirtualAmountUnit
		expected int64
		invalid  bool
	}{
		{"whole naira", "600000", AmountUnitNaira, 60000000, false},
		{"decimal naira", "100.25", AmountUnitNaira, 10025, false},
		{"single decimal", "100.5", AmountUnitNaira, 10050, false},
		{"one kobo", "0.01", AmountUnitNaira, 1, false},
		{"zero", "0.00", AmountUnitNaira, 0, false},
		{"whole kobo", "100000", AmountUnitKobo, 100000, false},
		{"decimal kobo format", "100000.00", AmountUnitKobo, 100000, false},
		{"fractional kobo", "100.25", AmountUnitKobo, 0, true},
		{"negative amount", "-100", AmountUnitNaira, 0, true},
		{"scientific notation", "1e5", AmountUnitNaira, 0, true},
		{"excess precision", "100.001", AmountUnitNaira, 0, true},
		{"empty amount", "", AmountUnitNaira, 0, true},
		{"missing unit", "100", "", 0, true},
		{"overflow", "9223372036854775807", AmountUnitNaira, 0, true},
		{"decimal overflow", "92233720368547758.08", AmountUnitNaira, 0, true},
		{"maximum valid amount", "92233720368547758.07", AmountUnitNaira, 9223372036854775807, false},
		{"invalid characters", "100abc", AmountUnitNaira, 0, true},
		{"comma separator", "100,000", AmountUnitNaira, 0, true},
	}

	for _, tt := range tests {

		t.Run(tt.name, func(t *testing.T) {

			amount, err := ParseAmountKobo(
				tt.value,
				tt.unit,
			)

			if tt.invalid {
				if !errors.Is(
					err,
					ErrInvalidPaymentAmount,
				) {
					t.Fatalf("Expected invalid amount, got %v", err)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if amount != tt.expected {
				t.Fatalf(
					"Expected %d, got %d",
					tt.expected,
					amount,
				)
			}
		})
	}
}

func TestReconcileVirtualAmounts(t *testing.T) {

	tests := []struct {
		name        string
		principal   string
		fee         string
		settled     string
		unit        VirtualAmountUnit
		expected    int64
		expectedErr error
	}{
		{
			"valid salary reconciliation",
			"600100.00", "100.00", "600000.00",
			AmountUnitNaira, 60000000, nil,
		},
		{
			"valid kobo reconciliation",
			"60010000", "10000", "60000000",
			AmountUnitKobo, 60000000, nil,
		},
		{
			"zero fee",
			"600000", "0", "600000",
			AmountUnitNaira, 60000000, nil,
		},
		{
			"incorrect net salary",
			"600100", "100", "599999",
			AmountUnitNaira, 0, ErrAmountMismatch,
		},
		{
			"fee exceeds principal",
			"100", "101", "0",
			AmountUnitNaira, 0, ErrAmountMismatch,
		},
		{
			"zero principal",
			"0", "0", "0",
			AmountUnitNaira, 0, ErrAmountMismatch,
		},
		{
			"negative fee",
			"100", "-1", "101",
			AmountUnitNaira, 0, ErrInvalidPaymentAmount,
		},
		{
			"fee equals principal",
			"100", "100", "0",
			AmountUnitNaira, 0, nil,
		},
	}

	for _, tt := range tests {

		t.Run(tt.name, func(t *testing.T) {

			result, err := ReconcileVirtualAmounts(
				tt.principal,
				tt.fee,
				tt.settled,
				tt.unit,
			)

			if !errors.Is(err, tt.expectedErr) {
				t.Fatalf(
					"Expected %v, got %v",
					tt.expectedErr,
					err,
				)
			}

			if err == nil {
				if result.NetKobo != tt.expected {
					t.Fatal("Incorrect net amount")
				}

				if result.GrossKobo-result.FeeKobo !=
					result.NetKobo {
					t.Fatal("Amounts do not reconcile")
				}
			}
		})
	}
}
