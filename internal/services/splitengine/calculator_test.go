package splitengine

import (
	"errors"
	"math"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	db "paysplit/internal/database/sqlc"
)

func testID(n byte) pgtype.UUID {
	var value [16]byte
	value[15] = n

	return pgtype.UUID{
		Bytes: value,
		Valid: true,
	}
}

func percentageRule(
	id byte,
	bps int32,
	priority int32,
) db.SplitRule {
	return db.SplitRule{
		ID:              testID(id),
		Name:            "Savings",
		DestinationType: "wallet",
		WalletID:        testID(100),
		AllocationType:  "percentage",
		PercentageBps: pgtype.Int4{
			Int32: bps,
			Valid: true,
		},
		Priority: priority,
		IsActive: true,
	}
}

func fixedRule(
	id byte,
	amount int64,
	priority int32,
) db.SplitRule {
	return db.SplitRule{
		ID:              testID(id),
		Name:            "Family Support",
		DestinationType: "beneficiary",
		BeneficiaryID:   testID(101),
		AllocationType:  "fixed",
		FixedAmountKobo: pgtype.Int8{
			Int64: amount,
			Valid: true,
		},
		Priority: priority,
		IsActive: true,
	}
}

func TestCalculate(t *testing.T) {
	inactive := percentageRule(3, 9000, 3)
	inactive.IsActive = false

	tests := []struct {
		name      string
		income    int64
		rules     []db.SplitRule
		allocated int64
		remaining int64
		wantErr   error
	}{
		{
			"monthly salary allocation",
			60000000,
			[]db.SplitRule{
				percentageRule(1, 2000, 1),
				fixedRule(2, 10000000, 2),
			},
			22000000,
			38000000,
			nil,
		},
		{
			"no active rules",
			100000,
			nil,
			0,
			100000,
			nil,
		},
		{
			"fixed allocation",
			100000,
			[]db.SplitRule{
				fixedRule(1, 30000, 1),
			},
			30000,
			70000,
			nil,
		},
		{
			"full percentage allocation",
			100000,
			[]db.SplitRule{
				percentageRule(1, 10000, 1),
			},
			100000,
			0,
			nil,
		},
		{
			"rounding remainder",
			101,
			[]db.SplitRule{
				percentageRule(1, 5000, 1),
				percentageRule(2, 5000, 2),
			},
			100,
			1,
			nil,
		},
		{
			"ignore inactive rule",
			100000,
			[]db.SplitRule{
				percentageRule(1, 2000, 1),
				inactive,
			},
			20000,
			80000,
			nil,
		},
		{
			"insufficient income",
			100000,
			[]db.SplitRule{
				percentageRule(1, 5000, 1),
				fixedRule(2, 60000, 2),
			},
			0,
			0,
			ErrInsufficientIncome,
		},
		{
			"percentage total exceeds 100",
			100000,
			[]db.SplitRule{
				percentageRule(1, 6000, 1),
				percentageRule(2, 5000, 2),
			},
			0,
			0,
			ErrPercentageLimit,
		},
		{
			"zero income",
			0,
			nil,
			0,
			0,
			ErrInvalidIncome,
		},
		{
			"negative income",
			-10000,
			nil,
			0,
			0,
			ErrInvalidIncome,
		},
		{
			"negative fixed amount",
			100000,
			[]db.SplitRule{
				fixedRule(1, -1000, 1),
			},
			0,
			0,
			ErrInvalidRule,
		},
		{
			"maximum integer income",
			math.MaxInt64,
			[]db.SplitRule{
				percentageRule(1, 10000, 1),
			},
			math.MaxInt64,
			0,
			nil,
		},
		{
			"duplicate rule",
			100000,
			[]db.SplitRule{
				percentageRule(1, 2000, 1),
				percentageRule(1, 2000, 2),
			},
			0,
			0,
			ErrInvalidRule,
		},
		{
			"tiny percentage allocation",
			1,
			[]db.SplitRule{
				percentageRule(1, 1, 1),
			},
			0,
			1,
			nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Calculate(
				tt.income,
				tt.rules,
			)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"Expected error %v, got %v",
					tt.wantErr,
					err,
				)
			}

			if tt.wantErr != nil {
				return
			}

			if result.AllocatedKobo != tt.allocated {
				t.Fatalf(
					"Expected allocated %d, got %d",
					tt.allocated,
					result.AllocatedKobo,
				)
			}

			if result.RemainingKobo != tt.remaining {
				t.Fatalf(
					"Expected remaining %d, got %d",
					tt.remaining,
					result.RemainingKobo,
				)
			}

			if result.AllocatedKobo+
				result.RemainingKobo != tt.income {
				t.Fatal("Income reconciliation failed")
			}

			var total int64

			for _, allocation := range result.Allocations {
				total += allocation.AmountKobo
			}

			if total != result.AllocatedKobo {
				t.Fatal("Allocation total mismatch")
			}
		})
	}
}

func TestAllocationPriority(t *testing.T) {
	result, err := Calculate(
		100000,
		[]db.SplitRule{
			fixedRule(2, 10000, 2),
			percentageRule(1, 2000, 1),
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if result.Allocations[0].RuleID != testID(1) ||
		result.Allocations[1].RuleID != testID(2) {
		t.Fatal("Incorrect allocation priority")
	}
}
