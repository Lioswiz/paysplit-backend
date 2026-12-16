package squad

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestValidateSettlementEvidence(t *testing.T) {

	received := "2026-12-15T09:00:00Z"
	settled := "2026-12-15T10:00:00Z"
	earlier := "2026-12-15T08:00:00Z"
	future := "2026-12-17T10:00:00Z"
	malformed := "invalid-date"
	empty := ""

	now := time.Date(
		2026, 12, 16, 12, 0, 0, 0, time.UTC,
	)

	tests := []struct {
		name     string
		received string
		settled  *string
		frozen   string
		net      string
		unit     VirtualAmountUnit
		expected error
	}{
		{
			"valid settlement metadata",
			received, &settled, "false",
			"600000", AmountUnitNaira, nil,
		},
		{
			"missing settlement date",
			received, nil, "false",
			"600000", AmountUnitNaira,
			ErrSettlementPending,
		},
		{
			"empty settlement date",
			received, &empty, "false",
			"600000", AmountUnitNaira,
			ErrSettlementPending,
		},
		{
			"frozen transaction",
			received, &settled, "true",
			"600000", AmountUnitNaira,
			ErrFrozenPayment,
		},
		{
			"unknown frozen status",
			received, &settled, "null",
			"600000", AmountUnitNaira,
			ErrSettlementUncertain,
		},
		{
			"missing frozen status",
			received, &settled, "",
			"600000", AmountUnitNaira,
			ErrSettlementUncertain,
		},
		{
			"settlement before payment",
			received, &earlier, "false",
			"600000", AmountUnitNaira,
			ErrInvalidSettlement,
		},
		{
			"future settlement",
			received, &future, "false",
			"600000", AmountUnitNaira,
			ErrInvalidSettlement,
		},
		{
			"malformed settlement date",
			received, &malformed, "false",
			"600000", AmountUnitNaira,
			ErrInvalidSettlement,
		},
		{
			"malformed payment date",
			malformed, &settled, "false",
			"600000", AmountUnitNaira,
			ErrInvalidSettlement,
		},
		{
			"unreconciled amounts",
			received, &settled, "false",
			"599999", AmountUnitNaira,
			ErrAmountMismatch,
		},
		{
			"unknown amount unit",
			received, &settled, "false",
			"600000", "",
			ErrInvalidPaymentAmount,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			result, err := ValidateSettlementEvidence(
				"600100",
				"100",
				tt.net,
				tt.unit,
				tt.received,
				tt.settled,
				json.RawMessage(tt.frozen),
				now,
			)

			if !errors.Is(err, tt.expected) {
				t.Fatalf(
					"Expected %v, got %v",
					tt.expected, err,
				)
			}

			if err == nil {
				if result.Amounts.NetKobo != 60000000 {
					t.Fatal("Incorrect net settlement amount")
				}

				if result.SettledAt.Before(result.ReceivedAt) {
					t.Fatal("Invalid settlement timestamp")
				}
			}
		})
	}
}
