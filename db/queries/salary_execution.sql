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
