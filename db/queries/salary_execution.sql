-- name: CreatePendingPayCycle :one
INSERT INTO public.pay_cycles (
    user_id,
    period_start,
    period_end,
    status
)
VALUES ($1, $2, $3, 'pending')
ON CONFLICT (user_id, period_start)
DO NOTHING
RETURNING *;

-- name: LockUserPayCycle :one
SELECT *
FROM public.pay_cycles
WHERE id = $1
AND user_id = $2
FOR UPDATE;

-- name: GetUserPayCycleByPeriod :one
SELECT *
FROM public.pay_cycles
WHERE user_id = $1
AND period_start = $2;

-- name: LockExecutableIncomeEvent :one
SELECT *
FROM public.income_events
WHERE id = $1
AND user_id = $2
AND environment = 'sandbox'
AND currency = 'NGN'
AND status = 'confirmed'
AND settlement_status = 'settled'
AND settled_at IS NOT NULL
AND net_amount_kobo > 0
FOR UPDATE;

-- name: GetSplitExecutionByIncome :one
SELECT *
FROM public.split_executions
WHERE user_id = $1
AND income_event_id = $2;

-- name: GetSplitExecutionByPayCycle :one
SELECT *
FROM public.split_executions
WHERE user_id = $1
AND pay_cycle_id = $2;

-- name: GetSplitExecutionByIdempotencyKey :one
SELECT *
FROM public.split_executions
WHERE idempotency_key = $1;

-- name: StartPayCycle :one
UPDATE public.pay_cycles
SET status = 'processing',
    updated_at = NOW()
WHERE id = $1
AND user_id = $2
AND status = 'pending'
RETURNING *;

-- name: CreateProcessingSplitExecution :one
INSERT INTO public.split_executions (
    user_id,
    pay_cycle_id,
    income_event_id,
    idempotency_key,
    trigger_type,
    total_amount_kobo,
    allocated_amount_kobo,
    status
)
SELECT
    pc.user_id,
    pc.id,
    ie.id,
    sqlc.arg(idempotency_key)::text,
    sqlc.arg(trigger_type)::text,
    ie.net_amount_kobo,
    sqlc.arg(allocated_amount_kobo)::bigint,
    'processing'
FROM public.pay_cycles pc
JOIN public.income_events ie
    ON ie.user_id = pc.user_id
WHERE pc.id = sqlc.arg(pay_cycle_id)::uuid
AND pc.user_id = sqlc.arg(user_id)::uuid
AND ie.id = sqlc.arg(income_event_id)::uuid
AND pc.status = 'processing'
AND ie.status = 'confirmed'
AND ie.settlement_status = 'settled'
AND ie.settled_at IS NOT NULL
AND ie.environment = 'sandbox'
AND ie.currency = 'NGN'
AND ie.net_amount_kobo > 0
AND sqlc.arg(allocated_amount_kobo)::bigint >= 0
AND sqlc.arg(allocated_amount_kobo)::bigint <= ie.net_amount_kobo
RETURNING *;

-- name: CreatePendingSalaryTransfer :one
INSERT INTO public.transfers (
    user_id,
    split_execution_id,
    beneficiary_id,
    amount_kobo,
    currency,
    reference,
    provider,
    status,
    environment,
    verification_id,
    verification_attempt_order,
    destination_fingerprint,
    destination_bank_code,
    destination_account_number,
    destination_account_name,
    destination_recipient_code,
    authorized_at
)
SELECT
    se.user_id,
    se.id,
    b.id,
    sqlc.arg(amount_kobo)::bigint,
    'NGN',
    sqlc.arg(reference)::text,
    b.provider,
    'pending',
    'sandbox',
    sqlc.arg(verification_id)::uuid,
    sqlc.arg(verification_attempt_order)::bigint,
    sqlc.arg(destination_fingerprint)::bytea,
    b.bank_code,
    b.account_number,
    b.account_name,
    b.recipient_code,
    statement_timestamp()
FROM public.split_executions se
JOIN public.beneficiaries b
    ON b.user_id = se.user_id
WHERE se.id = sqlc.arg(split_execution_id)::uuid
AND se.user_id = sqlc.arg(user_id)::uuid
AND b.id = sqlc.arg(beneficiary_id)::uuid
AND se.status = 'processing'
AND b.status = 'active'
AND b.is_verified = TRUE
AND b.provider = sqlc.arg(provider)::text
AND b.provider = 'squad'
AND b.bank_code = sqlc.arg(destination_bank_code)::text
AND b.account_number = sqlc.arg(destination_account_number)::text
AND b.account_name = sqlc.arg(destination_account_name)::text
AND b.recipient_code = sqlc.arg(destination_recipient_code)::text
AND EXISTS (
    SELECT 1
    FROM public.beneficiary_verifications v
    WHERE v.id = sqlc.arg(verification_id)::uuid
    AND v.user_id = b.user_id
    AND v.beneficiary_id = b.id
    AND v.provider = b.provider
    AND v.environment = 'sandbox'
    AND v.bank_code = b.bank_code
    AND v.attempt_order = sqlc.arg(verification_attempt_order)::bigint
    AND v.attempt_order > 0
    AND v.details_fingerprint = sqlc.arg(destination_fingerprint)::bytea
    AND octet_length(v.details_fingerprint) = 32
    AND v.status = 'verified'
    AND v.name_matched IS TRUE
    AND v.failure_reason IS NULL
    AND v.verified_at IS NOT NULL
    AND isfinite(v.verified_at)
    AND isfinite(v.created_at)
    AND isfinite(v.updated_at)
    AND v.verified_at >= v.created_at
    AND v.updated_at >= v.verified_at
    AND v.updated_at <= statement_timestamp()
    AND v.verified_at > statement_timestamp() - INTERVAL '720 hours'
    AND NOT EXISTS (
        SELECT 1
        FROM public.beneficiary_verifications newer
        WHERE newer.user_id = v.user_id
        AND newer.beneficiary_id = v.beneficiary_id
        AND newer.provider = v.provider
        AND newer.environment = v.environment
        AND newer.attempt_order > v.attempt_order
    )
)
AND b.recipient_code IS NOT NULL
AND btrim(b.recipient_code) <> ''
AND sqlc.arg(amount_kobo)::bigint > 0
RETURNING *;

-- name: ListSalaryExecutionTransfers :many
SELECT *
FROM public.transfers
WHERE user_id = $1
AND split_execution_id = $2
AND environment = 'sandbox'
ORDER BY created_at, id;

-- name: CompleteWalletOnlySplitExecution :one
UPDATE public.split_executions se
SET status = 'completed',
    completed_at = NOW()
WHERE se.id = $1
AND se.user_id = $2
AND se.status = 'processing'
AND NOT EXISTS (
    SELECT 1
    FROM public.transfers t
    WHERE t.split_execution_id = se.id
)
RETURNING se.*;

-- name: CompleteWalletOnlyPayCycle :one
UPDATE public.pay_cycles pc
SET status = 'completed',
    executed_at = NOW(),
    updated_at = NOW()
WHERE pc.id = $1
AND pc.user_id = $2
AND pc.status = 'processing'
AND EXISTS (
    SELECT 1
    FROM public.split_executions se
    WHERE se.pay_cycle_id = pc.id
    AND se.user_id = pc.user_id
    AND se.status = 'completed'
)
RETURNING pc.*;
