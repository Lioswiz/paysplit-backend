//go:build paysplit_integration

package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"
	"paysplit/internal/services/incomeevent"
	"paysplit/internal/services/kyc"
	"paysplit/internal/services/salaryexecution"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAutomaticSalaryDatabaseIntegration(t *testing.T) {

	if os.Getenv("RUN_AUTOMATIC_SALARY_INTEGRATION") != "1" {
		t.Skip("Automatic salary integration disabled")
	}

	databaseURL := os.Getenv("DATABASE_URL")

	if databaseURL == "" {
		t.Fatal("DATABASE_URL is missing")
	}

	var userID pgtype.UUID

	if err := userID.Scan(
		os.Getenv("SALARY_TEST_USER_ID"),
	); err != nil || !squadSalaryID(userID) {
		t.Fatal("Valid sandbox test user required")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		360*time.Second,
	)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)

	if err != nil {
		t.Fatal(err)
	}

	defer pool.Close()

	tx, err := pool.BeginTx(
		ctx,
		pgx.TxOptions{
			IsoLevel: pgx.ReadCommitted,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		cleanup, stop := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer stop()
		_ = tx.Rollback(cleanup)
	}()

	q := db.New(tx)

	var owner pgtype.UUID

	err = tx.QueryRow(ctx, `
        SELECT id
        FROM public.users
        WHERE id = $1
        AND account_status = 'active'
        FOR UPDATE
    `, userID).Scan(&owner)

	if err != nil {
		t.Fatal(err)
	}

	eligibility, err := kyc.GetEligibility(
		ctx,
		q,
		userID,
	)

	if err != nil {
		t.Fatal(err)
	}

	if !eligibility.CanDisburse(60000000, 0) {
		t.Fatal("Sandbox KYC eligibility failed")
	}

	t.Log("PASS: Automatic salary KYC eligibility confirmed")

	var existingAccount bool

	err = tx.QueryRow(ctx, `
        SELECT EXISTS (
            SELECT 1
            FROM public.collection_accounts
            WHERE user_id = $1
        )
    `, userID).Scan(&existingAccount)

	if err != nil {
		t.Fatal(err)
	}

	if existingAccount {
		t.Fatal("Test requires a user without collection account")
	}

	var customerID string
	var accountNumber string
	var reference string

	err = tx.QueryRow(ctx, `
        SELECT
            replace(gen_random_uuid()::text, '-', ''),
            lpad(
                floor(random()*10000000000)::bigint::text,
                10, '0'
            ),
            'REF' || replace(gen_random_uuid()::text, '-', '')
    `).Scan(
		&customerID,
		&accountNumber,
		&reference,
	)

	if err != nil {
		t.Fatal(err)
	}

	var collectionID pgtype.UUID

	err = tx.QueryRow(ctx, `
        INSERT INTO public.collection_accounts (
            user_id,
            provider,
            provider_reference,
            bank_name,
            bank_code,
            account_name,
            account_number,
            currency,
            status,
            environment
        )
        VALUES (
            $1,
            'squad',
            $2,
            'Integration Test Bank',
            '000',
            'TEST ONLY',
            $3,
            'NGN',
            'active',
            'sandbox'
        )
        RETURNING id
    `, userID, customerID, accountNumber).Scan(
		&collectionID,
	)

	if err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Synthetic Squad collection account created")

	findWallet := func(
		walletType string,
	) (pgtype.UUID, pgtype.UUID) {

		t.Helper()

		var walletID pgtype.UUID
		var ledgerID pgtype.UUID

		err := tx.QueryRow(ctx, `
            SELECT w.id, la.id
            FROM public.wallets w
            JOIN public.ledger_accounts la
              ON la.wallet_id = w.id
             AND la.user_id = w.user_id
            WHERE w.user_id = $1
            AND w.wallet_type = $2
            AND w.status = 'active'
            AND w.currency = 'NGN'
            AND la.account_type = 'liability'
            AND la.currency = 'NGN'
            ORDER BY w.id
            LIMIT 1
        `, userID, walletType).Scan(
			&walletID,
			&ledgerID,
		)

		if err != nil {
			t.Fatalf("Missing %s wallet: %v", walletType, err)
		}

		return walletID, ledgerID
	}

	savingsWallet, savingsLedger := findWallet("savings")

	_, availableLedger := findWallet("available")

	balance := func(accountID pgtype.UUID) int64 {

		t.Helper()

		var amount int64

		err := tx.QueryRow(ctx, `
            SELECT COALESCE(
                SUM(
                    CASE WHEN entry_type = 'credit'
                        THEN amount_kobo
                        ELSE -amount_kobo
                    END
                ),
                0
            )::bigint
            FROM public.ledger_entries
            WHERE account_id = $1
        `, accountID).Scan(&amount)

		if err != nil {
			t.Fatal(err)
		}

		return amount
	}

	savingsBefore := balance(savingsLedger)
	availableBefore := balance(availableLedger)

	t.Log("PASS: Original wallet balances captured")

	_, err = tx.Exec(ctx, `
        UPDATE public.split_rules
        SET is_active = FALSE
        WHERE user_id = $1
        AND is_active = TRUE
    `, userID)

	if err != nil {
		t.Fatal(err)
	}

	_, err = tx.Exec(ctx, `
        INSERT INTO public.split_rules (
            user_id,
            name,
            destination_type,
            wallet_id,
            allocation_type,
            percentage_bps,
            priority,
            is_active
        )
        VALUES (
            $1,
            'Automatic Integration Savings',
            'wallet',
            $2,
            'percentage',
            2000,
            1,
            TRUE
        )
    `, userID, savingsWallet)

	if err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Temporary 20 percent savings rule created")

	receivedAt := time.Date(
		2000, 3, 15, 10, 0, 0, 0, time.UTC,
	)

	settledAt := receivedAt.Add(time.Hour)

	settlementDate := settledAt.Format(time.RFC3339Nano)

	var existingCycle bool

	err = tx.QueryRow(ctx, `
        SELECT EXISTS (
            SELECT 1
            FROM public.pay_cycles
            WHERE user_id = $1
            AND period_start = DATE '2000-03-01'
        )
    `, userID).Scan(&existingCycle)

	if err != nil || existingCycle {
		t.Fatalf("Test cycle unavailable: %v", err)
	}

	txn := squad.Transaction{
		Reference:              reference,
		VirtualAccountNumber:   accountNumber,
		PrincipalAmount:        "600100.00",
		FeeCharged:             "100.00",
		SettledAmount:          "600000.00",
		Currency:               "NGN",
		TransactionIndicator:   "C",
		TransactionDate:        receivedAt.Format(time.RFC3339Nano),
		MerchantSettlementDate: &settlementDate,
		FrozenTransaction:      json.RawMessage("false"),
	}

	txn.Customer.Identifier = customerID

	event := VerifiedEvent{
		Provider:             "squad",
		EventType:            SquadVirtualAccountNotification,
		EventReference:       reference,
		TransactionReference: reference,
	}

	var incomeResult incomeevent.RecordResult
	var salaryResult salaryexecution.Result

	ingestionCalls := 0
	executionCalls := 0

	process := squadSalaryProcess(

		func(
			workCtx context.Context,
			ref string,
		) (incomeevent.RecordResult, error) {

			ingestionCalls++

			if ref != txn.Reference {
				return incomeevent.RecordResult{},
					incomeevent.ErrInvalidPayment
			}

			result, err := incomeevent.IntegrationIngestSquadIncome(
				workCtx,
				tx,
				txn,
				squad.AmountUnitNaira,
				time.Now(),
			)

			if err == nil {
				incomeResult = result
			}

			return result, err
		},

		func(
			workCtx context.Context,
			ownerID pgtype.UUID,
			incomeID pgtype.UUID,
			trigger string,
		) (salaryexecution.Result, error) {

			executionCalls++

			if ownerID != userID ||
				trigger != "automatic" {

				return salaryexecution.Result{},
					salaryexecution.ErrInvalidRequest
			}

			result, err :=
				salaryexecution.IntegrationExecuteAutomatic(
					workCtx,
					tx,
					ownerID,
					incomeID,
				)

			if err == nil {
				salaryResult = result
			}

			return result, err
		},
	)

	// Reject an unsettled transaction before any allocation.

	txn.MerchantSettlementDate = nil

	err = process(ctx, event)

	if !errors.Is(err, squad.ErrSettlementPending) {
		t.Fatalf("Expected pending settlement, got %v", err)
	}

	if executionCalls != 0 {
		t.Fatal("Unsettled payment reached salary execution")
	}

	if balance(savingsLedger) != savingsBefore ||
		balance(availableLedger) != availableBefore {
		t.Fatal("Unsettled payment changed wallet balances")
	}

	t.Log("PASS: Unsettled income cannot trigger automatic execution")

	txn.MerchantSettlementDate = &settlementDate

	// Process the settled transaction.

	err = process(ctx, event)

	if err != nil {
		t.Fatalf("Automatic execution failed: %v", err)
	}

	if ingestionCalls != 2 || executionCalls != 1 {
		t.Fatal("Unexpected processing call count")
	}

	if incomeResult.Replayed ||
		incomeResult.Event.Status != "confirmed" ||
		incomeResult.Event.SettlementStatus != "settled" ||
		incomeResult.Event.UserID != userID ||
		incomeResult.Event.CollectionAccountID != collectionID ||
		incomeResult.Event.NetAmountKobo != 60000000 {

		t.Fatal("Incorrect automatically ingested income")
	}

	t.Log("PASS: Verified income automatically recorded and settled")

	execution := salaryResult.Execution

	if salaryResult.Replayed ||
		execution.TriggerType != "automatic" ||
		execution.Status != "completed" ||
		execution.UserID != userID ||
		execution.IncomeEventID != incomeResult.Event.ID ||
		execution.TotalAmountKobo != 60000000 ||
		execution.AllocatedAmountKobo != 12000000 {

		t.Fatal("Incorrect automatic salary execution")
	}

	t.Log("PASS: Automatic salary execution completed")

	assertBalances := func() {

		t.Helper()

		if balance(savingsLedger)-savingsBefore != 12000000 {
			t.Fatal("Incorrect automatic savings allocation")
		}

		if balance(availableLedger)-availableBefore != 48000000 {
			t.Fatal("Incorrect automatic available balance")
		}
	}

	assertBalances()

	t.Log("PASS: Savings wallet credited 12000000 kobo")
	t.Log("PASS: Available wallet credited 48000000 kobo")
	t.Log("PASS: Entire net salary accounted for")

	assertSingleExecution := func() {

		t.Helper()

		var incomeCount int
		var executionCount int
		var ledgerCount int
		var transferCount int

		err := tx.QueryRow(ctx, `
            SELECT
                (
                    SELECT COUNT(*)
                    FROM public.income_events
                    WHERE provider = 'squad'
                    AND provider_reference = $1
                ),
                (
                    SELECT COUNT(*)
                    FROM public.split_executions
                    WHERE income_event_id = $2
                ),
                (
                    SELECT COUNT(*)
                    FROM public.ledger_transactions
                    WHERE reference = $3
                ),
                (
                    SELECT COUNT(*)
                    FROM public.transfers
                    WHERE split_execution_id = $4
                )
        `, reference,
			execution.IncomeEventID,
			execution.IdempotencyKey,
			execution.ID,
		).Scan(
			&incomeCount,
			&executionCount,
			&ledgerCount,
			&transferCount,
		)

		if err != nil {
			t.Fatal(err)
		}

		if incomeCount != 1 ||
			executionCount != 1 ||
			ledgerCount != 1 ||
			transferCount != 0 {

			t.Fatalf(
				"Unexpected counts: income=%d execution=%d ledger=%d transfers=%d",
				incomeCount,
				executionCount,
				ledgerCount,
				transferCount,
			)
		}
	}

	assertSingleExecution()

	t.Log("PASS: Exactly one income and salary execution")
	t.Log("PASS: Exactly one ledger transaction")
	t.Log("PASS: No beneficiary transfers created")

	// Replay the identical payment notification.

	err = process(ctx, event)

	if err != nil {
		t.Fatalf("Automatic replay failed: %v", err)
	}

	if !incomeResult.Replayed ||
		!salaryResult.Replayed ||
		salaryResult.Execution.ID != execution.ID ||
		incomeResult.Event.ID != execution.IncomeEventID {

		t.Fatal("Incorrect automatic salary replay")
	}

	assertBalances()
	assertSingleExecution()

	t.Log("PASS: Duplicate notification safely replayed")
	t.Log("PASS: Duplicate wallet credits prevented")
	t.Log("PASS: Duplicate ledger posting prevented")

	// Reject a different amount using the original reference.

	txn.PrincipalAmount = "600200.00"
	txn.SettledAmount = "600100.00"

	callsBeforeConflict := executionCalls

	err = process(ctx, event)

	if !errors.Is(err, ErrPermanentProcessing) ||
		!errors.Is(err, incomeevent.ErrIdempotencyConflict) {

		t.Fatalf("Expected permanent payment conflict, got %v", err)
	}

	if executionCalls != callsBeforeConflict {
		t.Fatal("Conflicting payment reached salary execution")
	}

	assertBalances()
	assertSingleExecution()

	t.Log("PASS: Conflicting payment rejected without financial changes")

	// A distinct payment in the same salary cycle must
	// not trigger a second salary allocation.

	txn.PrincipalAmount = "600100.00"
	txn.SettledAmount = "600000.00"
	txn.Reference = reference + "-SECOND"

	secondEvent := event
	secondEvent.EventReference = txn.Reference
	secondEvent.TransactionReference = txn.Reference

	err = process(ctx, secondEvent)

	if !errors.Is(err, salaryexecution.ErrCycleUnavailable) {
		t.Fatalf("Expected salary cycle rejection, got %v", err)
	}

	assertBalances()
	assertSingleExecution()

	var secondExecutionCount int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.split_executions
        WHERE income_event_id = $1
    `, incomeResult.Event.ID).Scan(&secondExecutionCount)

	if err != nil || secondExecutionCount != 0 {
		t.Fatal("Second income unexpectedly executed")
	}

	t.Log("PASS: Second salary allocation in same cycle blocked")

	var cycleStatus string

	err = tx.QueryRow(ctx, `
        SELECT status
        FROM public.pay_cycles
        WHERE id = $1
        AND user_id = $2
    `, execution.PayCycleID, userID).Scan(&cycleStatus)

	if err != nil || cycleStatus != "completed" {
		t.Fatal("Wallet-only salary cycle did not complete")
	}

	t.Log("PASS: Wallet-only salary cycle completed")

	testAutomaticBeneficiaryDistribution(
		t,
		ctx,
		tx,
		userID,
		collectionID,
		savingsLedger,
		availableLedger,
		balance,
		txn,
	)

	if _, err := tx.Exec(
		ctx,
		"SET CONSTRAINTS ALL IMMEDIATE",
	); err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Deferred financial constraints validated")

	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	var remaining int

	err = pool.QueryRow(ctx, `
        SELECT
            (
                SELECT COUNT(*)
                FROM public.income_events
                WHERE collection_account_id = $1
            ) +
            (
                SELECT COUNT(*)
                FROM public.collection_accounts
                WHERE id = $1
            ) +
            (
                SELECT COUNT(*)
                FROM public.split_executions
                WHERE id = $2
            ) +
            (
                SELECT COUNT(*)
                FROM public.ledger_transactions
                WHERE reference = $3
            ) +
            (
                SELECT COUNT(*)
                FROM public.pay_cycles
                WHERE id = $4
            )
    `, collectionID,
		execution.ID,
		execution.IdempotencyKey,
		execution.PayCycleID,
	).Scan(&remaining)

	if err != nil {
		t.Fatal(err)
	}

	if remaining != 0 {
		t.Fatalf("Unexpected remaining test records: %d", remaining)
	}

	t.Log("PASS: Automatic salary test fixtures rolled back")
}
