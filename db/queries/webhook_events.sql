-- name: RecordAuthenticatedWebhook :one
INSERT INTO public.webhook_events (
    provider,
    event_type,
    event_reference,
    payload,
    signature_verified,
    status
)
VALUES (
    $1,
    $2,
    $3,
    $4,
    TRUE,
    'pending'
)
ON CONFLICT (provider, event_reference)
DO NOTHING
RETURNING *;

-- name: GetWebhookEventByReference :one
SELECT *
FROM public.webhook_events
WHERE provider = $1
AND event_reference = $2;

-- name: LockWebhookEventByReference :one
SELECT *
FROM public.webhook_events
WHERE provider = $1
AND event_reference = $2
FOR UPDATE;

-- name: GetWebhookEventByID :one
SELECT *
FROM public.webhook_events
WHERE id = $1;
