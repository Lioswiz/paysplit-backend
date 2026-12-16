package salaryexecution

import (
	"errors"
	"testing"
	"time"

	"paysplit/internal/services/splitengine"

	"github.com/jackc/pgx/v5/pgtype"
)

func testID(value byte) pgtype.UUID {
	var id pgtype.UUID
	id.Valid = true
	id.Bytes[15] = value
	return id
}

func TestBuildLedgerEntries(t *testing.T) {

	asset := testID(1)
	available := testID(2)
	reserve := testID(3)
	wallet := testID(4)
	savingsAccount := testID(5)

	savings := map[pgtype.UUID]pgtype.UUID{
		wallet: savingsAccount,
	}

	plan := splitengine.AllocationPlan{
		IncomeKobo:    60000000,
		AllocatedKobo: 22000000,
		RemainingKobo: 38000000,
		Allocations: []splitengine.Allocation{
			{
				DestinationType: "wallet",
				WalletID:        wallet,
				AmountKobo:      12000000,
			},
			{
				DestinationType: "beneficiary",
				BeneficiaryID:   testID(6),
				AmountKobo:      10000000,
			},
		},
	}

	t.Run("balanced salary allocation", func(t *testing.T) {
		entries, err := BuildLedgerEntries(
			plan, asset, available, reserve, savings,
		)

		if err != nil {
			t.Fatal(err)
		}

		var debits, credits int64
		balances := make(map[string]int64)

		for _, entry := range entries {
			switch entry.EntryType {
			case "debit":
				debits += entry.AmountKobo
			case "credit":
				credits += entry.AmountKobo
				balances[entry.AccountID] += entry.AmountKobo
			default:
				t.Fatal("Invalid entry type")
			}
		}

		if debits != 60000000 || credits != debits {
			t.Fatal("Unbalanced salary posting")
		}

		if balances[uuidString(savingsAccount)] != 12000000 ||
			balances[uuidString(reserve)] != 10000000 ||
			balances[uuidString(available)] != 38000000 {

			t.Fatal("Incorrect destination balances")
		}
	})

	t.Run("missing savings ledger", func(t *testing.T) {
		_, err := BuildLedgerEntries(
			plan, asset, available, reserve, nil,
		)

		if !errors.Is(err, ErrInvalidPlan) {
			t.Fatal("Expected invalid plan")
		}
	})

	t.Run("missing transfer reserve", func(t *testing.T) {
		_, err := BuildLedgerEntries(
			plan, asset, available, pgtype.UUID{}, savings,
		)

		if !errors.Is(err, ErrInvalidPlan) {
			t.Fatal("Expected invalid plan")
		}
	})

	t.Run("incorrect remainder", func(t *testing.T) {
		invalid := plan
		invalid.RemainingKobo++

		_, err := BuildLedgerEntries(
			invalid, asset, available, reserve, savings,
		)

		if !errors.Is(err, ErrInvalidPlan) {
			t.Fatal("Expected invalid plan")
		}
	})

	t.Run("no split rules", func(t *testing.T) {
		empty := splitengine.AllocationPlan{
			IncomeKobo:    60000000,
			RemainingKobo: 60000000,
		}

		entries, err := BuildLedgerEntries(
			empty, asset, available, pgtype.UUID{}, nil,
		)

		if err != nil {
			t.Fatal(err)
		}

		if len(entries) != 2 ||
			entries[1].AccountID != uuidString(available) ||
			entries[1].AmountKobo != 60000000 {

			t.Fatal("Full salary must remain available")
		}
	})

	t.Run("combine repeated savings allocations", func(t *testing.T) {
		repeated := splitengine.AllocationPlan{
			IncomeKobo:    1000,
			AllocatedKobo: 500,
			RemainingKobo: 500,
			Allocations: []splitengine.Allocation{
				{
					DestinationType: "wallet",
					WalletID:        wallet,
					AmountKobo:      200,
				},
				{
					DestinationType: "wallet",
					WalletID:        wallet,
					AmountKobo:      300,
				},
			},
		}

		entries, err := BuildLedgerEntries(
			repeated, asset, available, reserve, savings,
		)

		if err != nil {
			t.Fatal(err)
		}

		if len(entries) != 3 {
			t.Fatal("Repeated destination was not combined")
		}

		for _, entry := range entries {
			if entry.AccountID == uuidString(savingsAccount) &&
				entry.AmountKobo != 500 {
				t.Fatal("Incorrect combined credit")
			}
		}
	})

	t.Run("reject asset as credit destination", func(t *testing.T) {
		_, err := BuildLedgerEntries(
			plan, asset, asset, reserve, savings,
		)

		if !errors.Is(err, ErrInvalidPlan) {
			t.Fatal("Expected invalid plan")
		}
	})
}

func TestMonthPeriod(t *testing.T) {
	received := time.Date(
		2026, 12, 31, 23, 30, 0, 0, time.UTC,
	)

	start, end := monthPeriod(received)

	if start.Time.Format("2006-01-02") != "2027-01-01" ||
		end.Time.Format("2006-01-02") != "2027-01-31" {

		t.Fatal("Incorrect Nigerian salary month")
	}
}
