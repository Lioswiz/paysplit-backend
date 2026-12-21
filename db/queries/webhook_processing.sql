-- name: ClaimNextAuthenticatedWebhook :one
WITH candidate AS (
    SELECT e.id
    FROM public.webhook_events AS e
    WHERE e.provider = sqlc.arg(provider)
    AND e.signature_verified = TRUE
    AND (e.attempts - e.settlement_deferrals) < 12
    AND e.reconciliation_required = FALSE
    AND (
        e.settlement_deadline IS NULL
        OR e.settlement_deadline > NOW()
    )
    AND e.processed_at IS NULL
    AND (
        (
            e.status = 'pending'
            AND e.next_attempt_at <= NOW()
        )
        OR
        (
            e.status = 'processing'
            AND e.lease_expires_at IS NOT NULL
            AND e.lease_expires_at <= NOW()
        )
    )
    ORDER BY e.next_attempt_at, e.received_at, e.id
    LIMIT 1
    FOR UPDATE OF e SKIP LOCKED
)
UPDATE public.webhook_events AS w
SET status = 'processing',
    attempts = w.attempts + 1,
    lease_expires_at = NOW() + INTERVAL '5 minutes',
    error_message = NULL
FROM candidate
WHERE w.id = candidate.id
RETURNING w.*;

-- name: CompleteWebhookClaim :one
UPDATE public.webhook_events
SET status = 'processed',
    processed_at = NOW(),
    lease_expires_at = NULL,
    error_message = NULL
WHERE id = sqlc.arg(event_id)
AND provider = sqlc.arg(provider)
AND signature_verified = TRUE
AND status = 'processing'
AND attempts = sqlc.arg(claim_attempt)
AND lease_expires_at > NOW()
AND processed_at IS NULL
RETURNING *;

-- name: RetryWebhookClaim :one
UPDATE public.webhook_events
SET status = CASE
        WHEN (attempts - settlement_deferrals) >= 12 THEN 'failed'
        ELSE 'pending'
    END,
    next_attempt_at = NOW() + INTERVAL '5 minutes',
    lease_expires_at = NULL,
    error_message = CASE
        WHEN (attempts - settlement_deferrals) >= 12 THEN 'attempt_limit_reached'
        ELSE 'retryable_processing_failure'
    END
WHERE id = sqlc.arg(event_id)
AND provider = sqlc.arg(provider)
AND signature_verified = TRUE
AND status = 'processing'
AND attempts = sqlc.arg(claim_attempt)
AND lease_expires_at > NOW()
AND processed_at IS NULL
RETURNING *;

-- name: FailWebhookClaim :one
UPDATE public.webhook_events
SET status = 'failed',
    lease_expires_at = NULL,
    error_message = 'permanent_processing_failure'
WHERE id = sqlc.arg(event_id)
AND provider = sqlc.arg(provider)
AND signature_verified = TRUE
AND status = 'processing'
AND attempts = sqlc.arg(claim_attempt)
AND lease_expires_at > NOW()
AND processed_at IS NULL
RETURNING *;

-- name: ExpireExhaustedWebhookClaims :execrows
UPDATE public.webhook_events
SET status = 'failed',
    lease_expires_at = NULL,
    error_message = 'attempt_limit_reached'
WHERE provider = $1
AND signature_verified = TRUE
AND (attempts - settlement_deferrals) >= 12
AND processed_at IS NULL
AND (
    status = 'pending'
    OR (
        status = 'processing'
        AND lease_expires_at <= NOW()
    )
);
