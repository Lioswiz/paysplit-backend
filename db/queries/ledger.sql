-- name: CreateLedgerAccount :one
INSERT INTO public.ledger_accounts (
    user_id,
    wallet_id,
    account_code,
    name,
    account_type
)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetLedgerAccountByID :one
SELECT *
FROM public.ledger_accounts
WHERE id = $1;

-- name: GetLedgerAccountByCode :one
SELECT *
FROM public.ledger_accounts
WHERE account_code = $1;

-- name: GetWalletLedgerAccount :one
SELECT *
FROM public.ledger_accounts
WHERE user_id = $1
AND wallet_id = $2;

-- name: ListUserLedgerAccounts :many
SELECT *
FROM public.ledger_accounts
WHERE user_id = $1
ORDER BY created_at DESC;

-- name: LockLedgerAccount :one
SELECT *
FROM public.ledger_accounts
WHERE id = $1
FOR UPDATE;

-- name: CreateLedgerTransaction :one
INSERT INTO public.ledger_transactions (
    reference,
    description,
    transaction_type
)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetLedgerTransactionByReference :one
SELECT *
FROM public.ledger_transactions
WHERE reference = $1;

-- name: CreateLedgerEntry :one
INSERT INTO public.ledger_entries (
    transaction_id,
    account_id,
    entry_type,
    amount_kobo
)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListLedgerTransactionEntries :many
SELECT *
FROM public.ledger_entries
WHERE transaction_id = $1
ORDER BY created_at, id;

-- name: GetLedgerAccountBalance :one
SELECT
    COALESCE(
        SUM(amount_kobo)
        FILTER (WHERE entry_type = 'debit'),
        0
    )::BIGINT AS total_debits,
    COALESCE(
        SUM(amount_kobo)
        FILTER (WHERE entry_type = 'credit'),
        0
    )::BIGINT AS total_credits
FROM public.ledger_entries
WHERE account_id = $1;

-- name: ListLedgerAccountEntries :many
SELECT *
FROM public.ledger_entries
WHERE account_id = $1
ORDER BY created_at DESC, id DESC
LIMIT 100;
