-- name: CreateCollectionAccount :one
INSERT INTO public.collection_accounts (
    user_id,
    provider,
    provider_reference,
    bank_name,
    bank_code,
    account_name,
    account_number,
    currency,
    status,
    environment
)
VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, 'NGN', 'pending', 'sandbox'
)
RETURNING *;

-- name: GetUserCollectionAccount :one
SELECT *
FROM public.collection_accounts
WHERE user_id = $1
AND environment = 'sandbox';

-- name: LockUserCollectionAccount :one
SELECT *
FROM public.collection_accounts
WHERE user_id = $1
AND environment = 'sandbox'
FOR UPDATE;

-- name: GetCollectionAccountByProviderReference :one
SELECT *
FROM public.collection_accounts
WHERE provider = $1
AND provider_reference = $2
AND environment = 'sandbox';

-- name: GetCollectionAccountByBankDetails :one
SELECT *
FROM public.collection_accounts
WHERE provider = $1
AND bank_code = $2
AND account_number = $3
AND environment = 'sandbox';

-- name: ActivateCollectionAccount :one
UPDATE public.collection_accounts
SET status = 'active',
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status = 'pending'
AND environment = 'sandbox'
RETURNING *;

-- name: DeactivateCollectionAccount :one
UPDATE public.collection_accounts
SET status = 'inactive',
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status = 'active'
AND environment = 'sandbox'
RETURNING *;
