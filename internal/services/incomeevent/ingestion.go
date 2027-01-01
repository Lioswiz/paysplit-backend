package incomeevent

import (
	"context"
	"errors"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var ErrAmbiguousCollectionOwnership = errors.New(
	"ambiguous collection account ownership",
)

type squadIngestionStore interface {
	incomeStore
	settlementStore

	FindActiveSquadCollectionAccounts(
		context.Context,
		db.FindActiveSquadCollectionAccountsParams,
	) ([]db.CollectionAccount, error)
}

// IngestVerifiedSquadIncome is for trusted internal
// integrations only. It independently retrieves payment
// evidence from Squad before making database changes.
//
// This method does not execute salary allocations or payouts.
func (s *Service) IngestVerifiedSquadIncome(
	ctx context.Context,
	client *squad.Client,
	reference string,
	unit squad.VirtualAmountUnit,
) (RecordResult, error) {

	if s == nil ||
		s.pool == nil ||
		client == nil {

		return RecordResult{}, ErrInvalidPayment
	}

	// Do not hold database locks during a provider request.
	txn, err := client.LookupIncomingVirtualAccountTransaction(
		ctx,
		reference,
	)

	if err != nil {
		return RecordResult{}, err
	}

	if txn.Reference != reference {
		return RecordResult{}, ErrInvalidPayment
	}

	tx, err := s.pool.BeginTx(
		ctx,
		pgx.TxOptions{
			IsoLevel: pgx.ReadCommitted,
		},
	)

	if err != nil {
		return RecordResult{}, err
	}

	defer func() {
		cleanup, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)

		defer cancel()

		_ = tx.Rollback(cleanup)
	}()

	result, err := ingestVerifiedSquadTransaction(
		ctx,
		db.New(tx),
		txn,
		unit,
		time.Now(),
	)

	if err != nil {
		return RecordResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return RecordResult{}, err
	}

	return result, nil
}

// ingestVerifiedSquadTransaction must run inside a transaction.
// It is not an HTTP endpoint and must never receive evidence
// supplied directly by an unverified external caller.
func ingestVerifiedSquadTransaction(
	ctx context.Context,
	store squadIngestionStore,
	txn squad.Transaction,
	unit squad.VirtualAmountUnit,
	now time.Time,
) (RecordResult, error) {

	if txn.Reference == "" ||
		txn.Customer.Identifier == "" ||
		txn.VirtualAccountNumber == "" ||
		txn.Currency != "NGN" ||
		txn.TransactionIndicator != "C" {

		return RecordResult{}, ErrInvalidPayment
	}

	// Require positive, reconciled and non-frozen settlement
	// evidence before creating or confirming an income event.
	evidence, err := squad.ValidateSettlementEvidence(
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
		return RecordResult{}, err
	}

	accounts, err := store.FindActiveSquadCollectionAccounts(
		ctx,
		db.FindActiveSquadCollectionAccountsParams{
			CustomerIdentifier: pgtype.Text{
				String: txn.Customer.Identifier,
				Valid:  true,
			},
			AccountNumber: pgtype.Text{
				String: txn.VirtualAccountNumber,
				Valid:  true,
			},
		},
	)

	if err != nil {
		return RecordResult{}, err
	}

	if len(accounts) == 0 {
		return RecordResult{}, ErrAccountUnavailable
	}

	if len(accounts) != 1 {
		return RecordResult{},
			ErrAmbiguousCollectionOwnership
	}

	account := accounts[0]

	if !validUUID(account.UserID) ||
		!validSettlementAccount(
			account,
			account.UserID,
			account.ID,
		) ||
		account.ProviderReference.String !=
			txn.Customer.Identifier ||
		account.AccountNumber.String !=
			txn.VirtualAccountNumber {

		return RecordResult{}, ErrAccountUnavailable
	}

	req := RecordRequest{
		UserID:              account.UserID,
		CollectionAccountID: account.ID,
		Provider:            "squad",
		ProviderReference:   txn.Reference,
		AmountKobo:          evidence.Amounts.GrossKobo,
		FeeKobo:             evidence.Amounts.FeeKobo,
		Currency:            "NGN",
		ReceivedAt: evidence.ReceivedAt.
			UTC().Truncate(time.Microsecond),
	}

	if err := Validate(req); err != nil {
		return RecordResult{}, err
	}

	// Existing pending-income logic locks the collection
	// account and enforces payment reference uniqueness.
	recorded, err := recordPending(
		ctx,
		store,
		req,
	)

	if err != nil {
		return RecordResult{}, err
	}

	// Existing settlement logic independently rechecks the
	// locked account mapping, income amounts and timestamps.
	confirmed, err := confirmVerifiedSettlement(
		ctx,
		store,
		account,
		recorded.Event.ID,
		req,
		evidence.SettledAt,
	)

	if err != nil {
		return RecordResult{}, err
	}

	if !validUUID(confirmed.Event.ID) ||
		confirmed.Event.ID != recorded.Event.ID ||
		confirmed.Event.UserID != account.UserID ||
		confirmed.Event.CollectionAccountID != account.ID ||
		confirmed.Event.Environment != "sandbox" ||
		confirmed.Event.Status != "confirmed" ||
		confirmed.Event.SettlementStatus != "settled" ||
		confirmed.Event.NetAmountKobo !=
			evidence.Amounts.NetKobo {

		return RecordResult{}, ErrInvalidRecord
	}

	return confirmed, nil
}
