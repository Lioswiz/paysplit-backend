package squad

import (
	"context"
	"fmt"
	"time"
)

type virtualAccountVerifier func(
	context.Context,
	string,
	string,
	string,
) (Transaction, error)

func (c *Client) VerifySettledVirtualAccountTransaction(
	ctx context.Context,
	reference string,
	customerIdentifier string,
	accountNumber string,
	unit VirtualAmountUnit,
	now time.Time,
) (Transaction, SettlementEvidence, error) {

	return verifySettledTransaction(
		ctx,
		c.VerifyVirtualAccountTransaction,
		reference,
		customerIdentifier,
		accountNumber,
		unit,
		now,
	)
}

func verifySettledTransaction(
	ctx context.Context,
	verify virtualAccountVerifier,
	reference string,
	customerIdentifier string,
	accountNumber string,
	unit VirtualAmountUnit,
	now time.Time,
) (Transaction, SettlementEvidence, error) {

	txn, err := verify(
		ctx,
		reference,
		customerIdentifier,
		accountNumber,
	)

	if err != nil {
		return Transaction{}, SettlementEvidence{},
			fmt.Errorf("payment verification failed: %w", err)
	}

	evidence, err := ValidateSettlementEvidence(
		txn.PrincipalAmount,
		txn.FeeCharged,
		txn.SettledAmount,
		unit,
		txn.TransactionDate,
		txn.MerchantSettlementDate,
		txn.FrozenTransaction,
		now,
	)

	if err != nil {
		return Transaction{}, SettlementEvidence{},
			fmt.Errorf("settlement validation failed: %w", err)
	}

	return txn, evidence, nil
}
