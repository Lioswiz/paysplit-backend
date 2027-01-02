package splitengine

import (
	"bytes"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5/pgtype"

	db "paysplit/internal/database/sqlc"
)

var (
	ErrInvalidIncome      = errors.New("invalid net income")
	ErrInvalidRule        = errors.New("invalid allocation rule")
	ErrPercentageLimit    = errors.New("total percentages exceed 100 percent")
	ErrInsufficientIncome = errors.New("allocations exceed available income")
)

type Allocation struct {
	RuleID          pgtype.UUID `json:"rule_id"`
	Name            string      `json:"name"`
	DestinationType string      `json:"destination_type"`
	WalletID        pgtype.UUID `json:"wallet_id"`
	BeneficiaryID   pgtype.UUID `json:"beneficiary_id"`
	AllocationType  string      `json:"allocation_type"`
	Priority        int32       `json:"priority"`
	AmountKobo      int64       `json:"amount_kobo"`
}

type AllocationPlan struct {
	IncomeKobo    int64        `json:"income_kobo"`
	AllocatedKobo int64        `json:"allocated_kobo"`
	RemainingKobo int64        `json:"remaining_kobo"`
	Allocations   []Allocation `json:"allocations"`
}

func validID(id pgtype.UUID) bool {
	return id.Valid && id.Bytes != ([16]byte{})
}

// Calculate percentage without overflowing int64.
// Any fractional kobo remains in the available balance.
func percentageAmount(income int64, bps int32) int64 {
	rate := int64(bps)

	return (income/10000)*rate +
		((income%10000)*rate)/10000
}

func Calculate(
	income int64,
	rules []db.SplitRule,
) (AllocationPlan, error) {
	var empty AllocationPlan

	if income <= 0 {
		return empty, ErrInvalidIncome
	}

	plan := AllocationPlan{
		IncomeKobo:    income,
		RemainingKobo: income,
		Allocations:   make([]Allocation, 0),
	}

	active := make([]db.SplitRule, 0, len(rules))
	seen := make(map[pgtype.UUID]bool)

	var totalBps int64

	for _, rule := range rules {
		if !rule.IsActive {
			continue
		}

		if !validID(rule.ID) ||
			rule.Priority <= 0 ||
			seen[rule.ID] {
			return empty, ErrInvalidRule
		}

		seen[rule.ID] = true

		switch rule.DestinationType {
		case "wallet":
			if !validID(rule.WalletID) ||
				rule.BeneficiaryID.Valid {
				return empty, ErrInvalidRule
			}

		case "beneficiary":
			if !validID(rule.BeneficiaryID) ||
				rule.WalletID.Valid {
				return empty, ErrInvalidRule
			}

		default:
			return empty, ErrInvalidRule
		}

		switch rule.AllocationType {
		case "fixed":
			if !rule.FixedAmountKobo.Valid ||
				rule.FixedAmountKobo.Int64 <= 0 ||
				rule.PercentageBps.Valid {
				return empty, ErrInvalidRule
			}

		case "percentage":
			if !rule.PercentageBps.Valid ||
				rule.PercentageBps.Int32 < 1 ||
				rule.PercentageBps.Int32 > 10000 ||
				rule.FixedAmountKobo.Valid {
				return empty, ErrInvalidRule
			}

			totalBps += int64(rule.PercentageBps.Int32)

			if totalBps > 10000 {
				return empty, ErrPercentageLimit
			}

		default:
			return empty, ErrInvalidRule
		}

		active = append(active, rule)
	}

	// Deterministic allocation order.
	sort.Slice(active, func(i, j int) bool {
		if active[i].Priority != active[j].Priority {
			return active[i].Priority < active[j].Priority
		}

		if !active[i].CreatedAt.Time.Equal(active[j].CreatedAt.Time) {
			return active[i].CreatedAt.Time.Before(
				active[j].CreatedAt.Time,
			)
		}

		return bytes.Compare(
			active[i].ID.Bytes[:],
			active[j].ID.Bytes[:],
		) < 0
	})

	for _, rule := range active {
		var amount int64

		switch rule.AllocationType {
		case "fixed":
			amount = rule.FixedAmountKobo.Int64

		case "percentage":
			amount = percentageAmount(
				income,
				rule.PercentageBps.Int32,
			)
		}

		if amount > plan.RemainingKobo {
			return empty, ErrInsufficientIncome
		}

		plan.RemainingKobo -= amount
		plan.AllocatedKobo += amount

		plan.Allocations = append(
			plan.Allocations,
			Allocation{
				RuleID:          rule.ID,
				Name:            rule.Name,
				DestinationType: rule.DestinationType,
				WalletID:        rule.WalletID,
				BeneficiaryID:   rule.BeneficiaryID,
				AllocationType:  rule.AllocationType,
				Priority:        rule.Priority,
				AmountKobo:      amount,
			},
		)
	}

	return plan, nil
}
