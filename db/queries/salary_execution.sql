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
    environment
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
    'sandbox'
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
