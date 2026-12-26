-- name: CreateWallet :one
INSERT INTO public.wallets (
    user_id,
    name,
    wallet_type
)
VALUES ($1, $2, $3)
RETURNING *;

-- name: EnsureAvailableWallet :one
INSERT INTO public.wallets (
    user_id,
    name,
    wallet_type
)
VALUES ($1, 'Available Balance', 'available')
ON CONFLICT (user_id)
WHERE wallet_type = 'available'
DO UPDATE SET user_id = EXCLUDED.user_id
RETURNING *;

-- name: GetUserWallet :one
SELECT *
FROM public.wallets
WHERE id = $1
AND user_id = $2;

-- name: ListUserWallets :many
SELECT *
FROM public.wallets
WHERE user_id = $1
AND status <> 'archived'
ORDER BY created_at, id;

-- name: LockUserWallet :one
SELECT *
FROM public.wallets
WHERE id = $1
AND user_id = $2
FOR UPDATE;

-- name: RenameSavingsWallet :one
UPDATE public.wallets
SET name = $1,
    updated_at = NOW()
WHERE id = $2
AND user_id = $3
AND wallet_type = 'savings'
AND status = 'active'
RETURNING *;

-- name: ArchiveSavingsWallet :one
UPDATE public.wallets
SET status = 'archived',
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND wallet_type = 'savings'
AND status = 'active'
RETURNING *;

-- name: HasActiveWalletSplitRules :one
SELECT EXISTS (
    SELECT 1
    FROM public.split_rules
    WHERE wallet_id = $1
    AND user_id = $2
    AND is_active = TRUE
) AS has_active_rules;


-- name: CreateSavingsWalletDetailed :one
INSERT INTO public.wallets (
    user_id,
    name,
    wallet_type,
    category,
    target_amount_kobo,
    description
)
VALUES ($1, $2, 'savings', $3, $4, $5)
RETURNING *;

-- name: UpdateSavingsWalletDetails :one
UPDATE public.wallets
SET name = $3,
    category = $4,
    target_amount_kobo = $5,
    description = $6,
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND wallet_type = 'savings'
AND status = 'active'
RETURNING *;
