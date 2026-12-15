-- name: CreatePendingIncomeEvent :one
INSERT INTO public.income_events (
    user_id,
    collection_account_id,
    provider,
    provider_reference,
    amount_kobo,
    fee_kobo,
    net_amount_kobo,
    currency,
    status,
    environment,
    settlement_status,
    received_at
)
SELECT
    ca.user_id,
    ca.id,
    ca.provider,
    sqlc.arg(provider_reference)::text,
    sqlc.arg(amount_kobo)::bigint,
    sqlc.arg(fee_kobo)::bigint,
    sqlc.arg(amount_kobo)::bigint - sqlc.arg(fee_kobo)::bigint,
    'NGN',
    'pending',
    'sandbox',
    'pending',
    sqlc.arg(received_at)::timestamptz
FROM public.collection_accounts ca
WHERE ca.id = sqlc.arg(collection_account_id)::uuid
AND ca.user_id = sqlc.arg(user_id)::uuid
AND ca.provider = sqlc.arg(provider)::text
AND ca.status = 'active'
AND ca.environment = 'sandbox'
AND ca.currency = 'NGN'
ON CONFLICT (provider, provider_reference)
DO NOTHING
RETURNING *;

-- name: GetIncomeEventByProviderReference :one
SELECT *
FROM public.income_events
WHERE provider = $1
AND provider_reference = $2
AND environment = 'sandbox';

-- name: GetUserIncomeEvent :one
SELECT *
FROM public.income_events
WHERE id = $1
AND user_id = $2
AND environment = 'sandbox';

-- name: ListUserIncomeEvents :many
SELECT *
FROM public.income_events
WHERE user_id = $1
AND environment = 'sandbox'
ORDER BY created_at DESC, id DESC
LIMIT 50;

-- name: LockIncomeEventByProviderReference :one
SELECT *
FROM public.income_events
WHERE provider = $1
AND provider_reference = $2
AND environment = 'sandbox'
FOR UPDATE;

-- name: LockUserIncomeEvent :one
SELECT *
FROM public.income_events
WHERE id = $1
AND user_id = $2
AND environment = 'sandbox'
FOR UPDATE;
