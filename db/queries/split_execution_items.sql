-- name: CreateSplitExecutionItem :one
INSERT INTO public.split_execution_items (
    user_id,
    split_execution_id,
    split_rule_id,
    rule_name,
    destination_type,
    destination_id,
    destination_name,
    destination_category,
    allocation_type,
    priority,
    requested_amount_kobo,
    actual_amount_kobo,
    available_before_kobo,
    status,
    skip_reason,
    failure_reason,
    transfer_id
)
VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10,
    $11, $12, $13, $14, $15,
    $16, $17
)
RETURNING *;

-- name: ListSplitExecutionItems :many
SELECT *
FROM public.split_execution_items
WHERE user_id = $1
AND split_execution_id = $2
ORDER BY priority, created_at, id;

-- name: ListRuleExecutionHistory :many
SELECT
    i.*,
    se.income_event_id,
    se.trigger_type,
    se.status AS execution_status,
    se.created_at AS execution_created_at
FROM public.split_execution_items i
JOIN public.split_executions se
    ON se.id = i.split_execution_id
   AND se.user_id = i.user_id
WHERE i.user_id = $1
AND i.split_rule_id = $2
ORDER BY i.created_at DESC, i.id DESC
LIMIT $3 OFFSET $4;

-- name: UpdateSplitExecutionItemStatusByTransfer :exec
UPDATE public.split_execution_items
SET status = $3,
    actual_amount_kobo = $4,
    failure_reason = $5,
    updated_at = NOW()
WHERE user_id = $1
AND transfer_id = $2;

-- name: FinalizeSplitExecutionStatus :one
UPDATE public.split_executions
SET status = $3,
    completed_at = CASE
        WHEN $3 IN ('completed', 'successful', 'partially_completed', 'partially_failed', 'failed')
        THEN COALESCE(completed_at, NOW())
        ELSE completed_at
    END
WHERE id = $1
AND user_id = $2
RETURNING *;
