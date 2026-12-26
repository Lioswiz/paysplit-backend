package splitengine

import (
	"bytes"
	"sort"

	db "paysplit/internal/database/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	ItemStatusSuccessful = "successful"
	ItemStatusPending    = "pending"
	ItemStatusSkipped    = "skipped"
	ItemStatusFailed     = "failed"

	ExecutionStatusSuccessful         = "successful"
	ExecutionStatusPartiallyCompleted = "partially_completed"
	ExecutionStatusPending            = "pending"
	ExecutionStatusFailed             = "failed"
)

type PolicyItem struct {
	RuleID              pgtype.UUID `json:"rule_id"`
	Name                string      `json:"name"`
	DestinationType     string      `json:"destination_type"`
	WalletID            pgtype.UUID `json:"wallet_id"`
	BeneficiaryID       pgtype.UUID `json:"beneficiary_id"`
	AllocationType      string      `json:"allocation_type"`
	Priority            int32       `json:"priority"`
	RequestedAmountKobo int64       `json:"requested_amount_kobo"`
	ActualAmountKobo    int64       `json:"actual_amount_kobo"`
	AvailableBeforeKobo int64       `json:"available_before_kobo"`
	Status              string      `json:"status"`
	SkipReason          string      `json:"skip_reason,omitempty"`
}

type PolicyPlan struct {
	IncomeKobo        int64        `json:"income_kobo"`
	AllocatedKobo     int64        `json:"allocated_kobo"`
	RemainingKobo     int64        `json:"remaining_kobo"`
	OverallStatus     string       `json:"overall_status"`
	Currency          string       `json:"currency"`
	Items             []PolicyItem `json:"items"`
	SkippedCount      int          `json:"skipped_count"`
	AllocatedCount    int          `json:"allocated_count"`
	PendingCount      int          `json:"pending_count"`
}

// CalculateWithSkipPolicy evaluates active split rules under PRD FR-15 and FR-19:
// - Percentages are ALWAYS computed against original confirmed net salary.
// - Priority 1 (highest) to 10 (lowest), tie-break by earlier created_at then ID.
// - Full allocation or skip (never partial fulfillment); continues to later affordable rules.
// - Consistent floor rounding never overspends; unallocated remainder stays in salary account.
func CalculateWithSkipPolicy(income int64, rules []db.SplitRule) (PolicyPlan, error) {
	var empty PolicyPlan
	if income <= 0 {
		return empty, ErrInvalidIncome
	}

	active := make([]db.SplitRule, 0, len(rules))
	seen := make(map[pgtype.UUID]bool)
	var totalBps int64

	for _, rule := range rules {
		if !rule.IsActive {
			continue
		}
		if !validID(rule.ID) || rule.Priority <= 0 || seen[rule.ID] {
			return empty, ErrInvalidRule
		}
		seen[rule.ID] = true

		switch rule.DestinationType {
		case "wallet":
			if !validID(rule.WalletID) || rule.BeneficiaryID.Valid {
				return empty, ErrInvalidRule
			}
		case "beneficiary":
			if !validID(rule.BeneficiaryID) || rule.WalletID.Valid {
				return empty, ErrInvalidRule
			}
		default:
			return empty, ErrInvalidRule
		}

		switch rule.AllocationType {
		case "fixed":
			if !rule.FixedAmountKobo.Valid || rule.FixedAmountKobo.Int64 <= 0 || rule.PercentageBps.Valid {
				return empty, ErrInvalidRule
			}
		case "percentage":
			if !rule.PercentageBps.Valid || rule.PercentageBps.Int32 < 1 || rule.PercentageBps.Int32 > 10000 || rule.FixedAmountKobo.Valid {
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

	sort.Slice(active, func(i, j int) bool {
		if active[i].Priority != active[j].Priority {
			return active[i].Priority < active[j].Priority
		}
		if !active[i].CreatedAt.Time.Equal(active[j].CreatedAt.Time) {
			return active[i].CreatedAt.Time.Before(active[j].CreatedAt.Time)
		}
		return bytes.Compare(active[i].ID.Bytes[:], active[j].ID.Bytes[:]) < 0
	})

	plan := PolicyPlan{
		IncomeKobo:    income,
		RemainingKobo: income,
		Currency:      "NGN",
		Items:         make([]PolicyItem, 0, len(active)),
	}

	for _, rule := range active {
		var requested int64
		switch rule.AllocationType {
		case "fixed":
			requested = rule.FixedAmountKobo.Int64
		case "percentage":
			requested = percentageAmount(income, rule.PercentageBps.Int32)
		}

		item := PolicyItem{
			RuleID:              rule.ID,
			Name:                rule.Name,
			DestinationType:     rule.DestinationType,
			WalletID:            rule.WalletID,
			BeneficiaryID:       rule.BeneficiaryID,
			AllocationType:      rule.AllocationType,
			Priority:            rule.Priority,
			RequestedAmountKobo: requested,
			AvailableBeforeKobo: plan.RemainingKobo,
		}

		if requested == 0 {
			item.Status = ItemStatusSkipped
			item.SkipReason = "rounded_amount_zero"
			plan.SkippedCount++
			plan.Items = append(plan.Items, item)
			continue
		}

		if requested > plan.RemainingKobo {
			item.Status = ItemStatusSkipped
			item.SkipReason = "insufficient_available_funds"
			plan.SkippedCount++
			plan.Items = append(plan.Items, item)
			continue
		}

		plan.RemainingKobo -= requested
		plan.AllocatedKobo += requested
		item.ActualAmountKobo = requested

		if rule.DestinationType == "wallet" {
			item.Status = ItemStatusSuccessful
			plan.AllocatedCount++
		} else {
			item.Status = ItemStatusPending
			plan.PendingCount++
		}
		plan.Items = append(plan.Items, item)
	}

	switch {
	case len(plan.Items) == 0:
		plan.OverallStatus = ExecutionStatusSuccessful
	case plan.PendingCount > 0:
		plan.OverallStatus = ExecutionStatusPending
	case plan.AllocatedCount > 0 && plan.SkippedCount == 0:
		plan.OverallStatus = ExecutionStatusSuccessful
	case plan.AllocatedCount > 0 && plan.SkippedCount > 0:
		plan.OverallStatus = ExecutionStatusPartiallyCompleted
	default:
		plan.OverallStatus = ExecutionStatusFailed
	}

	return plan, nil
}
