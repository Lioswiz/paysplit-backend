package incomeevent

import (
	"context"
	"errors"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func testIncomeSettlementIntegration(
	t *testing.T,
	ctx context.Context,
	tx pgx.Tx,
	account db.CollectionAccount,
	req RecordRequest,
	incomeID pgtype.UUID,
) {

	t.Helper()

	q := db.New(tx)
	settledAt := req.ReceivedAt.Add(time.Hour)

	ledgerCount := func() int64 {
		t.Helper()

		var count int64

		err := tx.QueryRow(ctx, `
            SELECT COUNT(*)
            FROM public.ledger_entries le
            JOIN public.ledger_accounts la
                ON la.id = le.account_id
            WHERE la.user_id = $1
        `, req.UserID).Scan(&count)

		if err != nil {
			t.Fatal(err)
		}

		return count
	}

	before := ledgerCount()

	assertPending := func() {
		t.Helper()

		event, err := q.GetUserIncomeEvent(
			ctx,
			db.GetUserIncomeEventParams{
				ID:     incomeID,
				UserID: req.UserID,
			},
		)

		if err != nil {
			t.Fatal(err)
		}

		if event.Status != "pending" ||
			event.SettlementStatus != "pending" ||
			event.SettledAt.Valid {
			t.Fatal("Expected pending unsettled income")
		}
	}

	// Reject conflicting settlement amounts.
	conflicting := req
	conflicting.AmountKobo += 100

	_, err := confirmVerifiedSettlement(
		ctx,
		q,
		account,
		incomeID,
		conflicting,
		settledAt,
	)

	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("Expected amount conflict, got %v", err)
	}

	assertPending()

	t.Log("PASS: Conflicting settlement amount rejected")

	params := db.ConfirmPendingSandboxIncomeEventParams{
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
	}

	// Verify that the SQL update itself rejects the wrong owner.
	wrongOwner := params
	wrongOwner.UserID.Bytes[0] ^= 1

	_, err = q.ConfirmPendingSandboxIncomeEvent(
		ctx,
		wrongOwner,
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("Expected ownership rejection, got %v", err)
	}

	assertPending()

	t.Log("PASS: Database rejects incorrect income owner")

	wrongAmount := params
	wrongAmount.NetAmountKobo++

	_, err = q.ConfirmPendingSandboxIncomeEvent(
		ctx,
		wrongAmount,
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("Expected amount rejection, got %v", err)
	}

	assertPending()

	t.Log("PASS: Database rejects incorrect net income")

	// Test settlement inside a rollback-only savepoint.
	savepoint, err := tx.Begin(ctx)

	if err != nil {
		t.Fatal(err)
	}

	_, confirmationErr := confirmVerifiedSettlement(
		ctx,
		db.New(savepoint),
		account,
		incomeID,
		req,
		settledAt,
	)

	if err := savepoint.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	if confirmationErr != nil {
		t.Fatal(confirmationErr)
	}

	assertPending()

	t.Log("PASS: Settlement rollback restored pending state")

	// Confirm using synthetic settlement evidence.
	result, err := confirmVerifiedSettlement(
		ctx,
		q,
		account,
		incomeID,
		req,
		settledAt,
	)

	if err != nil {
		t.Fatal(err)
	}

	if result.Replayed ||
		result.Event.Status != "confirmed" ||
		result.Event.SettlementStatus != "settled" ||
		!result.Event.SettledAt.Valid ||
		!result.Event.SettledAt.Time.Equal(settledAt) {
		t.Fatal("Incorrect settlement confirmation")
	}

	persisted, err := q.GetUserIncomeEvent(
		ctx,
		db.GetUserIncomeEventParams{
			ID:     incomeID,
			UserID: req.UserID,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if persisted.Status != "confirmed" ||
		persisted.SettlementStatus != "settled" ||
		!persisted.SettledAt.Valid ||
		!persisted.SettledAt.Time.Equal(settledAt) ||
		persisted.AmountKobo != req.AmountKobo ||
		persisted.FeeKobo != req.FeeKobo ||
		persisted.NetAmountKobo != req.AmountKobo-req.FeeKobo {
		t.Fatal("Incorrect persisted income settlement")
	}

	t.Log("PASS: Settlement persisted in PostgreSQL")
	t.Log("PASS: Gross, fee and net amounts preserved")

	replay, err := confirmVerifiedSettlement(
		ctx,
		q,
		account,
		incomeID,
		req,
		settledAt,
	)

	if err != nil ||
		!replay.Replayed ||
		replay.Event.ID != result.Event.ID {
		t.Fatal("Settlement replay failed")
	}

	t.Log("PASS: Duplicate settlement confirmation prevented")

	_, err = confirmVerifiedSettlement(
		ctx,
		q,
		account,
		incomeID,
		req,
		settledAt.Add(time.Minute),
	)

	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("Expected date conflict, got %v", err)
	}

	t.Log("PASS: Conflicting settlement timestamp rejected")

	_, err = q.ConfirmPendingSandboxIncomeEvent(
		ctx,
		params,
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Database allowed duplicate settlement update")
	}

	t.Log("PASS: Database prevents duplicate settlement update")

	if ledgerCount() != before {
		t.Fatal("Settlement confirmation changed ledger entries")
	}

	var executions int64

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.split_executions
        WHERE income_event_id = $1
    `, incomeID).Scan(&executions)

	if err != nil || executions != 0 {
		t.Fatal("Settlement unexpectedly executed salary split")
	}

	t.Log("PASS: No wallet credits or salary execution initiated")

	if _, err := tx.Exec(
		ctx,
		"SET CONSTRAINTS ALL IMMEDIATE",
	); err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Deferred database constraints validated")
}
