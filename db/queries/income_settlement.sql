-- name: ConfirmPendingSandboxIncomeEvent :one
UPDATE public.income_events AS ie
SET
    status = 'confirmed',
    settlement_status = 'settled',
    settled_at = sqlc.arg(settled_at)::timestamptz
WHERE ie.id = sqlc.arg(id)
AND ie.user_id = sqlc.arg(user_id)
AND ie.collection_account_id = sqlc.arg(collection_account_id)
AND ie.provider = sqlc.arg(provider)
AND ie.provider_reference = sqlc.arg(provider_reference)
AND ie.currency = 'NGN'
AND ie.environment = 'sandbox'
AND ie.status = 'pending'
AND ie.settlement_status = 'pending'
AND ie.settled_at IS NULL
AND ie.amount_kobo = sqlc.arg(amount_kobo)
AND ie.fee_kobo = sqlc.arg(fee_kobo)
AND ie.net_amount_kobo = sqlc.arg(net_amount_kobo)
AND ie.net_amount_kobo > 0
AND ie.received_at = sqlc.arg(received_at)::timestamptz
AND sqlc.arg(settled_at)::timestamptz >= ie.received_at
AND sqlc.arg(settled_at)::timestamptz <= NOW()
AND EXISTS (
    SELECT 1
    FROM public.collection_accounts AS ca
    WHERE ca.id = ie.collection_account_id
    AND ca.user_id = ie.user_id
    AND ca.provider = ie.provider
    AND ca.environment = 'sandbox'
    AND ca.currency = 'NGN'
    AND ca.status = 'active'
)
RETURNING ie.*;
