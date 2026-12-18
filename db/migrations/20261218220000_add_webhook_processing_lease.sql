-- +goose Up

ALTER TABLE public.webhook_events
    ADD COLUMN next_attempt_at TIMESTAMPTZ
        NOT NULL DEFAULT NOW(),
    ADD COLUMN lease_expires_at TIMESTAMPTZ;

ALTER TABLE public.webhook_events
    ADD CONSTRAINT webhook_lease_status_check
    CHECK (
        lease_expires_at IS NULL
        OR status = 'processing'
    );

CREATE INDEX idx_webhook_pending_processing
ON public.webhook_events (
    provider,
    next_attempt_at,
    received_at
)
WHERE signature_verified = TRUE
AND status = 'pending';

CREATE INDEX idx_webhook_processing_lease
ON public.webhook_events (
    provider,
    lease_expires_at
)
WHERE signature_verified = TRUE
AND status = 'processing';

-- +goose Down

DROP INDEX public.idx_webhook_processing_lease;
DROP INDEX public.idx_webhook_pending_processing;

ALTER TABLE public.webhook_events
    DROP CONSTRAINT webhook_lease_status_check,
    DROP COLUMN lease_expires_at,
    DROP COLUMN next_attempt_at;
