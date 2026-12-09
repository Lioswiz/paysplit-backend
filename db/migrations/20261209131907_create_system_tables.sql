-- +goose Up

CREATE TABLE public.notifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,

    event_type VARCHAR(50) NOT NULL,

    title VARCHAR(200) NOT NULL,
    message TEXT NOT NULL,

    event_reference VARCHAR(255) NOT NULL,

    is_read BOOLEAN NOT NULL DEFAULT FALSE,

    email_status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (email_status IN (
            'pending', 'processing', 'sent',
            'failed', 'skipped'
        )),

    email_attempts INTEGER NOT NULL DEFAULT 0
        CHECK (email_attempts >= 0),

    next_attempt_at TIMESTAMPTZ DEFAULT NOW(),
    email_sent_at TIMESTAMPTZ,
    read_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (user_id, event_type, event_reference)
);

CREATE TABLE public.webhook_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    provider VARCHAR(50) NOT NULL,
    event_type VARCHAR(100) NOT NULL,
    event_reference VARCHAR(255) NOT NULL,

    payload JSONB NOT NULL,

    signature_verified BOOLEAN NOT NULL DEFAULT FALSE,

    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN (
            'pending', 'processing',
            'processed', 'failed', 'ignored'
        )),

    attempts INTEGER NOT NULL DEFAULT 0
        CHECK (attempts >= 0),

    error_message TEXT,

    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at TIMESTAMPTZ,

    UNIQUE (provider, event_reference)
);

CREATE TABLE public.audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID
        REFERENCES public.users(id) ON DELETE RESTRICT,

    actor_type VARCHAR(20) NOT NULL
        CHECK (actor_type IN (
            'user', 'system', 'provider'
        )),

    action VARCHAR(100) NOT NULL,

    resource_type VARCHAR(100),
    resource_id VARCHAR(255),

    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,

    ip_address INET,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_notifications_user
ON public.notifications(user_id, created_at DESC);

CREATE INDEX idx_notifications_email_status
ON public.notifications(email_status, next_attempt_at);

CREATE INDEX idx_webhook_events_status
ON public.webhook_events(status);

CREATE INDEX idx_audit_logs_user
ON public.audit_logs(user_id);

CREATE INDEX idx_audit_logs_created_at
ON public.audit_logs(created_at);

ALTER TABLE public.notifications
ENABLE ROW LEVEL SECURITY;

ALTER TABLE public.webhook_events
ENABLE ROW LEVEL SECURITY;

ALTER TABLE public.audit_logs
ENABLE ROW LEVEL SECURITY;

REVOKE ALL ON public.notifications
FROM anon, authenticated;

REVOKE ALL ON public.webhook_events
FROM anon, authenticated;

REVOKE ALL ON public.audit_logs
FROM anon, authenticated;

-- +goose Down

DROP TABLE public.audit_logs;
DROP TABLE public.webhook_events;
DROP TABLE public.notifications;
