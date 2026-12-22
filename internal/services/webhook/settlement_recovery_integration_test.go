package webhook

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSettlementRecoveryDatabaseIntegration(t *testing.T) {

	if os.Getenv("RUN_SETTLEMENT_RECOVERY_INTEGRATION") != "1" {
		t.Skip("Settlement recovery integration disabled")
	}

	databaseURL := os.Getenv("DATABASE_URL")

	if databaseURL == "" {
		t.Fatal("DATABASE_URL is missing")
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

	tx, err := pool.Begin(ctx)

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

	var provider string
	var databaseNow time.Time

	err = tx.QueryRow(ctx, `
        SELECT
            'recovery-test-' ||
            replace(gen_random_uuid()::text, '-', ''),
            NOW()
    `).Scan(&provider, &databaseNow)

	if err != nil {
		t.Fatal(err)
	}

	insert := func(reference string) db.WebhookEvent {
		t.Helper()

		event, err := q.RecordAuthenticatedWebhook(
			ctx,
			db.RecordAuthenticatedWebhookParams{
				Provider:       provider,
				EventType:      "payment.received",
				EventReference: reference,
				Payload: []byte(
					`{"transaction_reference":"TEST-PAYMENT"}`,
				),
			},
		)

		if err != nil {
			t.Fatal(err)
		}

		if event.SettlementDeferrals != 0 ||
			event.SettlementDeadline.Valid ||
			event.ReconciliationRequired {

			t.Fatal("Incorrect recovery defaults")
		}

		return event
	}

	calls := 0
	var callbackError error

	processor := &Processor{
		store:    q,
		provider: provider,
		process: func(
			ctx context.Context,
			event VerifiedEvent,
		) error {

			calls++

			if event.Provider != provider ||
				event.TransactionReference != "TEST-PAYMENT" {

				t.Fatal("Unexpected payment metadata")
			}

			return callbackError
		},
	}

	process := func(
		status string,
	) db.WebhookEvent {

		t.Helper()

		result, err := processor.ProcessNext(ctx)

		if err != nil {
			t.Fatal(err)
		}

		if !result.Found ||
			result.Event.Status != status ||
			result.Event.LeaseExpiresAt.Valid {

			t.Fatalf(
				"Expected %s, got %s",
				status,
				result.Event.Status,
			)
		}

		return result.Event
	}

	noWork := func() {
		t.Helper()

		before := calls

		result, err := processor.ProcessNext(ctx)

		if err != nil ||
			result.Found ||
			calls != before {

			t.Fatalf(
				"Unexpected processing: found=%v err=%v",
				result.Found,
				err,
			)
		}
	}

	makeDue := func(event db.WebhookEvent) {
		t.Helper()

		tag, err := tx.Exec(ctx, `
            UPDATE public.webhook_events
            SET next_attempt_at = NOW() - INTERVAL '1 minute'
            WHERE id = $1
            AND provider = $2
            AND status = 'pending'
        `, event.ID, provider)

		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("Unable to schedule fixture: %v", err)
		}
	}

	original := insert("SETTLEMENT-DELAY")

	t.Log("PASS: Settlement recovery defaults validated")

	callbackError = squad.ErrSettlementPending

	delays := []time.Duration{
		5 * time.Minute,
		15 * time.Minute,
		30 * time.Minute,
		time.Hour,
		2 * time.Hour,
		4 * time.Hour,
		4 * time.Hour,
	}

	var deferred db.WebhookEvent

	for index, delay := range delays {

		if index > 0 {
			makeDue(deferred)
		}

		deferred = process("pending")

		if deferred.ID != original.ID ||
			deferred.Attempts != int32(index+1) ||
			deferred.SettlementDeferrals != int32(index+1) ||
			deferred.ReconciliationRequired ||
			deferred.ProcessedAt.Valid ||
			!deferred.ErrorMessage.Valid ||
			deferred.ErrorMessage.String != "settlement_pending" {

			t.Fatalf(
				"Incorrect deferral state at check %d",
				index+1,
			)
		}

		if !deferred.SettlementDeadline.Valid ||
			!deferred.SettlementDeadline.Time.Equal(
				original.ReceivedAt.Time.Add(72*time.Hour),
			) {

			t.Fatal("Settlement deadline changed")
		}

		if !deferred.NextAttemptAt.Valid ||
			!deferred.NextAttemptAt.Time.Equal(
				databaseNow.Add(delay),
			) {

			t.Fatalf(
				"Incorrect recovery delay at check %d: got %v",
				index+1,
				deferred.NextAttemptAt.Time.Sub(databaseNow),
			)
		}

		if processingAttempts(deferred) != 0 {
			t.Fatal("Deferral consumed ordinary retry budget")
		}

		noWork()

		t.Logf(
			"PASS: Settlement check %d scheduled after %v",
			index+1,
			delay,
		)
	}

	t.Log("PASS: Original 72-hour deadline preserved")
	t.Log("PASS: Settlement delays excluded from retry budget")
	t.Log("PASS: Premature settlement retries prevented")

	makeDue(deferred)

	callbackError = errors.New("synthetic provider failure")

	temporary := process("pending")

	if temporary.ID != original.ID ||
		temporary.Attempts != 8 ||
		temporary.SettlementDeferrals != 7 ||
		processingAttempts(temporary) != 1 ||
		temporary.ErrorMessage.String !=
			"retryable_processing_failure" {

		t.Fatal("Incorrect ordinary retry accounting")
	}

	if !temporary.NextAttemptAt.Time.Equal(
		databaseNow.Add(5 * time.Minute),
	) {
		t.Fatal("Ordinary retry delay changed")
	}

	t.Log("PASS: Ordinary retry budget remains independent")

	makeDue(temporary)

	callbackError = nil

	completed := process("processed")

	if completed.ID != original.ID ||
		completed.Attempts != 9 ||
		completed.SettlementDeferrals != 7 ||
		!completed.ProcessedAt.Valid ||
		completed.ReconciliationRequired ||
		completed.ErrorMessage.Valid {

		t.Fatal("Delayed settlement recovery failed")
	}

	noWork()

	t.Log("PASS: Delayed settlement successfully recovered")
	t.Log("PASS: Recovered payment cannot run twice")

	reviewCases := []struct {
		reference string
		reason    error
	}{
		{"FROZEN-PAYMENT", squad.ErrFrozenPayment},
		{"UNCERTAIN-PAYMENT", squad.ErrSettlementUncertain},
		{"INVALID-SETTLEMENT", squad.ErrInvalidSettlement},
	}

	for _, item := range reviewCases {

		fixture := insert(item.reference)

		callbackError = item.reason

		reviewed := process("failed")

		if reviewed.ID != fixture.ID ||
			!reviewed.ReconciliationRequired ||
			reviewed.ProcessedAt.Valid ||
			reviewed.SettlementDeferrals != 0 ||
			!reviewed.ErrorMessage.Valid ||
			reviewed.ErrorMessage.String !=
				"payment_review_required" {

			t.Fatalf(
				"Incorrect reconciliation state for %s",
				item.reference,
			)
		}

		noWork()

		t.Logf(
			"PASS: %s routed to manual reconciliation",
			item.reference,
		)
	}

	expired := insert("EXPIRED-SETTLEMENT")

	_, err = tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET received_at = NOW() - INTERVAL '73 hours',
            attempts = 1,
            settlement_deferrals = 1,
            settlement_deadline = NOW() - INTERVAL '1 hour',
            next_attempt_at = NOW() - INTERVAL '1 minute'
        WHERE id = $1 AND provider = $2
    `, expired.ID, provider)

	if err != nil {
		t.Fatal(err)
	}

	callbackError = nil

	noWork()

	expiredRecord, err := q.GetWebhookEventByID(
		ctx,
		expired.ID,
	)

	if err != nil ||
		expiredRecord.Status != "failed" ||
		!expiredRecord.ReconciliationRequired ||
		expiredRecord.ErrorMessage.String !=
			"settlement_deadline_exceeded" ||
		expiredRecord.LeaseExpiresAt.Valid ||
		expiredRecord.ProcessedAt.Valid {

		t.Fatalf("Deadline expiration failed: %v", err)
	}

	t.Log("PASS: Expired settlement routed to reconciliation")
	t.Log("PASS: Expired settlement callback prevented")

	oldPayment := insert("OLD-FIRST-DEFERRAL")

	_, err = tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET received_at = NOW() - INTERVAL '73 hours'
        WHERE id = $1 AND provider = $2
    `, oldPayment.ID, provider)

	if err != nil {
		t.Fatal(err)
	}

	callbackError = squad.ErrSettlementPending

	late := process("failed")

	if late.ID != oldPayment.ID ||
		!late.ReconciliationRequired ||
		late.SettlementDeferrals != 1 ||
		late.ErrorMessage.String !=
			"settlement_deadline_exceeded" {

		t.Fatal("Late first deferral was incorrectly scheduled")
	}

	t.Log("PASS: Late first deferral cannot extend recovery window")

	exhausted := insert("EXHAUSTED-WITH-DEFERRALS")

	_, err = tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET attempts = 21,
            settlement_deferrals = 10,
            settlement_deadline = NOW() + INTERVAL '72 hours'
        WHERE id = $1 AND provider = $2
    `, exhausted.ID, provider)

	if err != nil {
		t.Fatal(err)
	}

	callbackError = errors.New("synthetic ordinary failure")

	limited := process("failed")

	if limited.ID != exhausted.ID ||
		limited.Attempts != 22 ||
		limited.SettlementDeferrals != 10 ||
		processingAttempts(limited) != 12 ||
		limited.ErrorMessage.String !=
			"attempt_limit_reached" {

		t.Fatal("Ordinary attempt limit was not enforced")
	}

	noWork()

	t.Log("PASS: Twelve ordinary failures still exhaust retry budget")

	stale := insert("STALE-SETTLEMENT-CLAIM")

	oldClaim, err := q.ClaimNextAuthenticatedWebhook(
		ctx,
		provider,
	)

	if err != nil || oldClaim.ID != stale.ID {
		t.Fatalf("Initial settlement claim failed: %v", err)
	}

	_, err = tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET lease_expires_at = NOW() - INTERVAL '1 minute'
        WHERE id = $1 AND provider = $2
    `, stale.ID, provider)

	if err != nil {
		t.Fatal(err)
	}

	newClaim, err := q.ClaimNextAuthenticatedWebhook(
		ctx,
		provider,
	)

	if err != nil ||
		newClaim.ID != stale.ID ||
		newClaim.Attempts != oldClaim.Attempts+1 {

		t.Fatalf("Settlement lease recovery failed: %v", err)
	}

	_, err = q.DeferWebhookSettlement(
		ctx,
		db.DeferWebhookSettlementParams{
			EventID:      oldClaim.ID,
			Provider:     provider,
			ClaimAttempt: oldClaim.Attempts,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Stale worker deferred a newer claim")
	}

	t.Log("PASS: Stale worker cannot defer settlement")

	_, err = q.RequireWebhookReconciliation(
		ctx,
		db.RequireWebhookReconciliationParams{
			EventID:      oldClaim.ID,
			Provider:     provider,
			ClaimAttempt: oldClaim.Attempts,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Stale worker modified reconciliation state")
	}

	t.Log("PASS: Stale worker cannot require reconciliation")

	_, err = q.CompleteWebhookClaim(
		ctx,
		db.CompleteWebhookClaimParams{
			EventID:      newClaim.ID,
			Provider:     provider,
			ClaimAttempt: newClaim.Attempts,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Recovered worker retains valid ownership")

	reviews, err := q.ListWebhookReconciliationRequired(
		ctx,
		db.ListWebhookReconciliationRequiredParams{
			Provider: provider,
			PageSize: 100,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(reviews) != 5 {
		t.Fatalf(
			"Expected five reconciliation records, got %d",
			len(reviews),
		)
	}

	for _, event := range reviews {
		if event.Provider != provider ||
			event.Status != "failed" ||
			!event.SignatureVerified ||
			!event.ReconciliationRequired ||
			event.ProcessedAt.Valid ||
			event.LeaseExpiresAt.Valid {

			t.Fatal("Invalid reconciliation queue record")
		}
	}

	t.Log("PASS: Exactly five payments require reconciliation")

	if _, err := tx.Exec(
		ctx,
		"SET CONSTRAINTS ALL IMMEDIATE",
	); err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Database constraints validated")

	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	var remaining int

	err = pool.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.webhook_events
        WHERE provider = $1
    `, provider).Scan(&remaining)

	if err != nil || remaining != 0 {
		t.Fatalf(
			"Settlement fixtures survived rollback: %v",
			err,
		)
	}

	t.Log("PASS: All settlement recovery fixtures rolled back")
}
