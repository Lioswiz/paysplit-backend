-- name: DeferWebhookSettlement :one
UPDATE public.webhook_events
SET settlement_deferrals = settlement_deferrals + 1,

    settlement_deadline = COALESCE(
        settlement_deadline,
        received_at + INTERVAL '72 hours'
    ),

    status = CASE
        WHEN COALESCE(
            settlement_deadline,
            received_at + INTERVAL '72 hours'
        ) <= NOW()
        THEN 'failed'
        ELSE 'pending'
    END,

    reconciliation_required = (
        COALESCE(
            settlement_deadline,
            received_at + INTERVAL '72 hours'
        ) <= NOW()
    ),

    next_attempt_at = LEAST(
        COALESCE(
            settlement_deadline,
            received_at + INTERVAL '72 hours'
        ),
        NOW() + CASE
            WHEN settlement_deferrals = 0
                THEN INTERVAL '5 minutes'
            WHEN settlement_deferrals = 1
                THEN INTERVAL '15 minutes'
            WHEN settlement_deferrals = 2
                THEN INTERVAL '30 minutes'
            WHEN settlement_deferrals = 3
                THEN INTERVAL '1 hour'
            WHEN settlement_deferrals = 4
                THEN INTERVAL '2 hours'
            ELSE INTERVAL '4 hours'
        END
    ),

    lease_expires_at = NULL,

    error_message = CASE
        WHEN COALESCE(
            settlement_deadline,
            received_at + INTERVAL '72 hours'
        ) <= NOW()
        THEN 'settlement_deadline_exceeded'
        ELSE 'settlement_pending'
    END

WHERE id = sqlc.arg(event_id)
AND provider = sqlc.arg(provider)
AND signature_verified = TRUE
AND status = 'processing'
AND attempts = sqlc.arg(claim_attempt)
AND attempts > settlement_deferrals
AND reconciliation_required = FALSE
AND lease_expires_at > NOW()
AND processed_at IS NULL
RETURNING *;


-- name: RequireWebhookReconciliation :one
UPDATE public.webhook_events
SET status = 'failed',
    reconciliation_required = TRUE,
    lease_expires_at = NULL,
    error_message = 'payment_review_required'
WHERE id = sqlc.arg(event_id)
AND provider = sqlc.arg(provider)
AND signature_verified = TRUE
AND status = 'processing'
AND attempts = sqlc.arg(claim_attempt)
AND reconciliation_required = FALSE
AND lease_expires_at > NOW()
AND processed_at IS NULL
RETURNING *;


-- name: ExpireWebhookSettlementDeadlines :execrows
UPDATE public.webhook_events
SET status = 'failed',
    reconciliation_required = TRUE,
    lease_expires_at = NULL,
    error_message = 'settlement_deadline_exceeded'
WHERE provider = $1
AND signature_verified = TRUE
AND processed_at IS NULL
AND reconciliation_required = FALSE
AND settlement_deadline IS NOT NULL
AND settlement_deadline <= NOW()
AND (
    status = 'pending'
    OR (
        status = 'processing'
        AND lease_expires_at IS NOT NULL
        AND lease_expires_at <= NOW()
    )
);


-- name: ListWebhookReconciliationRequired :many
SELECT *
FROM public.webhook_events
WHERE provider = sqlc.arg(provider)
AND signature_verified = TRUE
AND status = 'failed'
AND reconciliation_required = TRUE
AND processed_at IS NULL
ORDER BY received_at, id
LIMIT sqlc.arg(page_size)::integer;
