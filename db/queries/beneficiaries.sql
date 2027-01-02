-- name: CreateBeneficiary :one
INSERT INTO public.beneficiaries (
    user_id,
    name,
    bank_name,
    bank_code,
    account_name,
    account_number
)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetUserBeneficiary :one
SELECT *
FROM public.beneficiaries
WHERE id = $1
AND user_id = $2;

-- name: ListUserBeneficiaries :many
SELECT *
FROM public.beneficiaries
WHERE user_id = $1
AND status <> 'archived'
ORDER BY created_at DESC, id;

-- name: LockUserBeneficiary :one
SELECT *
FROM public.beneficiaries
WHERE id = $1
AND user_id = $2
FOR UPDATE;

-- name: RenameBeneficiary :one
UPDATE public.beneficiaries
SET name = $1,
    updated_at = NOW()
WHERE id = $2
AND user_id = $3
AND status = 'active'
RETURNING *;

-- name: ArchiveBeneficiary :one
UPDATE public.beneficiaries
SET status = 'archived',
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status = 'active'
RETURNING *;

-- name: HasActiveBeneficiarySplitRules :one
SELECT EXISTS (
    SELECT 1
    FROM public.split_rules
    WHERE beneficiary_id = $1
    AND user_id = $2
    AND is_active = TRUE
) AS has_active_rules;

-- name: HasOutstandingBeneficiaryTransfers :one
SELECT EXISTS (
    SELECT 1
    FROM public.transfers
    WHERE beneficiary_id = $1
    AND user_id = $2
    AND status IN (
        'pending',
        'processing',
        'unknown'
    )
) AS has_outstanding_transfers;


-- name: CreateBeneficiaryDetailed :one
INSERT INTO public.beneficiaries (
    user_id,
    name,
    bank_name,
    bank_code,
    account_name,
    account_number,
    category,
    narration
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: UpdateBeneficiaryDetails :one
UPDATE public.beneficiaries
SET name = $3,
    category = $4,
    narration = $5,
    bank_name = $6,
    bank_code = $7,
    account_name = $8,
    account_number = $9,
    is_verified = CASE
        WHEN bank_code IS DISTINCT FROM $7 OR account_number IS DISTINCT FROM $9 OR account_name IS DISTINCT FROM $8
        THEN FALSE
        ELSE is_verified
    END,
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status = 'active'
RETURNING *;
