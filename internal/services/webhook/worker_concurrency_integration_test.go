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

func TestWebhookWorkerConcurrencyIntegration(t *testing.T) {

	if os.Getenv("RUN_WORKER_CONCURRENCY_INTEGRATION") != "1" {
		t.Skip("Worker concurrency integration disabled")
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

	poolConfig, err := pgxpool.ParseConfig(databaseURL)

	if err != nil {
		t.Fatal("Invalid database configuration")
	}

	poolConfig.MaxConns = 3
	poolConfig.MinConns = 0
	poolConfig.ConnConfig.ConnectTimeout = 15 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)

	if err != nil {
		t.Fatal("Unable to initialize database pool")
	}

	defer pool.Close()

	var provider string

	err = pool.QueryRow(ctx, `
        SELECT 'worker-test-' ||
            replace(gen_random_uuid()::text, '-', '')
    `).Scan(&provider)

	if err != nil {
		t.Fatal(err)
	}

	if len(provider) != 44 ||
		!providerPattern.MatchString(provider) {

		t.Fatal("Invalid synthetic provider identifier")
	}

	t.Logf("Synthetic provider: %s", provider)

	cleanupComplete := false

	cleanup := func() {
		t.Helper()

		cleanupCtx, stop := context.WithTimeout(
			context.Background(),
			20*time.Second,
		)
		defer stop()

		_, err := pool.Exec(cleanupCtx, `
            DELETE FROM public.webhook_events
            WHERE provider = $1
            AND provider LIKE 'worker-test-%'
        `, provider)

		if err != nil {
			t.Errorf("Synthetic fixture cleanup failed: %v", err)
			return
		}

		var remaining int

		err = pool.QueryRow(cleanupCtx, `
            SELECT COUNT(*)
            FROM public.webhook_events
            WHERE provider = $1
        `, provider).Scan(&remaining)

		if err != nil || remaining != 0 {
			t.Errorf(
				"Unable to verify fixture cleanup: %v",
				err,
			)
			return
		}

		cleanupComplete = true
	}

	defer func() {
		if !cleanupComplete {
			cleanup()
		}
	}()

	firstConnection, err := pool.Acquire(ctx)

	if err != nil {
		t.Fatal(err)
	}

	defer firstConnection.Release()

	secondConnection, err := pool.Acquire(ctx)

	if err != nil {
		t.Fatal(err)
	}

	defer secondConnection.Release()

	if firstConnection.Conn() == secondConnection.Conn() {
		t.Fatal("Independent database connections required")
	}

	t.Log("PASS: Two independent database connections acquired")

	q := db.New(pool)

	insert := func(reference string) db.WebhookEvent {

		t.Helper()

		event, err := q.RecordAuthenticatedWebhook(
			ctx,
			db.RecordAuthenticatedWebhookParams{
				Provider:       provider,
				EventType:      "payment.received",
				EventReference: reference,
				Payload: []byte(
					`{"transaction_reference":"SYNTHETIC-PAYMENT"}`,
				),
			},
		)

		if err != nil {
			t.Fatal(err)
		}

		if !event.ID.Valid ||
			event.Status != "pending" ||
			event.Provider != provider ||
			!event.SignatureVerified ||
			event.Attempts != 0 {

			t.Fatal("Invalid synthetic webhook fixture")
		}

		return event
	}

	type claimResult struct {
		event db.WebhookEvent
		err   error
	}

	compete := func() []claimResult {

		t.Helper()

		txA, err := firstConnection.Begin(ctx)

		if err != nil {
			t.Fatal(err)
		}

		defer func() {
			rollbackCtx, stop := context.WithTimeout(
				context.Background(),
				10*time.Second,
			)
			defer stop()
			_ = txA.Rollback(rollbackCtx)
		}()

		txB, err := secondConnection.Begin(ctx)

		if err != nil {
			t.Fatal(err)
		}

		defer func() {
			rollbackCtx, stop := context.WithTimeout(
				context.Background(),
				10*time.Second,
			)
			defer stop()
			_ = txB.Rollback(rollbackCtx)
		}()

		var pidA, pidB int32

		if err := txA.QueryRow(
			ctx,
			"SELECT pg_backend_pid()",
		).Scan(&pidA); err != nil {
			t.Fatal(err)
		}

		if err := txB.QueryRow(
			ctx,
			"SELECT pg_backend_pid()",
		).Scan(&pidB); err != nil {
			t.Fatal(err)
		}

		if pidA == pidB {
			t.Fatal("Distinct PostgreSQL transaction sessions required")
		}

		claimCtx, stop := context.WithTimeout(
			ctx,
			20*time.Second,
		)
		defer stop()

		start := make(chan struct{})
		ready := make(chan struct{}, 2)
		results := make(chan claimResult, 2)

		claim := func(tx pgx.Tx) {

			ready <- struct{}{}

			<-start

			event, err := db.New(tx).
				ClaimNextAuthenticatedWebhook(
					claimCtx,
					provider,
				)

			results <- claimResult{
				event: event,
				err:   err,
			}
		}

		go claim(txA)
		go claim(txB)

		<-ready
		<-ready

		close(start)

		// Both transactions remain open until both claims return.
		// This verifies that locked rows can be skipped.
		first := <-results
		second := <-results

		for _, result := range []claimResult{
			first, second,
		} {

			if result.err != nil &&
				!errors.Is(result.err, pgx.ErrNoRows) {

				t.Fatalf(
					"Concurrent claim failed: %v",
					result.err,
				)
			}
		}

		if err := txA.Commit(ctx); err != nil {
			t.Fatal(err)
		}

		if err := txB.Commit(ctx); err != nil {
			t.Fatal(err)
		}

		return []claimResult{first, second}
	}

	complete := func(claim db.WebhookEvent) {

		t.Helper()

		completed, err := q.CompleteWebhookClaim(
			ctx,
			db.CompleteWebhookClaimParams{
				EventID:      claim.ID,
				Provider:     provider,
				ClaimAttempt: claim.Attempts,
			},
		)

		if err != nil ||
			completed.Status != "processed" ||
			!completed.ProcessedAt.Valid ||
			completed.LeaseExpiresAt.Valid {

			t.Fatalf("Unable to complete valid claim: %v", err)
		}
	}

	fixture := insert("SINGLE-CONCURRENT-EVENT")

	results := compete()

	var winner db.WebhookEvent
	claimed := 0
	skipped := 0

	for _, result := range results {

		if errors.Is(result.err, pgx.ErrNoRows) {
			skipped++
			continue
		}

		claimed++
		winner = result.event
	}

	if claimed != 1 || skipped != 1 {
		t.Fatalf(
			"Expected one winner and one skipped claim, got %d and %d",
			claimed,
			skipped,
		)
	}

	if winner.ID != fixture.ID ||
		winner.Attempts != 1 ||
		winner.Status != "processing" ||
		!winner.LeaseExpiresAt.Valid {

		t.Fatal("Incorrect winning claim")
	}

	t.Log("PASS: Exactly one worker acquired the webhook")
	t.Log("PASS: Competing worker skipped the locked event")

	_, err = q.ClaimNextAuthenticatedWebhook(
		ctx,
		provider,
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Active processing lease allowed another claim")
	}

	t.Log("PASS: Active processing lease prevents duplicate claims")

	complete(winner)

	_, err = q.ClaimNextAuthenticatedWebhook(
		ctx,
		provider,
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Completed event was claimed again")
	}

	t.Log("PASS: Completed webhook cannot be reclaimed")

	eventA := insert("CONCURRENT-EVENT-A")
	eventB := insert("CONCURRENT-EVENT-B")

	results = compete()

	if results[0].err != nil ||
		results[1].err != nil {

		t.Fatal("Two available events were not both acquired")
	}

	claimA := results[0].event
	claimB := results[1].event

	if claimA.ID == claimB.ID {
		t.Fatal("Workers acquired the same event")
	}

	if !((claimA.ID == eventA.ID && claimB.ID == eventB.ID) ||
		(claimA.ID == eventB.ID && claimB.ID == eventA.ID)) {
		t.Fatal("Workers acquired unexpected events")
	}

	if claimA.Attempts != 1 ||
		claimB.Attempts != 1 ||
		claimA.Status != "processing" ||
		claimB.Status != "processing" {

		t.Fatal("Incorrect concurrent claim state")
	}

	t.Log("PASS: Two workers acquired two distinct webhook events")

	complete(claimA)
	complete(claimB)

	t.Log("PASS: Independent claims completed successfully")

	abandoned := insert("ABANDONED-CONCURRENT-EVENT")

	oldClaim, err := db.New(firstConnection).
		ClaimNextAuthenticatedWebhook(ctx, provider)

	if err != nil ||
		oldClaim.ID != abandoned.ID ||
		oldClaim.Attempts != 1 {

		t.Fatalf("Initial abandoned claim failed: %v", err)
	}

	tag, err := pool.Exec(ctx, `
        UPDATE public.webhook_events
        SET lease_expires_at = NOW() - INTERVAL '1 minute'
        WHERE id = $1
        AND provider = $2
        AND status = 'processing'
    `, oldClaim.ID, provider)

	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("Unable to simulate expired worker lease")
	}

	newClaim, err := db.New(secondConnection).
		ClaimNextAuthenticatedWebhook(ctx, provider)

	if err != nil ||
		newClaim.ID != oldClaim.ID ||
		newClaim.Attempts != 2 {

		t.Fatalf("Independent worker recovery failed: %v", err)
	}

	t.Log("PASS: Another worker recovered the abandoned claim")

	previousWorker := db.New(firstConnection)

	_, err = previousWorker.CompleteWebhookClaim(
		ctx,
		db.CompleteWebhookClaimParams{
			EventID:      oldClaim.ID,
			Provider:     provider,
			ClaimAttempt: oldClaim.Attempts,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Stale worker completed the recovered event")
	}

	t.Log("PASS: Stale worker completion rejected")

	_, err = previousWorker.RetryWebhookClaim(
		ctx,
		db.RetryWebhookClaimParams{
			EventID:      oldClaim.ID,
			Provider:     provider,
			ClaimAttempt: oldClaim.Attempts,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Stale worker changed retry state")
	}

	t.Log("PASS: Stale worker retry rejected")

	_, err = previousWorker.FailWebhookClaim(
		ctx,
		db.FailWebhookClaimParams{
			EventID:      oldClaim.ID,
			Provider:     provider,
			ClaimAttempt: oldClaim.Attempts,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Stale worker failed the recovered event")
	}

	t.Log("PASS: Stale worker failure rejected")

	_, err = previousWorker.DeferWebhookSettlement(
		ctx,
		db.DeferWebhookSettlementParams{
			EventID:      oldClaim.ID,
			Provider:     provider,
			ClaimAttempt: oldClaim.Attempts,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Stale worker deferred settlement")
	}

	t.Log("PASS: Stale settlement deferral rejected")

	_, err = previousWorker.RequireWebhookReconciliation(
		ctx,
		db.RequireWebhookReconciliationParams{
			EventID:      oldClaim.ID,
			Provider:     provider,
			ClaimAttempt: oldClaim.Attempts,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Stale worker required reconciliation")
	}

	t.Log("PASS: Stale reconciliation request rejected")

	current, err := q.GetWebhookEventByID(
		ctx,
		newClaim.ID,
	)

	if err != nil ||
		current.Status != "processing" ||
		current.Attempts != 2 ||
		current.ReconciliationRequired ||
		current.SettlementDeferrals != 0 ||
		!current.LeaseExpiresAt.Valid {

		t.Fatal("Recovered claim was corrupted")
	}

	t.Log("PASS: Recovered claim remained unchanged")

	complete(newClaim)

	t.Log("PASS: Recovered worker completed the webhook")

	var total int
	var processed int

	err = pool.QueryRow(ctx, `
        SELECT COUNT(*)::integer,
               COUNT(*) FILTER (
                   WHERE status = 'processed'
                   AND processed_at IS NOT NULL
                   AND lease_expires_at IS NULL
               )::integer
        FROM public.webhook_events
        WHERE provider = $1
    `, provider).Scan(&total, &processed)

	if err != nil || total != 4 || processed != 4 {
		t.Fatalf(
			"Expected four completed events, got total=%d processed=%d err=%v",
			total,
			processed,
			err,
		)
	}

	t.Log("PASS: Exactly four distinct events completed")

	cleanup()

	if !cleanupComplete {
		t.Fatal("Synthetic webhook cleanup incomplete")
	}

	t.Log("PASS: All concurrent worker fixtures removed")
}
