//go:build paysplit_integration

package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"
	"paysplit/internal/services/incomeevent"
	"paysplit/internal/services/salaryexecution"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func testWorkerSalaryRecovery(
	t *testing.T,
	ctx context.Context,
	tx pgx.Tx,
	userID pgtype.UUID,
	collectionID pgtype.UUID,
	beneficiaryID pgtype.UUID,
	savingsLedger pgtype.UUID,
	availableLedger pgtype.UUID,
	balance func(pgtype.UUID) int64,
	reserveBalance func() int64,
	txn *squad.Transaction,
	process ProcessFunc,
	incomeResult *incomeevent.RecordResult,
	salaryResult *salaryexecution.Result,
) {

	t.Helper()

	original := *txn
	previousIncome := *incomeResult
	previousSalary := *salaryResult

	defer func() {
		*txn = original
		*incomeResult = previousIncome
		*salaryResult = previousSalary
	}()

	*incomeResult = incomeevent.RecordResult{}
	*salaryResult = salaryexecution.Result{}

	q := db.New(tx)

	var provider string
	var existingCycle bool

	err := tx.QueryRow(ctx, `
        SELECT
            'wtest-' ||
            replace(gen_random_uuid()::text, '-', ''),
            EXISTS (
                SELECT 1
                FROM public.pay_cycles
                WHERE user_id = $1
                AND period_start = DATE '2000-05-01'
            )
    `, userID).Scan(&provider, &existingCycle)

	if err != nil || existingCycle {
		t.Fatalf("Worker salary test cycle unavailable: %v", err)
	}

	received := time.Date(
		2000, 5, 15, 10, 0, 0, 0, time.UTC,
	)

	settled := received.Add(time.Hour).
		Format(time.RFC3339Nano)

	txn.Reference = original.Reference + "-WORKER"
	txn.PrincipalAmount = "600100.00"
	txn.FeeCharged = "100.00"
	txn.SettledAmount = "600000.00"
	txn.TransactionDate = received.Format(time.RFC3339Nano)
	txn.MerchantSettlementDate = nil
	txn.FrozenTransaction = json.RawMessage("false")

	payload, err := json.Marshal(eventMetadata{
		TransactionReference: txn.Reference,
	})

	if err != nil {
		t.Fatal(err)
	}

	fixture, err := q.RecordAuthenticatedWebhook(
		ctx,
		db.RecordAuthenticatedWebhookParams{
			Provider:       provider,
			EventType:      SquadVirtualAccountNotification,
			EventReference: txn.Reference,
			Payload:        payload,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if fixture.Status != "pending" ||
		!fixture.SignatureVerified ||
		fixture.Attempts != 0 {
		t.Fatal("Incorrect initial worker webhook state")
	}

	t.Log("PASS: Isolated authenticated salary webhook recorded")

	savingsBefore := balance(savingsLedger)
	availableBefore := balance(availableLedger)
	reserveBefore := reserveBalance()

	assertBalances := func(
		savings int64,
		available int64,
		reserve int64,
	) {
		t.Helper()

		if balance(savingsLedger)-savingsBefore != savings {
			t.Fatal("Unexpected worker savings balance")
		}

		if balance(availableLedger)-availableBefore != available {
			t.Fatal("Unexpected worker available balance")
		}

		if reserveBalance()-reserveBefore != reserve {
			t.Fatal("Unexpected worker beneficiary reserve")
		}
	}

	getEvent := func() db.WebhookEvent {
		t.Helper()

		event, err := q.GetWebhookEventByID(
			ctx,
			fixture.ID,
		)

		if err != nil {
			t.Fatal(err)
		}

		if event.Provider != provider ||
			event.EventReference != txn.Reference ||
			!event.SignatureVerified {
			t.Fatal("Worker webhook identity changed")
		}

		return event
	}

	calls := 0

	runStep := func(
		interrupt bool,
		expectedMessage string,
		expectedError error,
	) {
		t.Helper()

		runCtx, stop := context.WithTimeout(
			ctx,
			90*time.Second,
		)
		defer stop()

		before := calls
		interrupted := false
		var reported string
		var callbackErr error

		processor := &Processor{
			store:    q,
			provider: provider,

			process: func(
				workCtx context.Context,
				event VerifiedEvent,
			) error {

				calls++

				if calls != before+1 {
					t.Fatal("Worker repeated an unexpected callback")
				}

				if event.Provider != provider ||
					event.EventType != SquadVirtualAccountNotification ||
					event.EventReference != txn.Reference ||
					event.TransactionReference != txn.Reference {

					t.Fatal("Worker received incorrect salary metadata")
				}

				// Queue isolation is test-only. The salary callback
				// expects the real Squad provider identity.
				event.Provider = "squad"

				callbackErr = process(workCtx, event)

				if interrupt && callbackErr == nil {
					interrupted = true

					// Simulate shutdown after salary execution
					// but before webhook completion.
					stop()
				}

				return callbackErr
			},
		}

		worker, err := NewWorker(
			processor,
			time.Second,
			func(message string) {

				switch message {
				case "Webhook worker started",
					"Webhook worker stopped":
					return
				}

				reported = message
				stop()
			},
		)

		if err != nil {
			t.Fatal(err)
		}

		if err := worker.Run(runCtx); err != nil {
			t.Fatalf("Worker execution failed: %v", err)
		}

		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			t.Fatal("Worker integration step timed out")
		}

		if calls != before+1 {
			t.Fatal("Incorrect worker callback count")
		}

		if !errors.Is(callbackErr, expectedError) {
			t.Fatalf(
				"Unexpected salary callback error: %v",
				callbackErr,
			)
		}

		if interrupted != interrupt {
			t.Fatal("Worker interruption state incorrect")
		}

		if reported != expectedMessage {
			t.Fatalf(
				"Expected worker report %q, got %q",
				expectedMessage,
				reported,
			)
		}
	}

	// Phase 1: settlement has not arrived.

	runStep(
		false,
		"Settlement verification deferred",
		squad.ErrSettlementPending,
	)

	deferred := getEvent()

	if deferred.Status != "pending" ||
		deferred.Attempts != 1 ||
		deferred.SettlementDeferrals != 1 ||
		!deferred.SettlementDeadline.Valid ||
		!deferred.NextAttemptAt.Valid ||
		deferred.LeaseExpiresAt.Valid ||
		deferred.ProcessedAt.Valid ||
		deferred.ReconciliationRequired ||
		deferred.ErrorMessage.String != "settlement_pending" {

		t.Fatal("Incorrect pending settlement state")
	}

	if processingAttempts(deferred) != 0 {
		t.Fatal("Settlement consumed an ordinary retry")
	}

	var pendingIncome int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.income_events
        WHERE provider = 'squad'
        AND provider_reference = $1
    `, txn.Reference).Scan(&pendingIncome)

	if err != nil || pendingIncome != 0 {
		t.Fatalf("Pending settlement created income: %v", err)
	}

	assertBalances(0, 0, 0)

	t.Log("PASS: Worker deferred unsettled salary")
	t.Log("PASS: Pending settlement created no income")
	t.Log("PASS: Pending settlement created no wallet credits")
	t.Log("PASS: Pending settlement created no beneficiary reserve")

	// Phase 2: simulate the scheduled retry becoming due.

	tag, err := tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET next_attempt_at = NOW() - INTERVAL '1 minute'
        WHERE id = $1
        AND provider = $2
        AND status = 'pending'
        AND attempts = 1
    `, fixture.ID, provider)

	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("Unable to schedule settlement recovery: %v", err)
	}

	txn.MerchantSettlementDate = &settled

	runStep(true, "", nil)

	abandoned := getEvent()

	if abandoned.Status != "processing" ||
		abandoned.Attempts != 2 ||
		abandoned.SettlementDeferrals != 1 ||
		!abandoned.LeaseExpiresAt.Valid ||
		abandoned.ProcessedAt.Valid ||
		abandoned.ReconciliationRequired {

		t.Fatal("Interrupted webhook lost its processing lease")
	}

	if incomeResult.Replayed ||
		incomeResult.Event.CollectionAccountID != collectionID ||
		incomeResult.Event.Status != "confirmed" ||
		incomeResult.Event.SettlementStatus != "settled" {

		t.Fatal("Worker failed to record settled income")
	}

	execution := salaryResult.Execution
	incomeID := incomeResult.Event.ID

	if salaryResult.Replayed ||
		!incomeID.Valid ||
		!execution.ID.Valid ||
		execution.UserID != userID ||
		execution.IncomeEventID != incomeID ||
		execution.TriggerType != "automatic" ||
		execution.Status != "processing" ||
		execution.TotalAmountKobo != 60000000 ||
		execution.AllocatedAmountKobo != 22000000 {

		t.Fatal("Incorrect worker salary execution")
	}

	t.Log("PASS: Worker recorded confirmed settled income")
	t.Log("PASS: Automatic salary execution completed allocation")
	t.Log("PASS: Worker interrupted before webhook completion")
	t.Log("PASS: Interrupted webhook remains recoverable")

	var transferID pgtype.UUID

	assertFinancialState := func() {
		t.Helper()

		assertBalances(
			12000000,
			38000000,
			10000000,
		)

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
				"Expected one worker transfer, got %d",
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

			t.Fatal("Incorrect worker beneficiary transfer")
		}

		if !transfer.ID.Valid {
			t.Fatal("Missing beneficiary transfer identity")
		}

		if transferID.Valid && transfer.ID != transferID {
			t.Fatal("Recovery replaced the existing transfer")
		}

		transferID = transfer.ID

		var incomeCount int
		var executionCount int
		var ledgerCount int
		var cycleStatus string

		err = tx.QueryRow(ctx, `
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
                    SELECT status
                    FROM public.pay_cycles
                    WHERE id = $4
                    AND user_id = $5
                )
        `,
			txn.Reference,
			incomeID,
			execution.IdempotencyKey,
			execution.PayCycleID,
			userID,
		).Scan(
			&incomeCount,
			&executionCount,
			&ledgerCount,
			&cycleStatus,
		)

		if err != nil {
			t.Fatal(err)
		}

		if incomeCount != 1 ||
			executionCount != 1 ||
			ledgerCount != 1 {

			t.Fatal("Duplicate worker financial records detected")
		}

		if cycleStatus != "processing" {
			t.Fatal("Worker completed salary cycle before payout")
		}
	}

	assertFinancialState()

	t.Log("PASS: Savings credited 12000000 kobo")
	t.Log("PASS: Available wallet credited 38000000 kobo")
	t.Log("PASS: Beneficiary reserve credited 10000000 kobo")
	t.Log("PASS: Exactly one pending beneficiary transfer")

	// An active lease must prevent another claim.

	_, err = q.ClaimNextAuthenticatedWebhook(
		ctx,
		provider,
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Active worker lease allowed duplicate processing")
	}

	t.Log("PASS: Active worker lease prevents premature recovery")

	// Phase 3: simulate expiry of the abandoned lease.

	tag, err = tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET lease_expires_at = NOW() - INTERVAL '1 minute'
        WHERE id = $1
        AND provider = $2
        AND status = 'processing'
        AND attempts = 2
        AND processed_at IS NULL
    `, fixture.ID, provider)

	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("Unable to expire worker test lease: %v", err)
	}

	*incomeResult = incomeevent.RecordResult{}
	*salaryResult = salaryexecution.Result{}

	runStep(
		false,
		"Webhook processing completed",
		nil,
	)

	recovered := getEvent()

	if recovered.Status != "processed" ||
		recovered.Attempts != 3 ||
		recovered.SettlementDeferrals != 1 ||
		!recovered.ProcessedAt.Valid ||
		recovered.LeaseExpiresAt.Valid ||
		recovered.ReconciliationRequired ||
		recovered.ErrorMessage.Valid {

		t.Fatal("Recovered worker failed to complete webhook")
	}

	if !incomeResult.Replayed ||
		incomeResult.Event.ID != incomeID {

		t.Fatal("Worker recovery failed to reuse income")
	}

	if !salaryResult.Replayed ||
		salaryResult.Execution.ID != execution.ID ||
		salaryResult.Execution.IncomeEventID != incomeID ||
		salaryResult.Execution.Status != "processing" {

		t.Fatal("Worker recovery failed to reuse salary execution")
	}

	assertFinancialState()

	t.Log("PASS: Replacement worker recovered abandoned webhook")
	t.Log("PASS: Existing income safely reused")
	t.Log("PASS: Existing salary execution safely reused")
	t.Log("PASS: Duplicate savings credits prevented")
	t.Log("PASS: Duplicate available credits prevented")
	t.Log("PASS: Duplicate beneficiary reservations prevented")
	t.Log("PASS: Original pending transfer identity preserved")
	t.Log("PASS: Exactly one ledger transaction preserved")
	t.Log("PASS: Webhook marked processed after recovery")
	t.Log("PASS: Salary cycle still awaits beneficiary payout")

	_, err = q.ClaimNextAuthenticatedWebhook(
		ctx,
		provider,
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Completed worker webhook was reclaimed")
	}

	if calls != 3 {
		t.Fatalf(
			"Expected three worker callbacks, got %d",
			calls,
		)
	}

	t.Log("PASS: Completed salary webhook cannot be reclaimed")
	t.Log("PASS: Connected worker salary recovery validated")
}
