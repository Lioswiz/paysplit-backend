//go:build paysplit_integration

package webhook

import (
	"context"
	"errors"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"
	"paysplit/internal/services/beneficiary"
	"paysplit/internal/services/incomeevent"
	"paysplit/internal/services/salaryexecution"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func testAutomaticBeneficiaryDistribution(
	t *testing.T,
	ctx context.Context,
	tx pgx.Tx,
	userID pgtype.UUID,
	collectionID pgtype.UUID,
	savingsLedger pgtype.UUID,
	availableLedger pgtype.UUID,
	balance func(pgtype.UUID) int64,
	original squad.Transaction,
) {

	t.Helper()

	var beneficiaryID pgtype.UUID

	err := tx.QueryRow(ctx, `
        INSERT INTO public.beneficiaries (
            user_id,
            name,
            bank_name,
            bank_code,
            account_name,
            account_number,
            provider,
            is_verified,
            status
        )
        VALUES (
            $1,
            'Automatic Integration Beneficiary',
            'Integration Test Bank',
            '100004',
            'TEST ONLY',
            lpad(
                floor(random()*10000000000)::bigint::text,
                10, '0'
            ),
            'squad',
            FALSE,
            'active'
        )
        RETURNING id
    `, userID).Scan(&beneficiaryID)

	if err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Synthetic beneficiary created")

	_, err = tx.Exec(ctx, `
        INSERT INTO public.split_rules (
            user_id,
            name,
            destination_type,
            beneficiary_id,
            allocation_type,
            fixed_amount_kobo,
            priority,
            is_active
        )
        VALUES (
            $1,
            'Automatic Family Support',
            'beneficiary',
            $2,
            'fixed',
            10000000,
            2,
            TRUE
        )
    `, userID, beneficiaryID)

	if err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Fixed beneficiary allocation rule created")

	var existingCycle bool

	err = tx.QueryRow(ctx, `
        SELECT EXISTS (
            SELECT 1
            FROM public.pay_cycles
            WHERE user_id = $1
            AND period_start = DATE '2000-04-01'
        )
    `, userID).Scan(&existingCycle)

	if err != nil || existingCycle {
		t.Fatalf("Beneficiary test cycle unavailable: %v", err)
	}

	receivedAt := time.Date(
		2000, 4, 15, 10, 0, 0, 0, time.UTC,
	)

	settledDate := receivedAt.Add(time.Hour).
		Format(time.RFC3339Nano)

	txn := original

	txn.Reference = original.Reference + "-BEN"
	txn.PrincipalAmount = "600100.00"
	txn.FeeCharged = "100.00"
	txn.SettledAmount = "600000.00"
	txn.TransactionDate = receivedAt.Format(time.RFC3339Nano)
	txn.MerchantSettlementDate = &settledDate

	event := VerifiedEvent{
		Provider:             "squad",
		EventType:            SquadVirtualAccountNotification,
		EventReference:       txn.Reference,
		TransactionReference: txn.Reference,
	}

	reserveBalance := func() int64 {

		t.Helper()

		var amount int64

		err := tx.QueryRow(ctx, `
            SELECT COALESCE(
                SUM(
                    CASE WHEN le.entry_type = 'credit'
                        THEN le.amount_kobo
                        ELSE -le.amount_kobo
                    END
                ), 0
            )::bigint
            FROM public.ledger_accounts la
            LEFT JOIN public.ledger_entries le
                ON le.account_id = la.id
            WHERE la.user_id = $1
            AND la.account_code =
                'salary-reserve:' || $1::uuid::text
        `, userID).Scan(&amount)

		if err != nil {
			t.Fatal(err)
		}

		return amount
	}

	savingsBefore := balance(savingsLedger)
	availableBefore := balance(availableLedger)
	reserveBefore := reserveBalance()

	var incomeResult incomeevent.RecordResult
	var salaryResult salaryexecution.Result

	process := squadSalaryProcess(

		func(
			workCtx context.Context,
			reference string,
		) (incomeevent.RecordResult, error) {

			if reference != txn.Reference {
				return incomeevent.RecordResult{},
					incomeevent.ErrInvalidPayment
			}

			result, err :=
				incomeevent.IntegrationIngestSquadIncome(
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

			if ownerID != userID ||
				trigger != "automatic" {

				return salaryexecution.Result{},
					salaryexecution.ErrInvalidRequest
			}

			// Separate savepoint simulates execution rollback
			// while preserving the already recorded income.
			savepoint, err := tx.Begin(workCtx)

			if err != nil {
				return salaryexecution.Result{}, err
			}

			result, err :=
				salaryexecution.IntegrationExecuteAutomatic(
					workCtx,
					savepoint,
					ownerID,
					incomeID,
				)

			if err != nil {

				if rollbackErr := savepoint.Rollback(
					workCtx,
				); rollbackErr != nil {
					return salaryexecution.Result{}, rollbackErr
				}

				return salaryexecution.Result{}, err
			}

			if err := savepoint.Commit(workCtx); err != nil {
				return salaryexecution.Result{}, err
			}

			salaryResult = result

			return result, nil
		},
	)

	// Reject unverified beneficiary.

	err = process(ctx, event)

	if !errors.Is(
		err,
		salaryexecution.ErrDestinationUnavailable,
	) {
		t.Fatalf(
			"Expected unverified beneficiary rejection, got %v",
			err,
		)
	}

	if incomeResult.Event.CollectionAccountID != collectionID ||
		incomeResult.Event.Status != "confirmed" ||
		incomeResult.Event.SettlementStatus != "settled" {

		t.Fatal("Verified income was not preserved")
	}

	t.Log("PASS: Unverified beneficiary blocked automatic execution")
	t.Log("PASS: Confirmed income preserved after execution failure")

	if balance(savingsLedger) != savingsBefore ||
		balance(availableLedger) != availableBefore ||
		reserveBalance() != reserveBefore {

		t.Fatal("Rejected execution changed financial balances")
	}

	var rejectedExecutions int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.split_executions
        WHERE income_event_id = $1
    `, incomeResult.Event.ID).Scan(&rejectedExecutions)

	if err != nil || rejectedExecutions != 0 {
		t.Fatal("Rejected execution created a salary record")
	}

	t.Log("PASS: Rejected execution left no wallet or reserve changes")

	// Synthetic verification applies only to this temporary
	// beneficiary created inside the rollback-only transaction.

	tag, err := tx.Exec(ctx, `
        UPDATE public.beneficiaries
        SET is_verified = TRUE,
            recipient_code = gen_random_uuid()::text
        WHERE id = $1
        AND user_id = $2
        AND provider = 'squad'
        AND is_verified = FALSE
    `, beneficiaryID, userID)

	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("Synthetic beneficiary verification failed: %v", err)
	}

	t.Log("PASS: Temporary beneficiary fixture marked verified")

	// A verified flag alone must not authorize salary allocation.
	originalIncomeID := incomeResult.Event.ID

	err = process(ctx, event)

	if !errors.Is(
		err,
		salaryexecution.ErrDestinationUnavailable,
	) {
		t.Fatalf(
			"Expected missing evidence rejection, got %v",
			err,
		)
	}

	if !incomeResult.Replayed ||
		incomeResult.Event.ID != originalIncomeID ||
		incomeResult.Event.SettlementStatus != "settled" {
		t.Fatal("Confirmed income was not preserved")
	}

	if balance(savingsLedger) != savingsBefore ||
		balance(availableLedger) != availableBefore ||
		reserveBalance() != reserveBefore {
		t.Fatal("Missing evidence changed financial balances")
	}

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.split_executions
        WHERE income_event_id = $1
    `, originalIncomeID).Scan(&rejectedExecutions)

	if err != nil || rejectedExecutions != 0 {
		t.Fatal("Missing evidence created a salary execution")
	}

	var missingEvidenceTransfers int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.transfers
        WHERE beneficiary_id = $1
        AND user_id = $2
    `, beneficiaryID, userID).Scan(&missingEvidenceTransfers)

	if err != nil || missingEvidenceTransfers != 0 {
		t.Fatal("Missing evidence created a transfer")
	}

	var missingEvidenceLedger int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.ledger_transactions
        WHERE reference = 'salary:' || $1::uuid::text
    `, originalIncomeID).Scan(&missingEvidenceLedger)

	if err != nil || missingEvidenceLedger != 0 {
		t.Fatal("Missing evidence created a ledger posting")
	}

	t.Log("PASS: Missing evidence blocked automatic execution")
	t.Log("PASS: Confirmed income preserved without financial changes")

	verifiedBeneficiary, err := db.New(tx).GetUserBeneficiary(
		ctx,
		db.GetUserBeneficiaryParams{
			ID:     beneficiaryID,
			UserID: userID,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	fingerprint, err := beneficiary.DetailsFingerprint(
		verifiedBeneficiary,
		"squad",
		"sandbox",
	)

	if err != nil {
		t.Fatal(err)
	}

	_, err = tx.Exec(ctx, `
    INSERT INTO public.beneficiary_verifications (
        user_id,
        beneficiary_id,
        provider,
        environment,
        bank_code,
        request_id,
        status,
        name_matched,
        verified_at,
        details_fingerprint
    )
    VALUES (
        $1, $2, 'squad', 'sandbox', $3,
        gen_random_uuid(), 'verified',
        TRUE, NOW(), $4
    )
`, userID, beneficiaryID,
		verifiedBeneficiary.BankCode,
		fingerprint,
	)

	if err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Synthetic verification evidence recorded")

	// Every rejected retry must preserve the original income
	// without creating financial side effects.
	assertRejectedRetry := func(label string) {
		t.Helper()

		retryErr := process(ctx, event)

		if !errors.Is(
			retryErr,
			salaryexecution.ErrDestinationUnavailable,
		) {
			t.Fatalf("%s: unexpected result: %v", label, retryErr)
		}

		if !incomeResult.Replayed ||
			incomeResult.Event.ID != originalIncomeID ||
			incomeResult.Event.Status != "confirmed" ||
			incomeResult.Event.SettlementStatus != "settled" {
			t.Fatal("Original confirmed income was not preserved")
		}

		if balance(savingsLedger) != savingsBefore ||
			balance(availableLedger) != availableBefore ||
			reserveBalance() != reserveBefore {
			t.Fatal("Rejected retry changed financial balances")
		}

		var executions, transfers, postings int

		queryErr := tx.QueryRow(ctx, `
            SELECT
                (
                    SELECT COUNT(*)
                    FROM public.split_executions
                    WHERE income_event_id = $1
                ),
                (
                    SELECT COUNT(*)
                    FROM public.transfers
                    WHERE beneficiary_id = $2
                    AND user_id = $3
                ),
                (
                    SELECT COUNT(*)
                    FROM public.ledger_transactions
                    WHERE reference = 'salary:' || $1::uuid::text
                )
        `, originalIncomeID, beneficiaryID, userID).Scan(
			&executions,
			&transfers,
			&postings,
		)

		if queryErr != nil ||
			executions != 0 ||
			transfers != 0 ||
			postings != 0 {
			t.Fatal("Rejected retry created financial records")
		}

		t.Logf("PASS: %s", label)
	}

	// Expire the synthetic verification evidence.
	expiredTag, err := tx.Exec(ctx, `
        UPDATE public.beneficiary_verifications
        SET created_at = statement_timestamp() - INTERVAL '31 days',
            verified_at = statement_timestamp() - INTERVAL '31 days',
            updated_at = statement_timestamp() - INTERVAL '31 days'
        WHERE beneficiary_id = $1
        AND user_id = $2
        AND status = 'verified'
    `, beneficiaryID, userID)

	if err != nil || expiredTag.RowsAffected() != 1 {
		t.Fatalf("Unable to expire synthetic evidence: %v", err)
	}

	assertRejectedRetry(
		"Expired evidence blocked automatic execution",
	)

	// Record fresh synthetic evidence without contacting Squad.
	recordFreshEvidence := func() {
		t.Helper()

		_, insertErr := tx.Exec(ctx, `
            INSERT INTO public.beneficiary_verifications (
                user_id,
                beneficiary_id,
                provider,
                environment,
                bank_code,
                request_id,
                status,
                name_matched,
                verified_at,
                created_at,
                updated_at,
                details_fingerprint
            )
            VALUES (
                $1, $2, 'squad', 'sandbox', $3,
                gen_random_uuid(), 'verified', TRUE,
                statement_timestamp(),
                statement_timestamp(),
                statement_timestamp(),
                $4
            )
        `, userID, beneficiaryID,
			verifiedBeneficiary.BankCode, fingerprint)

		if insertErr != nil {
			t.Fatal(insertErr)
		}
	}

	recordFreshEvidence()

	// A newer unsuccessful attempt must block older evidence,
	// even when that older evidence has not expired.
	_, err = tx.Exec(ctx, `
        INSERT INTO public.beneficiary_verifications (
            user_id,
            beneficiary_id,
            provider,
            environment,
            bank_code,
            request_id,
            status,
            failure_reason,
            created_at,
            updated_at
        )
        VALUES (
            $1, $2, 'squad', 'sandbox', $3,
            gen_random_uuid(), 'failed',
            'provider_unavailable',
            statement_timestamp(),
            statement_timestamp()
        )
    `, userID, beneficiaryID, verifiedBeneficiary.BankCode)

	if err != nil {
		t.Fatal(err)
	}

	assertRejectedRetry(
		"Newer failed verification blocked automatic execution",
	)

	recordFreshEvidence()

	t.Log("PASS: Fresh synthetic verification restored")
	t.Log("PASS: Original income preserved through rejected retries")
	t.Log("PASS: Rejected retries produced no financial changes")

	// Retry the original payment after destination recovery.

	err = process(ctx, event)

	if err != nil {
		t.Fatalf("Automatic beneficiary execution failed: %v", err)
	}

	if !incomeResult.Replayed {
		t.Fatal("Expected existing confirmed income to be reused")
	}

	execution := salaryResult.Execution

	if salaryResult.Replayed ||
		execution.UserID != userID ||
		execution.IncomeEventID != incomeResult.Event.ID ||
		execution.TriggerType != "automatic" ||
		execution.Status != "processing" ||
		execution.TotalAmountKobo != 60000000 ||
		execution.AllocatedAmountKobo != 22000000 {

		t.Fatal("Incorrect automatic beneficiary execution")
	}

	t.Log("PASS: Automatic execution recovered successfully")
	t.Log("PASS: Salary execution remains processing")

	assertBalances := func() {

		t.Helper()

		if balance(savingsLedger)-savingsBefore != 12000000 {
			t.Fatal("Incorrect savings allocation")
		}

		if balance(availableLedger)-availableBefore != 38000000 {
			t.Fatal("Incorrect available allocation")
		}

		if reserveBalance()-reserveBefore != 10000000 {
			t.Fatal("Incorrect beneficiary reserve")
		}
	}

	assertBalances()

	t.Log("PASS: Savings credited 12000000 kobo")
	t.Log("PASS: Available wallet credited 38000000 kobo")
	t.Log("PASS: Beneficiary reserve credited 10000000 kobo")

	assertTransfer := func() {

		t.Helper()

		q := db.New(tx)

		transfers, err := q.ListSalaryExecutionTransfers(
			ctx,
			db.ListSalaryExecutionTransfersParams{
				UserID:           userID,
				SplitExecutionID: execution.ID,
			},
		)

		if err != nil {
			t.Fatal(err)
		}

		if len(transfers) != 1 {
			t.Fatalf(
				"Expected one transfer, got %d",
				len(transfers),
			)
		}

		transfer := transfers[0]

		if transfer.UserID != userID ||
			transfer.BeneficiaryID != beneficiaryID ||
			transfer.SplitExecutionID != execution.ID ||
			transfer.AmountKobo != 10000000 ||
			transfer.Currency != "NGN" ||
			transfer.Provider != "squad" ||
			transfer.Environment != "sandbox" ||
			transfer.Status != "pending" ||
			transfer.ProviderReference.Valid {

			t.Fatal("Incorrect pending beneficiary transfer")
		}

		var ledgerCount int
		var executionCount int
		var incomeCount int

		err = tx.QueryRow(ctx, `
            SELECT
                (
                    SELECT COUNT(*)
                    FROM public.ledger_transactions
                    WHERE reference = $1
                ),
                (
                    SELECT COUNT(*)
                    FROM public.split_executions
                    WHERE income_event_id = $2
                ),
                (
                    SELECT COUNT(*)
                    FROM public.income_events
                    WHERE provider = 'squad'
                    AND provider_reference = $3
                )
        `, execution.IdempotencyKey,
			execution.IncomeEventID,
			txn.Reference,
		).Scan(
			&ledgerCount,
			&executionCount,
			&incomeCount,
		)

		if err != nil {
			t.Fatal(err)
		}

		if ledgerCount != 1 ||
			executionCount != 1 ||
			incomeCount != 1 {

			t.Fatal("Duplicate financial records detected")
		}
	}

	assertTransfer()

	t.Log("PASS: Exactly one pending beneficiary transfer")
	t.Log("PASS: Exactly one income, execution and ledger posting")

	// Replay an already executed notification.

	err = process(ctx, event)

	if err != nil {
		t.Fatalf("Beneficiary replay failed: %v", err)
	}

	if !incomeResult.Replayed ||
		!salaryResult.Replayed ||
		salaryResult.Execution.ID != execution.ID {

		t.Fatal("Incorrect beneficiary execution replay")
	}

	assertBalances()
	assertTransfer()

	t.Log("PASS: Duplicate beneficiary notification safely replayed")
	t.Log("PASS: Duplicate wallet credits prevented")
	t.Log("PASS: Duplicate beneficiary reservation prevented")
	t.Log("PASS: Duplicate transfer creation prevented")

	var cycleStatus string

	err = tx.QueryRow(ctx, `
        SELECT status
        FROM public.pay_cycles
        WHERE id = $1
        AND user_id = $2
    `, execution.PayCycleID, userID).Scan(&cycleStatus)

	if err != nil || cycleStatus != "processing" {
		t.Fatal("Salary cycle completed before payout confirmation")
	}

	t.Log("PASS: Salary cycle awaits beneficiary payout")

	// Exercise background processing using the verified fixture.
	testWorkerSalaryRecovery(
		t,
		ctx,
		tx,
		userID,
		collectionID,
		beneficiaryID,
		savingsLedger,
		availableLedger,
		balance,
		reserveBalance,
		&txn,
		process,
		&incomeResult,
		&salaryResult,
	)
}
