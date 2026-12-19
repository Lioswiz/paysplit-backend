package incomeevent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"

	"github.com/jackc/pgx/v5"
)

var errForcedSettlementFailure = errors.New(
	"forced settlement failure",
)

type failingIngestionStore struct {
	squadIngestionStore
}

func (s failingIngestionStore) ConfirmPendingSandboxIncomeEvent(
	ctx context.Context,
	params db.ConfirmPendingSandboxIncomeEventParams,
) (db.IncomeEvent, error) {

	return db.IncomeEvent{}, errForcedSettlementFailure
}

func testAtomicSquadIngestion(
	t *testing.T,
	ctx context.Context,
	tx pgx.Tx,
	account db.CollectionAccount,
	req RecordRequest,
) {
	t.Helper()

	q := db.New(tx)

	reference := req.ProviderReference + "-ATOMIC"
	receivedAt := req.ReceivedAt.UTC()
	settledAt := receivedAt.Add(time.Hour)
	settledDate := settledAt.Format(time.RFC3339Nano)

	unit := squad.VirtualAmountUnit("naira")

	txn := squad.Transaction{
		Reference:              reference,
		VirtualAccountNumber:   account.AccountNumber.String,
		PrincipalAmount:        "600100.00",
		FeeCharged:             "100.00",
		SettledAmount:          "600000.00",
		Currency:               "NGN",
		TransactionIndicator:   "C",
		TransactionDate:        receivedAt.Format(time.RFC3339Nano),
		MerchantSettlementDate: &settledDate,
		FrozenTransaction:      json.RawMessage("false"),
	}

	txn.Customer.Identifier = account.ProviderReference.String

	lookup := db.GetIncomeEventByProviderReferenceParams{
		Provider:          "squad",
		ProviderReference: reference,
	}

	assertAbsent := func() {
		t.Helper()

		_, err := q.GetIncomeEventByProviderReference(
			ctx,
			lookup,
		)

		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("Expected no income record, got %v", err)
		}
	}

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

	assertAbsent()

	// Reject payments that have not settled.
	pending := txn
	pending.MerchantSettlementDate = nil

	_, err := ingestVerifiedSquadTransaction(
		ctx, q, pending, unit, time.Now(),
	)

	if !errors.Is(err, squad.ErrSettlementPending) {
		t.Fatalf("Expected pending settlement, got %v", err)
	}

	assertAbsent()

	t.Log("PASS: Unsettled payment rejected")

	// Reject frozen payments.
	frozen := txn
	frozen.FrozenTransaction = json.RawMessage("true")

	_, err = ingestVerifiedSquadTransaction(
		ctx, q, frozen, unit, time.Now(),
	)

	if !errors.Is(err, squad.ErrFrozenPayment) {
		t.Fatalf("Expected frozen payment rejection, got %v", err)
	}

	assertAbsent()

	t.Log("PASS: Frozen payment rejected")

	// Reject uncertain freeze status.
	uncertain := txn
	uncertain.FrozenTransaction = json.RawMessage("null")

	_, err = ingestVerifiedSquadTransaction(
		ctx, q, uncertain, unit, time.Now(),
	)

	if !errors.Is(err, squad.ErrSettlementUncertain) {
		t.Fatalf("Expected uncertain settlement rejection, got %v", err)
	}

	assertAbsent()

	t.Log("PASS: Uncertain settlement evidence rejected")

	// Reject an incorrect customer identifier.
	wrongCustomer := txn
	wrongCustomer.Customer.Identifier += "-WRONG"

	_, err = ingestVerifiedSquadTransaction(
		ctx, q, wrongCustomer, unit, time.Now(),
	)

	if !errors.Is(err, ErrAccountUnavailable) {
		t.Fatalf("Expected customer rejection, got %v", err)
	}

	assertAbsent()

	t.Log("PASS: Incorrect customer ownership rejected")

	// Reject an incorrect receiving account.
	wrongAccount := txn

	if txn.VirtualAccountNumber[0] == '0' {
		wrongAccount.VirtualAccountNumber =
			"1" + txn.VirtualAccountNumber[1:]
	} else {
		wrongAccount.VirtualAccountNumber =
			"0" + txn.VirtualAccountNumber[1:]
	}

	_, err = ingestVerifiedSquadTransaction(
		ctx, q, wrongAccount, unit, time.Now(),
	)

	if !errors.Is(err, ErrAccountUnavailable) {
		t.Fatalf("Expected account rejection, got %v", err)
	}

	assertAbsent()

	t.Log("PASS: Incorrect receiving account rejected")

	// Reject inconsistent payment amounts.
	wrongAmount := txn
	wrongAmount.SettledAmount = "599999.00"

	_, err = ingestVerifiedSquadTransaction(
		ctx, q, wrongAmount, unit, time.Now(),
	)

	if !errors.Is(err, squad.ErrAmountMismatch) {
		t.Fatalf("Expected amount rejection, got %v", err)
	}

	assertAbsent()

	t.Log("PASS: Unreconciled payment rejected")

	// Force a failure after pending income creation.
	failedTx, err := tx.Begin(ctx)

	if err != nil {
		t.Fatal(err)
	}

	failedQueries := db.New(failedTx)

	_, ingestionErr := ingestVerifiedSquadTransaction(
		ctx,
		failingIngestionStore{
			squadIngestionStore: failedQueries,
		},
		txn,
		unit,
		time.Now(),
	)

	if !errors.Is(ingestionErr, errForcedSettlementFailure) {
		_ = failedTx.Rollback(ctx)
		t.Fatalf("Expected forced settlement failure, got %v", ingestionErr)
	}

	intermediate, err := failedQueries.GetIncomeEventByProviderReference(
		ctx,
		lookup,
	)

	if err != nil ||
		intermediate.Status != "pending" ||
		intermediate.SettlementStatus != "pending" {

		_ = failedTx.Rollback(ctx)
		t.Fatal("Expected intermediate pending income")
	}

	if err := failedTx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	assertAbsent()

	t.Log("PASS: Failed confirmation rolled back income creation")

	// Verify successful ingestion.
	result, err := ingestVerifiedSquadTransaction(
		ctx, q, txn, unit, time.Now(),
	)

	if err != nil {
		t.Fatal(err)
	}

	event := result.Event

	if result.Replayed ||
		!validUUID(event.ID) ||
		event.UserID != req.UserID ||
		event.CollectionAccountID != account.ID ||
		event.Provider != "squad" ||
		event.ProviderReference != reference ||
		event.Environment != "sandbox" ||
		event.Currency != "NGN" ||
		event.Status != "confirmed" ||
		event.SettlementStatus != "settled" ||
		event.AmountKobo != 60010000 ||
		event.FeeKobo != 10000 ||
		event.NetAmountKobo != 60000000 ||
		!event.SettledAt.Valid ||
		!event.SettledAt.Time.Equal(settledAt) {

		t.Fatal("Incorrect verified income record")
	}

	t.Log("PASS: Verified income recorded and confirmed")
	t.Log("PASS: Account ownership and payment amounts preserved")

	// Read the actual persisted PostgreSQL record.
	persisted, err := q.GetIncomeEventByProviderReference(
		ctx,
		lookup,
	)

	if err != nil ||
		persisted.ID != event.ID ||
		persisted.Status != "confirmed" ||
		persisted.SettlementStatus != "settled" ||
		persisted.NetAmountKobo != 60000000 {

		t.Fatal("Incorrect persisted verified income")
	}

	t.Log("PASS: Verified income persisted in PostgreSQL")

	// Replay the exact same verified payment.
	replayed, err := ingestVerifiedSquadTransaction(
		ctx, q, txn, unit, time.Now(),
	)

	if err != nil ||
		!replayed.Replayed ||
		replayed.Event.ID != event.ID {

		t.Fatal("Identical verified income replay failed")
	}

	t.Log("PASS: Duplicate verified payment prevented")

	// Reject a conflicting payment with the same reference.
	conflicting := txn
	conflicting.PrincipalAmount = "600200.00"
	conflicting.SettledAmount = "600100.00"

	_, err = ingestVerifiedSquadTransaction(
		ctx, q, conflicting, unit, time.Now(),
	)

	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("Expected amount conflict, got %v", err)
	}

	t.Log("PASS: Conflicting payment reference rejected")

	// Reject a conflicting settlement timestamp.
	newDate := settledAt.Add(time.Minute).Format(time.RFC3339Nano)

	conflictingDate := txn
	conflictingDate.MerchantSettlementDate = &newDate

	_, err = ingestVerifiedSquadTransaction(
		ctx, q, conflictingDate, unit, time.Now(),
	)

	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("Expected settlement date conflict, got %v", err)
	}

	t.Log("PASS: Conflicting settlement timestamp rejected")

	var count int64

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.income_events
        WHERE provider = 'squad'
        AND provider_reference = $1
    `, reference).Scan(&count)

	if err != nil || count != 1 {
		t.Fatal("Expected exactly one verified income record")
	}

	t.Log("PASS: Exactly one verified income record exists")

	if ledgerCount() != before {
		t.Fatal("Income ingestion unexpectedly changed ledger entries")
	}

	var executions int64

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.split_executions
        WHERE income_event_id = $1
    `, event.ID).Scan(&executions)

	if err != nil || executions != 0 {
		t.Fatal("Income ingestion unexpectedly executed salary split")
	}

	t.Log("PASS: No premature wallet credits or salary executions")
}
