package incomeevent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrIncomeNotFound       = errors.New("income event not found")
	ErrSettlementNotPending = errors.New("income event is not awaiting settlement")
)

type settlementStore interface {
	LockUserCollectionAccount(
		context.Context,
		pgtype.UUID,
	) (db.CollectionAccount, error)

	LockUserIncomeEvent(
		context.Context,
		db.LockUserIncomeEventParams,
	) (db.IncomeEvent, error)

	ConfirmPendingSandboxIncomeEvent(
		context.Context,
		db.ConfirmPendingSandboxIncomeEventParams,
	) (db.IncomeEvent, error)
}

func validSettlementAccount(
	account db.CollectionAccount,
	userID pgtype.UUID,
	accountID pgtype.UUID,
) bool {

	return validUUID(account.ID) &&
		account.ID == accountID &&
		account.UserID == userID &&
		account.Provider == "squad" &&
		account.Environment == "sandbox" &&
		account.Currency == "NGN" &&
		account.Status == "active" &&
		account.ProviderReference.Valid &&
		strings.TrimSpace(account.ProviderReference.String) != "" &&
		account.AccountNumber.Valid &&
		strings.TrimSpace(account.AccountNumber.String) != ""
}

// ConfirmSquadSettlement is for trusted internal integrations.
// Never expose provider units or settlement evidence as client input.
func (s *Service) ConfirmSquadSettlement(
	ctx context.Context,
	client *squad.Client,
	userID pgtype.UUID,
	incomeID pgtype.UUID,
	unit squad.VirtualAmountUnit,
) (RecordResult, error) {

	if client == nil || s.pool == nil ||
		!validUUID(userID) || !validUUID(incomeID) {
		return RecordResult{}, ErrInvalidPayment
	}

	q := db.New(s.pool)

	event, err := q.GetUserIncomeEvent(
		ctx,
		db.GetUserIncomeEventParams{
			ID:     incomeID,
			UserID: userID,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return RecordResult{}, ErrIncomeNotFound
	}

	if err != nil {
		return RecordResult{}, err
	}

	if event.ID != incomeID ||
		event.UserID != userID ||
		event.Provider != "squad" ||
		event.Environment != "sandbox" ||
		event.Currency != "NGN" {
		return RecordResult{}, ErrInvalidPayment
	}

	account, err := q.GetUserCollectionAccount(ctx, userID)

	if errors.Is(err, pgx.ErrNoRows) {
		return RecordResult{}, ErrAccountUnavailable
	}

	if err != nil {
		return RecordResult{}, err
	}

	if !validSettlementAccount(
		account,
		userID,
		event.CollectionAccountID,
	) {
		return RecordResult{}, ErrAccountUnavailable
	}

	// Retrieve provider evidence before opening the write transaction.
	txn, evidence, err := client.VerifySettledVirtualAccountTransaction(
		ctx,
		event.ProviderReference,
		account.ProviderReference.String,
		account.AccountNumber.String,
		unit,
		time.Now(),
	)

	if err != nil {
		return RecordResult{},
			fmt.Errorf("unable to verify settlement: %w", err)
	}

	if txn.Reference != event.ProviderReference ||
		txn.Customer.Identifier != account.ProviderReference.String ||
		txn.VirtualAccountNumber != account.AccountNumber.String ||
		txn.Currency != "NGN" ||
		txn.TransactionIndicator != "C" {
		return RecordResult{}, ErrInvalidPayment
	}

	req := RecordRequest{
		UserID:              userID,
		CollectionAccountID: account.ID,
		Provider:            "squad",
		ProviderReference:   txn.Reference,
		AmountKobo:          evidence.Amounts.GrossKobo,
		FeeKobo:             evidence.Amounts.FeeKobo,
		Currency:            "NGN",
		ReceivedAt:          evidence.ReceivedAt.UTC().Truncate(time.Microsecond),
	}

	if err := Validate(req); err != nil {
		return RecordResult{}, err
	}

	if evidence.Amounts.NetKobo <= 0 ||
		evidence.Amounts.NetKobo != req.AmountKobo-req.FeeKobo ||
		evidence.SettledAt.IsZero() ||
		evidence.SettledAt.Before(evidence.ReceivedAt) {
		return RecordResult{}, ErrInvalidPayment
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})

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

	result, err := confirmVerifiedSettlement(
		ctx,
		db.New(tx),
		account,
		incomeID,
		req,
		evidence.SettledAt,
	)

	if err != nil {
		return RecordResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return RecordResult{}, err
	}

	return result, nil
}

func confirmVerifiedSettlement(
	ctx context.Context,
	store settlementStore,
	originalAccount db.CollectionAccount,
	incomeID pgtype.UUID,
	req RecordRequest,
	settledAt time.Time,
) (RecordResult, error) {

	if err := Validate(req); err != nil {
		return RecordResult{}, err
	}

	if !validUUID(incomeID) ||
		req.Provider != "squad" ||
		req.AmountKobo-req.FeeKobo <= 0 ||
		settledAt.IsZero() ||
		settledAt.Before(req.ReceivedAt) ||
		settledAt.After(time.Now()) {
		return RecordResult{}, ErrInvalidPayment
	}

	req.ReceivedAt = req.ReceivedAt.UTC().Truncate(time.Microsecond)
	settledAt = settledAt.UTC().Truncate(time.Microsecond)

	// Keep the same locking order as pending income recording.
	account, err := store.LockUserCollectionAccount(
		ctx,
		req.UserID,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return RecordResult{}, ErrAccountUnavailable
	}

	if err != nil {
		return RecordResult{}, err
	}

	if !validSettlementAccount(
		account,
		req.UserID,
		req.CollectionAccountID,
	) ||
		account.ID != originalAccount.ID ||
		account.ProviderReference != originalAccount.ProviderReference ||
		account.AccountNumber != originalAccount.AccountNumber {
		return RecordResult{}, ErrAccountUnavailable
	}

	event, err := store.LockUserIncomeEvent(
		ctx,
		db.LockUserIncomeEventParams{
			ID:     incomeID,
			UserID: req.UserID,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return RecordResult{}, ErrIncomeNotFound
	}

	if err != nil {
		return RecordResult{}, err
	}

	if event.ID != incomeID || !matches(event, req) {
		return RecordResult{}, ErrIdempotencyConflict
	}

	// Identical settlement confirmation is safely replayed.
	if event.Status == "confirmed" &&
		event.SettlementStatus == "settled" {

		if !event.SettledAt.Valid ||
			!event.SettledAt.Time.Equal(settledAt) {
			return RecordResult{}, ErrIdempotencyConflict
		}

		return RecordResult{
			Event:    event,
			Replayed: true,
		}, nil
	}

	if event.Status != "pending" ||
		event.SettlementStatus != "pending" ||
		event.SettledAt.Valid {
		return RecordResult{}, ErrSettlementNotPending
	}

	updated, err := store.ConfirmPendingSandboxIncomeEvent(
		ctx,
		db.ConfirmPendingSandboxIncomeEventParams{
			ID:                  incomeID,
			UserID:              req.UserID,
			CollectionAccountID: req.CollectionAccountID,
			Provider:            req.Provider,
			ProviderReference:   req.ProviderReference,
			AmountKobo:          req.AmountKobo,
			FeeKobo:             req.FeeKobo,
			NetAmountKobo:       req.AmountKobo - req.FeeKobo,
			ReceivedAt: pgtype.Timestamptz{
				Time:  req.ReceivedAt,
				Valid: true,
			},
			SettledAt: pgtype.Timestamptz{
				Time:  settledAt,
				Valid: true,
			},
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return RecordResult{}, ErrSettlementNotPending
	}

	if err != nil {
		return RecordResult{}, err
	}

	if updated.ID != incomeID ||
		!matches(updated, req) ||
		updated.Status != "confirmed" ||
		updated.SettlementStatus != "settled" ||
		!updated.SettledAt.Valid ||
		!updated.SettledAt.Time.Equal(settledAt) {
		return RecordResult{}, ErrInvalidRecord
	}

	return RecordResult{
		Event:    updated,
		Replayed: false,
	}, nil
}
