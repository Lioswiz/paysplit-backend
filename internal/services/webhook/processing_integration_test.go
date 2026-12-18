package webhook

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestWebhookProcessingDatabaseIntegration(t *testing.T) {
	if os.Getenv("RUN_WEBHOOK_INTEGRATION") != "1" {
		t.Skip("Webhook database integration disabled")
	}

	databaseURL := os.Getenv("DATABASE_URL")

	if databaseURL == "" {
		t.Fatal("DATABASE_URL is missing")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		240*time.Second,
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

	// Unique synthetic provider isolates all test events.
	var provider string

	err = tx.QueryRow(ctx, `
        SELECT 'webhook-test-' ||
            replace(gen_random_uuid()::text, '-', '')
    `).Scan(&provider)

	if err != nil {
		t.Fatal(err)
	}

	insert := func(
		reference string,
		payload string,
	) db.WebhookEvent {

		t.Helper()

		event, err := q.RecordAuthenticatedWebhook(
			ctx,
			db.RecordAuthenticatedWebhookParams{
				Provider:       provider,
				EventType:      "payment.received",
				EventReference: reference,
				Payload:        []byte(payload),
			},
		)

		if err != nil {
			t.Fatal(err)
		}

		return event
	}

	calls := 0

	success := func(
		ctx context.Context,
		event VerifiedEvent,
	) error {

		calls++

		if event.Provider != provider ||
			event.TransactionReference != "TEST-PAYMENT" {

			t.Fatal("Incorrect authenticated metadata")
		}

		return nil
	}

	p := &Processor{
		store:    q,
		provider: provider,
		process:  success,
	}

	process := func(
		expected string,
	) db.WebhookEvent {

		t.Helper()

		result, err := p.ProcessNext(ctx)

		if err != nil {
			t.Fatal(err)
		}

		if !result.Found ||
			result.Event.Status != expected ||
			result.Event.LeaseExpiresAt.Valid {

			t.Fatalf(
				"Expected status %s, got %s",
				expected,
				result.Event.Status,
			)
		}

		return result.Event
	}

	noWork := func() {
		t.Helper()

		before := calls

		result, err := p.ProcessNext(ctx)

		if err != nil ||
			result.Found ||
			calls != before {

			t.Fatalf(
				"Unexpected claim: found=%v err=%v",
				result.Found,
				err,
			)
		}
	}

	const payload = `{"transaction_reference":"TEST-PAYMENT"}`

	// Unverified events must never be processed.
	_, err = tx.Exec(ctx, `
        INSERT INTO public.webhook_events (
            provider,
            event_type,
            event_reference,
            payload,
            signature_verified
        )
        VALUES (
            $1,
            'payment.received',
            'UNVERIFIED',
            '{}'::jsonb,
            FALSE
        )
    `, provider)

	if err != nil {
		t.Fatal(err)
	}

	noWork()

	t.Log("PASS: Unverified webhook ignored")

	first := insert("SUCCESS", payload)

	completed := process("processed")

	if completed.ID != first.ID ||
		completed.Attempts != 1 ||
		!completed.ProcessedAt.Valid ||
		calls != 1 {

		t.Fatal("Incorrect successful processing")
	}

	t.Log("PASS: Authenticated webhook processed")

	noWork()

	t.Log("PASS: Completed webhook cannot be processed again")

	// Temporary failure schedules a retry.
	retryEvent := insert("RETRY", payload)

	p.process = func(
		context.Context,
		VerifiedEvent,
	) error {

		calls++

		return errors.New("synthetic temporary failure")
	}

	retried := process("pending")

	if retried.ID != retryEvent.ID ||
		retried.Attempts != 1 ||
		retried.ProcessedAt.Valid ||
		!retried.ErrorMessage.Valid ||
		retried.ErrorMessage.String !=
			"retryable_processing_failure" {

		t.Fatal("Incorrect retry state")
	}

	noWork()

	t.Log("PASS: Retry delay enforced")

	// Simulate the retry interval without waiting.
	_, err = tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET next_attempt_at = NOW() - INTERVAL '1 minute'
        WHERE id = $1 AND provider = $2
    `, retryEvent.ID, provider)

	if err != nil {
		t.Fatal(err)
	}

	p.process = success

	recovered := process("processed")

	if recovered.ID != retryEvent.ID ||
		recovered.Attempts != 2 {

		t.Fatal("Incorrect recovered event")
	}

	t.Log("PASS: Scheduled retry completed")

	// Permanent errors must not be retried.
	permanent := insert("PERMANENT", payload)

	p.process = func(
		context.Context,
		VerifiedEvent,
	) error {
		calls++
		return ErrPermanentProcessing
	}

	failed := process("failed")

	if failed.ID != permanent.ID ||
		failed.ProcessedAt.Valid {

		t.Fatal("Incorrect permanent failure")
	}

	noWork()

	t.Log("PASS: Permanent failure not retried")

	// Invalid stored metadata must not reach the callback.
	malformed := insert("MALFORMED", `{}`)

	before := calls

	p.process = success

	invalid := process("failed")

	if invalid.ID != malformed.ID ||
		calls != before {

		t.Fatal("Malformed event reached processor")
	}

	t.Log("PASS: Malformed metadata rejected")

	// Recover an abandoned processing lease.
	abandoned := insert("ABANDONED", payload)

	oldClaim, err := q.ClaimNextAuthenticatedWebhook(
		ctx,
		provider,
	)

	if err != nil ||
		oldClaim.ID != abandoned.ID ||
		oldClaim.Attempts != 1 {

		t.Fatalf("Initial claim failed: %v", err)
	}

	_, err = q.ClaimNextAuthenticatedWebhook(
		ctx,
		provider,
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Active lease allowed another claim")
	}

	t.Log("PASS: Active processing lease prevents another claim")

	_, err = tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET lease_expires_at =
            NOW() - INTERVAL '1 minute'
        WHERE id = $1 AND provider = $2
    `, abandoned.ID, provider)

	if err != nil {
		t.Fatal(err)
	}

	newClaim, err := q.ClaimNextAuthenticatedWebhook(
		ctx,
		provider,
	)

	if err != nil ||
		newClaim.ID != abandoned.ID ||
		newClaim.Attempts != 2 {

		t.Fatalf("Lease recovery failed: %v", err)
	}

	t.Log("PASS: Expired processing lease recovered")

	_, err = q.CompleteWebhookClaim(
		ctx,
		db.CompleteWebhookClaimParams{
			EventID:      oldClaim.ID,
			Provider:     provider,
			ClaimAttempt: oldClaim.Attempts,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Expired worker completed a newer claim")
	}

	_, err = q.RetryWebhookClaim(
		ctx,
		db.RetryWebhookClaimParams{
			EventID:      oldClaim.ID,
			Provider:     provider,
			ClaimAttempt: oldClaim.Attempts,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Expired worker changed retry state")
	}

	_, err = q.FailWebhookClaim(
		ctx,
		db.FailWebhookClaimParams{
			EventID:      oldClaim.ID,
			Provider:     provider,
			ClaimAttempt: oldClaim.Attempts,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Expired worker failed a newer claim")
	}

	t.Log("PASS: Stale worker updates rejected")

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

	t.Log("PASS: Recovered claim completed")

	// Test the maximum retry limit.
	exhausted := insert("EXHAUSTED", payload)

	_, err = tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET attempts = 11
        WHERE id = $1 AND provider = $2
    `, exhausted.ID, provider)

	if err != nil {
		t.Fatal(err)
	}

	p.process = func(
		context.Context,
		VerifiedEvent,
	) error {
		calls++
		return errors.New("synthetic retry failure")
	}

	limited := process("failed")

	if limited.ID != exhausted.ID ||
		limited.Attempts != 12 ||
		limited.ErrorMessage.String !=
			"attempt_limit_reached" {

		t.Fatal("Incorrect attempt limit")
	}

	noWork()

	t.Log("PASS: Maximum retry limit enforced")

	// Recover an abandoned final attempt.
	finalEvent := insert("FINAL-ABANDONED", payload)

	_, err = tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET attempts = 11
        WHERE id = $1 AND provider = $2
    `, finalEvent.ID, provider)

	if err != nil {
		t.Fatal(err)
	}

	finalClaim, err := q.ClaimNextAuthenticatedWebhook(
		ctx,
		provider,
	)

	if err != nil ||
		finalClaim.Attempts != 12 ||
		finalClaim.ID != finalEvent.ID {

		t.Fatalf("Final claim failed: %v", err)
	}

	_, err = tx.Exec(ctx, `
        UPDATE public.webhook_events
        SET lease_expires_at =
            NOW() - INTERVAL '1 minute'
        WHERE id = $1 AND provider = $2
    `, finalEvent.ID, provider)

	if err != nil {
		t.Fatal(err)
	}

	noWork()

	expired, err := q.GetWebhookEventByID(
		ctx,
		finalEvent.ID,
	)

	if err != nil ||
		expired.Status != "failed" ||
		expired.LeaseExpiresAt.Valid {

		t.Fatalf("Exhausted lease not recovered: %v", err)
	}

	t.Log("PASS: Abandoned final attempt safely failed")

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

	var count int

	err = pool.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.webhook_events
        WHERE provider = $1
    `, provider).Scan(&count)

	if err != nil || count != 0 {
		t.Fatal("Webhook test rollback verification failed")
	}

	t.Log("PASS: All synthetic webhook fixtures rolled back")
}
