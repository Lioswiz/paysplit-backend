-- name: RecordTransferAttempt :one
INSERT INTO public.transfer_attempts (
    user_id,
    transfer_id,
    attempt_number,
    action,
    provider,
    provider_reference,
    status,
    reason
)
SELECT
    $1, $2,
    COALESCE(MAX(ta.attempt_number), 0) + 1,
    $3, $4, $5, $6, $7
FROM public.transfer_attempts ta
WHERE ta.transfer_id = $2
RETURNING *;

-- name: ListTransferAttempts :many
SELECT *
FROM public.transfer_attempts
WHERE user_id = $1
AND transfer_id = $2
ORDER BY attempt_number ASC;

-- name: LockUserTransfer :one
SELECT *
FROM public.transfers
WHERE id = $1
AND user_id = $2
FOR UPDATE;

-- name: MarkTransferProcessing :one
UPDATE public.transfers
SET status = 'processing',
    provider_reference = COALESCE($3, provider_reference),
    retry_count = retry_count + 1,
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status IN ('pending', 'unknown')
RETURNING *;

-- name: MarkTransferSettled :one
UPDATE public.transfers
SET status = 'successful',
    provider_reference = COALESCE($3, provider_reference),
    failure_reason = NULL,
    settled_at = COALESCE(settled_at, NOW()),
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status IN ('pending', 'processing', 'unknown')
RETURNING *;

-- name: MarkTransferFailed :one
UPDATE public.transfers
SET status = 'failed',
    provider_reference = COALESCE($3, provider_reference),
    failure_reason = $4,
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status IN ('pending', 'processing', 'unknown')
RETURNING *;

-- name: MarkTransferUnknown :one
UPDATE public.transfers
SET status = 'unknown',
    provider_reference = COALESCE($3, provider_reference),
    failure_reason = $4,
    last_requeried_at = NOW(),
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status IN ('pending', 'processing', 'unknown')
RETURNING *;

-- name: MarkTransferReversed :one
UPDATE public.transfers
SET status = 'reversed',
    failure_reason = $3,
    reversed_at = COALESCE(reversed_at, NOW()),
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status = 'successful'
RETURNING *;

-- name: TouchTransferRequery :one
UPDATE public.transfers
SET last_requeried_at = NOW(),
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
RETURNING *;

-- name: ListTransfersNeedingReconciliation :many
SELECT *
FROM public.transfers
WHERE status IN ('pending', 'processing', 'unknown')
AND environment = 'sandbox'
ORDER BY updated_at ASC
LIMIT $1;

-- name: ListBeneficiaryTransfers :many
SELECT *
FROM public.transfers
WHERE user_id = $1
AND beneficiary_id = $2
ORDER BY created_at DESC, id DESC
LIMIT $3 OFFSET $4;

-- name: GetUserTransfer :one
SELECT *
FROM public.transfers
WHERE id = $1
AND user_id = $2;

-- name: UpdatePayCycleStatus :one
UPDATE public.pay_cycles
SET status = $3,
    executed_at = CASE WHEN $3 = 'completed' THEN COALESCE(executed_at, NOW()) ELSE executed_at END,
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
RETURNING *;
