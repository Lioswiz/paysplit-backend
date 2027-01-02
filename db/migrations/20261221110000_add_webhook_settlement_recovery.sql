-- +goose Up

ALTER TABLE public.webhook_events
    ADD COLUMN settlement_deferrals INTEGER
        NOT NULL DEFAULT 0,
    ADD COLUMN settlement_deadline TIMESTAMPTZ,
    ADD COLUMN reconciliation_required BOOLEAN
        NOT NULL DEFAULT FALSE;

ALTER TABLE public.webhook_events
    ADD CONSTRAINT webhook_settlement_deferrals_check
    CHECK (
        settlement_deferrals >= 0
        AND settlement_deferrals <= attempts
    );

ALTER TABLE public.webhook_events
    ADD CONSTRAINT webhook_settlement_deadline_check
    CHECK (
        (
            settlement_deferrals = 0
            AND settlement_deadline IS NULL
        )
        OR
        (
            settlement_deferrals > 0
            AND settlement_deadline IS NOT NULL
            AND settlement_deadline > received_at
        )
    );

ALTER TABLE public.webhook_events
    ADD CONSTRAINT webhook_reconciliation_status_check
    CHECK (
        reconciliation_required = FALSE
        OR (
            status = 'failed'
            AND processed_at IS NULL
            AND lease_expires_at IS NULL
        )
    );

CREATE INDEX idx_webhook_reconciliation_required
ON public.webhook_events (
    provider,
    received_at,
    id
)
WHERE reconciliation_required = TRUE;

CREATE INDEX idx_webhook_settlement_deadline
ON public.webhook_events (
    provider,
    settlement_deadline
)
WHERE signature_verified = TRUE
AND settlement_deadline IS NOT NULL
AND status IN ('pending', 'processing');

-- +goose Down

DROP INDEX public.idx_webhook_settlement_deadline;

DROP INDEX public.idx_webhook_reconciliation_required;

ALTER TABLE public.webhook_events
    DROP CONSTRAINT webhook_reconciliation_status_check,
    DROP CONSTRAINT webhook_settlement_deadline_check,
    DROP CONSTRAINT webhook_settlement_deferrals_check,
    DROP COLUMN reconciliation_required,
    DROP COLUMN settlement_deadline,
    DROP COLUMN settlement_deferrals;
