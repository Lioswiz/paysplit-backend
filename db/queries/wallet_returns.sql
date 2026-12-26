-- name: CreateWalletReturnRequest :one
INSERT INTO public.wallet_return_requests (
    user_id,
    wallet_id,
    collection_account_id,
    amount_kobo,
    fee_kobo,
    idempotency_key,
    status,
    failure_reason,
    ledger_transaction_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetWalletReturnByKey :one
SELECT *
FROM public.wallet_return_requests
WHERE user_id = $1
AND idempotency_key = $2;

-- name: ListWalletReturnRequests :many
SELECT *
FROM public.wallet_return_requests
WHERE user_id = $1
AND wallet_id = $2
ORDER BY created_at DESC, id DESC
LIMIT $3 OFFSET $4;
