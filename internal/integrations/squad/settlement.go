package squad

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrSettlementPending   = errors.New("merchant settlement pending")
	ErrFrozenPayment       = errors.New("payment frozen")
	ErrInvalidSettlement   = errors.New("invalid settlement evidence")
	ErrSettlementUncertain = errors.New("settlement evidence incomplete")
)

type SettlementEvidence struct {
	Amounts    ReconciledAmounts
	ReceivedAt time.Time
	SettledAt  time.Time
}

// ValidateSettlementEvidence checks settlement metadata.
// A successful result is not proof that funds are available
// in the merchant's payout balance.
func ValidateSettlementEvidence(
	principal string,
	fee string,
	settled string,
	unit VirtualAmountUnit,
	transactionDate string,
	settlementDate *string,
	frozen json.RawMessage,
	now time.Time,
) (SettlementEvidence, error) {

	if now.IsZero() {
		return SettlementEvidence{}, ErrInvalidSettlement
	}

	// Require explicit non-frozen evidence before scheduling settlement retries.
	switch string(bytes.TrimSpace(frozen)) {
	case "true":
		return SettlementEvidence{}, ErrFrozenPayment
	case "false":
		// Explicit non-frozen state.
	default:
		return SettlementEvidence{}, ErrSettlementUncertain
	}

	if settlementDate == nil || *settlementDate == "" {
		return SettlementEvidence{}, ErrSettlementPending
	}

	receivedAt, err := time.Parse(
		time.RFC3339Nano,
		transactionDate,
	)

	if err != nil || receivedAt.IsZero() {
		return SettlementEvidence{}, ErrInvalidSettlement
	}

	settledAt, err := time.Parse(
		time.RFC3339Nano,
		*settlementDate,
	)

	if err != nil ||
		settledAt.IsZero() ||
		settledAt.Before(receivedAt) ||
		settledAt.After(now) {

		return SettlementEvidence{}, ErrInvalidSettlement
	}

	amounts, err := ReconcileVirtualAmounts(
		principal, fee, settled, unit,
	)

	if err != nil {
		return SettlementEvidence{}, err
	}

	if amounts.NetKobo <= 0 {
		return SettlementEvidence{}, ErrInvalidSettlement
	}

	return SettlementEvidence{
		Amounts:    amounts,
		ReceivedAt: receivedAt.UTC(),
		SettledAt:  settledAt.UTC(),
	}, nil
}
