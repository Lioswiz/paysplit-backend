package splitengine

import (
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

func testUUID(n byte) pgtype.UUID {
	var u pgtype.UUID
	u.Valid = true
	u.Bytes[15] = n
	return u
}

func TestCalculateWithSkipPolicy_FR19(t *testing.T) {
	// NGN 600,000 net salary
	income := int64(60000000)
	baseTime := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	rules := []db.SplitRule{
		{
			ID: testUUID(1), Name: "Emergency 10%", DestinationType: "wallet", WalletID: testUUID(11),
			AllocationType: "percentage", PercentageBps: pgtype.Int4{Int32: 1000, Valid: true},
			Priority: 1, IsActive: true, CreatedAt: pgtype.Timestamptz{Time: baseTime, Valid: true},
		},
		{
			ID: testUUID(2), Name: "Big Fixed", DestinationType: "wallet", WalletID: testUUID(12),
			AllocationType: "fixed", FixedAmountKobo: pgtype.Int8{Int64: 55000000, Valid: true}, // exceeds NGN 540k remaining!
			Priority: 2, IsActive: true, CreatedAt: pgtype.Timestamptz{Time: baseTime.Add(time.Minute), Valid: true},
		},
		{
			ID: testUUID(3), Name: "Second 20%", DestinationType: "wallet", WalletID: testUUID(13),
			AllocationType: "percentage", PercentageBps: pgtype.Int4{Int32: 2000, Valid: true}, // MUST be 20% of 600k = 120k!
			Priority: 3, IsActive: true, CreatedAt: pgtype.Timestamptz{Time: baseTime.Add(2 * time.Minute), Valid: true},
		},
	}

	plan, err := CalculateWithSkipPolicy(income, rules)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.OverallStatus != ExecutionStatusPartiallyCompleted {
		t.Fatalf("expected partially_completed, got %s", plan.OverallStatus)
	}
	if plan.Items[0].ActualAmountKobo != 6000000 {
		t.Fatalf("expected 60k, got %d", plan.Items[0].ActualAmountKobo)
	}
	if plan.Items[1].Status != ItemStatusSkipped || plan.Items[1].SkipReason != "insufficient_available_funds" {
		t.Fatalf("expected rule 2 skipped for insufficient_available_funds, got %+v", plan.Items[1])
	}
	// Crucial FR-15 check: percentage ALWAYS uses original confirmed salary!
	if plan.Items[2].ActualAmountKobo != 12000000 {
		t.Fatalf("expected 120k (20%% of original 600k), got %d", plan.Items[2].ActualAmountKobo)
	}
	if plan.AllocatedKobo+plan.RemainingKobo != income {
		t.Fatalf("conservation invariant violated: %d + %d != %d", plan.AllocatedKobo, plan.RemainingKobo, income)
	}
}

func TestCalculateWithSkipPolicy_PriorityTieBreak(t *testing.T) {
	income := int64(10000000)
	t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)

	rules := []db.SplitRule{
		{
			ID: testUUID(2), Name: "Later", DestinationType: "wallet", WalletID: testUUID(22),
			AllocationType: "fixed", FixedAmountKobo: pgtype.Int8{Int64: 8000000, Valid: true},
			Priority: 1, IsActive: true, CreatedAt: pgtype.Timestamptz{Time: t2, Valid: true},
		},
		{
			ID: testUUID(1), Name: "Earlier", DestinationType: "wallet", WalletID: testUUID(21),
			AllocationType: "fixed", FixedAmountKobo: pgtype.Int8{Int64: 8000000, Valid: true},
			Priority: 1, IsActive: true, CreatedAt: pgtype.Timestamptz{Time: t1, Valid: true},
		},
	}

	plan, err := CalculateWithSkipPolicy(income, rules)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.Items[0].Name != "Earlier" || plan.Items[0].Status != ItemStatusSuccessful {
		t.Fatalf("expected Earlier rule to run first and succeed, got %+v", plan.Items[0])
	}
	if plan.Items[1].Name != "Later" || plan.Items[1].Status != ItemStatusSkipped {
		t.Fatalf("expected Later rule to be skipped, got %+v", plan.Items[1])
	}
}
