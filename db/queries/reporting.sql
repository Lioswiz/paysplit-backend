-- name: ListUserSplitExecutions :many
SELECT
    se.*,
    ie.amount_kobo AS gross_salary_kobo,
    ie.fee_kobo AS salary_fee_kobo,
    ie.net_amount_kobo AS net_salary_kobo,
    ie.provider_reference AS income_reference,
    COALESCE((
        SELECT SUM(i.actual_amount_kobo)
        FROM public.split_execution_items i
        WHERE i.split_execution_id = se.id
        AND i.destination_type = 'wallet'
        AND i.status = 'successful'
    ), 0)::bigint AS wallet_allocated_kobo,
    COALESCE((
        SELECT SUM(i.actual_amount_kobo)
        FROM public.split_execution_items i
        WHERE i.split_execution_id = se.id
        AND i.destination_type = 'beneficiary'
        AND i.status = 'successful'
    ), 0)::bigint AS beneficiary_settled_kobo,
    COALESCE((
        SELECT SUM(i.requested_amount_kobo)
        FROM public.split_execution_items i
        WHERE i.split_execution_id = se.id
        AND i.destination_type = 'beneficiary'
        AND i.status = 'pending'
    ), 0)::bigint AS beneficiary_pending_kobo
FROM public.split_executions se
JOIN public.income_events ie
    ON ie.id = se.income_event_id
   AND ie.user_id = se.user_id
WHERE se.user_id = $1
ORDER BY se.created_at DESC, se.id DESC
LIMIT $2 OFFSET $3;

-- name: GetUserSplitExecution :one
SELECT *
FROM public.split_executions
WHERE user_id = $1
AND id = $2;

-- name: ListUserWalletBalances :many
SELECT
    w.id,
    w.user_id,
    w.name,
    w.wallet_type,
    w.category,
    w.target_amount_kobo,
    w.description,
    w.currency,
    w.status,
    w.created_at,
    w.updated_at,
    COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'credit'), 0)::bigint AS total_credits,
    COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'debit'), 0)::bigint AS total_debits,
    COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'credit') - SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'debit'), 0)::bigint AS balance_kobo
FROM public.wallets w
LEFT JOIN public.ledger_accounts la
    ON la.wallet_id = w.id
   AND la.user_id = w.user_id
LEFT JOIN public.ledger_entries le
    ON le.account_id = la.id
WHERE w.user_id = $1
AND w.status <> 'archived'
GROUP BY w.id
ORDER BY w.wallet_type, w.created_at, w.id;

-- name: GetUserConfirmedSalarySummary :one
SELECT
    COALESCE(SUM(net_amount_kobo), 0)::bigint AS total_confirmed_salary_kobo,
    COUNT(*)::bigint AS confirmed_count
FROM public.income_events
WHERE user_id = $1
AND status = 'confirmed'
AND settlement_status = 'settled'
AND (sqlc.narg(date_from)::timestamptz IS NULL OR settled_at >= sqlc.narg(date_from)::timestamptz)
AND (sqlc.narg(date_to)::timestamptz IS NULL OR settled_at <= sqlc.narg(date_to)::timestamptz);

-- name: ListUserUnallocatedSettledIncome :many
SELECT ie.*
FROM public.income_events ie
LEFT JOIN public.split_executions se
    ON se.income_event_id = ie.id
   AND se.user_id = ie.user_id
WHERE ie.user_id = $1
AND ie.environment = 'sandbox'
AND ie.currency = 'NGN'
AND ie.status = 'confirmed'
AND ie.settlement_status = 'settled'
AND ie.settled_at IS NOT NULL
AND ie.net_amount_kobo > 0
AND se.id IS NULL
ORDER BY ie.settled_at ASC, ie.created_at ASC;

-- name: ListUserCentralTransactions :many
SELECT
    tx.id,
    tx.reference,
    tx.transaction_type,
    tx.description,
    tx.status,
    tx.amount_kobo,
    tx.currency,
    tx.source,
    tx.destination,
    tx.destination_id,
    tx.occurred_at,
    tx.provider_reference,
    tx.failure_reason
FROM (
    SELECT
        ie.id,
        ie.provider_reference AS reference,
        'salary_receipt'::text AS transaction_type,
        ('Salary received (' || ie.provider || ')')::text AS description,
        CASE
            WHEN ie.status = 'confirmed' AND ie.settlement_status = 'settled' THEN 'successful'
            WHEN ie.status = 'failed' OR ie.settlement_status = 'failed' THEN 'failed'
            ELSE 'pending'
        END::text AS status,
        ie.net_amount_kobo AS amount_kobo,
        ie.currency::text AS currency,
        ie.provider::text AS source,
        'Collection Account'::text AS destination,
        ie.collection_account_id::text AS destination_id,
        COALESCE(ie.settled_at, ie.received_at, ie.created_at) AS occurred_at,
        ie.provider_reference::text AS provider_reference,
        NULL::text AS failure_reason
    FROM public.income_events ie
    WHERE ie.user_id = $1

    UNION ALL

    SELECT
        sei.id,
        ('split-item:' || sei.id::text)::text AS reference,
        'wallet_allocation'::text AS transaction_type,
        ('Allocation to ' || sei.destination_name)::text AS description,
        sei.status::text AS status,
        CASE WHEN sei.actual_amount_kobo > 0 THEN sei.actual_amount_kobo ELSE sei.requested_amount_kobo END AS amount_kobo,
        'NGN'::text AS currency,
        'Salary Account'::text AS source,
        sei.destination_name::text AS destination,
        sei.destination_id::text AS destination_id,
        sei.created_at AS occurred_at,
        NULL::text AS provider_reference,
        COALESCE(sei.failure_reason, sei.skip_reason)::text AS failure_reason
    FROM public.split_execution_items sei
    WHERE sei.user_id = $1
    AND sei.destination_type = 'wallet'

    UNION ALL

    SELECT
        t.id,
        t.reference::text AS reference,
        'beneficiary_transfer'::text AS transaction_type,
        ('Transfer to ' || t.destination_account_name)::text AS description,
        t.status::text AS status,
        t.amount_kobo AS amount_kobo,
        t.currency::text AS currency,
        'Salary Account'::text AS source,
        t.destination_account_name::text AS destination,
        t.beneficiary_id::text AS destination_id,
        t.created_at AS occurred_at,
        t.provider_reference::text AS provider_reference,
        t.failure_reason::text AS failure_reason
    FROM public.transfers t
    WHERE t.user_id = $1

    UNION ALL

    SELECT
        wr.id,
        wr.idempotency_key::text AS reference,
        'wallet_return'::text AS transaction_type,
        'Wallet return to salary account'::text AS description,
        wr.status::text AS status,
        wr.amount_kobo AS amount_kobo,
        wr.currency::text AS currency,
        'Wallet'::text AS source,
        'Salary Account'::text AS destination,
        wr.wallet_id::text AS destination_id,
        wr.created_at AS occurred_at,
        NULL::text AS provider_reference,
        wr.failure_reason::text AS failure_reason
    FROM public.wallet_return_requests wr
    WHERE wr.user_id = $1
) tx
WHERE (sqlc.narg(tx_type)::text IS NULL OR tx.transaction_type = sqlc.narg(tx_type)::text)
AND (sqlc.narg(status)::text IS NULL OR tx.status = sqlc.narg(status)::text)
AND (sqlc.narg(destination_id)::text IS NULL OR tx.destination_id = sqlc.narg(destination_id)::text)
AND (sqlc.narg(date_from)::timestamptz IS NULL OR tx.occurred_at >= sqlc.narg(date_from)::timestamptz)
AND (sqlc.narg(date_to)::timestamptz IS NULL OR tx.occurred_at <= sqlc.narg(date_to)::timestamptz)
AND (
    sqlc.narg(search)::text IS NULL
    OR tx.description ILIKE '%' || sqlc.narg(search)::text || '%'
    OR tx.reference ILIKE '%' || sqlc.narg(search)::text || '%'
)
ORDER BY tx.occurred_at DESC, tx.id DESC
LIMIT $2 OFFSET $3;

-- name: GetUserWalletTotals :one
SELECT
    COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'credit'), 0)::bigint AS total_allocated_kobo,
    COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'debit'), 0)::bigint AS total_returned_kobo
FROM public.ledger_accounts la
JOIN public.ledger_entries le ON le.account_id = la.id
WHERE la.user_id = $1
AND la.wallet_id = $2;

-- name: GetUserWalletLinkedRule :one
SELECT *
FROM public.split_rules
WHERE user_id = $1
AND wallet_id = $2
AND status <> 'deleted'
LIMIT 1;

-- name: GetUserBeneficiaryLinkedRule :one
SELECT *
FROM public.split_rules
WHERE user_id = $1
AND beneficiary_id = $2
AND status <> 'deleted'
LIMIT 1;

-- name: GetPendingTransferReserveTotal :one
SELECT COALESCE(SUM(amount_kobo), 0)::bigint
FROM public.transfers
WHERE user_id = $1
AND status IN ('pending', 'processing', 'unknown');

-- name: GetSuccessfulTransferTotal :one
SELECT COALESCE(SUM(amount_kobo), 0)::bigint
FROM public.transfers
WHERE user_id = $1
AND status = 'successful';

-- name: GetSuccessfulWalletAllocationTotal :one
SELECT COALESCE(SUM(actual_amount_kobo), 0)::bigint
FROM public.split_execution_items
WHERE user_id = $1
AND destination_type = 'wallet'
AND status = 'successful';
