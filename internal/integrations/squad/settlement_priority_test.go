package squad

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestSettlementSafetyPriority(t *testing.T) {

	received := "2026-12-15T09:00:00Z"
	settled := "2026-12-15T10:00:00Z"
	empty := ""
	malformed := "invalid-date"

	now := time.Date(
		2026, 12, 16, 12, 0, 0, 0, time.UTC,
	)

	tests := []struct {
		name       string
		settlement *string
		frozen     string
		expected   error
	}{
		{
			"frozen without settlement date",
			nil, "true", ErrFrozenPayment,
		},
		{
			"frozen with empty settlement date",
			&empty, "true", ErrFrozenPayment,
		},
		{
			"frozen with valid settlement date",
			&settled, "true", ErrFrozenPayment,
		},
		{
			"frozen with malformed settlement date",
			&malformed, "true", ErrFrozenPayment,
		},
		{
			"unknown freeze status without settlement",
			nil, "null", ErrSettlementUncertain,
		},
		{
			"missing freeze status without settlement",
			nil, "", ErrSettlementUncertain,
		},
		{
			"unknown freeze status with empty settlement",
			&empty, "null", ErrSettlementUncertain,
		},
		{
			"numeric freeze flag rejected",
			nil, "0", ErrSettlementUncertain,
		},
		{
			"string false is not boolean false",
			nil, `"false"`, ErrSettlementUncertain,
		},
		{
			"string true is not boolean true",
			nil, `"true"`, ErrSettlementUncertain,
		},
		{
			"explicitly unfrozen payment pending",
			nil, "false", ErrSettlementPending,
		},
		{
			"explicitly unfrozen empty settlement",
			&empty, "false", ErrSettlementPending,
		},
		{
			"unfrozen malformed settlement",
			&malformed, "false", ErrInvalidSettlement,
		},
		{
			"frozen boolean with whitespace",
			nil, "  true  ", ErrFrozenPayment,
		},
		{
			"valid unfrozen settled payment",
			&settled, "false", nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			result, err := ValidateSettlementEvidence(
				"600100",
				"100",
				"600000",
				AmountUnitNaira,
				received,
				tt.settlement,
				json.RawMessage(tt.frozen),
				now,
			)

			if !errors.Is(err, tt.expected) {
				t.Fatalf(
					"Expected %v, got %v",
					tt.expected,
					err,
				)
			}

			if err != nil {
				if result != (SettlementEvidence{}) {
					t.Fatal(
						"Rejected payment returned settlement evidence",
					)
				}
				return
			}

			if result.Amounts.GrossKobo != 60010000 ||
				result.Amounts.FeeKobo != 10000 ||
				result.Amounts.NetKobo != 60000000 {

				t.Fatal("Incorrect payment reconciliation")
			}

			if result.ReceivedAt.IsZero() ||
				result.SettledAt.IsZero() ||
				result.SettledAt.Before(result.ReceivedAt) {

				t.Fatal("Incorrect settlement timestamps")
			}
		})
	}
}
