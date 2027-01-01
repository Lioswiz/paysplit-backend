-- name: CreateSplitRule :one
INSERT INTO public.split_rules (
    user_id,
    name,
    destination_type,
    wallet_id,
    beneficiary_id,
    allocation_type,
    fixed_amount_kobo,
    percentage_bps,
    priority,
    is_active
)
VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10
)
RETURNING *;

-- name: GetUserSplitRule :one
SELECT *
FROM public.split_rules
WHERE id = $1
AND user_id = $2;

-- name: ListUserSplitRules :many
SELECT *
FROM public.split_rules
WHERE user_id = $1
ORDER BY priority, created_at, id;

-- name: ListActiveSplitRules :many
SELECT *
FROM public.split_rules
WHERE user_id = $1
AND is_active = TRUE
ORDER BY priority, created_at, id;

-- name: LockUserSplitRule :one
SELECT *
FROM public.split_rules
WHERE id = $1
AND user_id = $2
FOR UPDATE;

-- name: LockSplitRuleOwner :one
SELECT id
FROM public.users
WHERE id = $1
AND account_status = 'active'
FOR UPDATE;

-- name: UpdateSplitRule :one
UPDATE public.split_rules
SET name = $1,
    destination_type = $2,
    wallet_id = $3,
    beneficiary_id = $4,
    allocation_type = $5,
    fixed_amount_kobo = $6,
    percentage_bps = $7,
    priority = $8,
    is_active = $9,
    updated_at = NOW()
WHERE id = $10
AND user_id = $11
RETURNING *;

-- name: DeactivateSplitRule :one
UPDATE public.split_rules
SET is_active = FALSE,
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
RETURNING *;

-- name: GetActivePercentageTotal :one
SELECT COALESCE(
    SUM(percentage_bps),
    0
)::BIGINT AS total_bps
FROM public.split_rules
WHERE user_id = $1
AND is_active = TRUE
AND allocation_type = 'percentage';

-- name: GetOtherActivePercentageTotal :one
SELECT COALESCE(
    SUM(percentage_bps),
    0
)::BIGINT AS total_bps
FROM public.split_rules
WHERE user_id = $1
AND id <> $2
AND is_active = TRUE
AND allocation_type = 'percentage';


-- name: CreateSplitRuleWithStatus :one
INSERT INTO public.split_rules (
    user_id,
    name,
    destination_type,
    wallet_id,
    beneficiary_id,
    allocation_type,
    fixed_amount_kobo,
    percentage_bps,
    priority,
    is_active,
    status
)
VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10, $11
)
RETURNING *;

-- name: ListUserSplitRulesByStatus :many
SELECT *
FROM public.split_rules
WHERE user_id = $1
AND (
    (sqlc.narg(status)::text IS NULL AND status <> 'deleted')
    OR sqlc.narg(status)::text = 'all'
    OR status = sqlc.narg(status)::text
)
ORDER BY priority, created_at, id;

-- name: SetSplitRuleStatus :one
UPDATE public.split_rules
SET status = $3::text,
    is_active = ($3::text = 'active'),
    paused_at = CASE WHEN $3::text = 'paused' THEN NOW() ELSE NULL END,
    deleted_at = CASE WHEN $3::text = 'deleted' THEN NOW() ELSE deleted_at END,
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status <> 'deleted'
RETURNING *;