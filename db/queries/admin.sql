-- name: CreateAdminUser :one
INSERT INTO public.admin_users (
    email,
    password_hash,
    first_name,
    last_name,
    phone_number,
    role
)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetAdminByEmail :one
SELECT *
FROM public.admin_users
WHERE LOWER(email) = LOWER($1);

-- name: GetAdminByID :one
SELECT *
FROM public.admin_users
WHERE id = $1;

-- name: UpdateAdminProfile :one
UPDATE public.admin_users
SET first_name = $2,
    last_name = $3,
    phone_number = $4,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateAdminPassword :one
UPDATE public.admin_users
SET password_hash = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: TouchAdminLastLogin :exec
UPDATE public.admin_users
SET last_login_at = NOW(),
    updated_at = NOW()
WHERE id = $1;

-- name: CreateAdminSession :one
INSERT INTO public.admin_sessions (
    admin_id,
    token_hash,
    expires_at,
    ip_address,
    user_agent
)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetActiveAdminSessionByHash :one
SELECT
    s.id AS session_id,
    s.admin_id,
    s.expires_at,
    a.email,
    a.first_name,
    a.last_name,
    a.phone_number,
    a.role,
    a.status
FROM public.admin_sessions s
JOIN public.admin_users a ON a.id = s.admin_id
WHERE s.token_hash = $1
AND s.revoked_at IS NULL
AND s.expires_at > NOW()
AND a.status = 'active';

-- name: RevokeAdminSessionByHash :exec
UPDATE public.admin_sessions
SET revoked_at = NOW()
WHERE token_hash = $1
AND revoked_at IS NULL;

-- name: RevokeAllAdminSessions :exec
UPDATE public.admin_sessions
SET revoked_at = NOW()
WHERE admin_id = $1
AND revoked_at IS NULL;

-- name: CreateAdminPasswordReset :one
INSERT INTO public.admin_password_resets (
    admin_id,
    code_hash,
    expires_at
)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetValidAdminPasswordReset :one
SELECT *
FROM public.admin_password_resets
WHERE admin_id = $1
AND code_hash = $2
AND used_at IS NULL
AND expires_at > NOW()
ORDER BY created_at DESC
LIMIT 1;

-- name: MarkAdminPasswordResetUsed :exec
UPDATE public.admin_password_resets
SET used_at = NOW()
WHERE id = $1
AND used_at IS NULL;

-- name: AdminPlatformOverview :one
SELECT
    COUNT(*)::bigint AS total_users,
    COUNT(*) FILTER (WHERE kyc_status = 'verified')::bigint AS verified_users,
    COUNT(*) FILTER (WHERE kyc_status <> 'verified')::bigint AS unverified_users,
    COALESCE((
        SELECT SUM(net_amount_kobo)
        FROM public.income_events
        WHERE status = 'confirmed'
        AND settlement_status = 'settled'
    ), 0)::bigint AS total_confirmed_salary_kobo
FROM public.users;

-- name: AdminListUsers :many
SELECT
    u.*,
    ca.id AS collection_account_id,
    ca.status AS collection_account_status,
    ca.bank_name AS collection_bank_name,
    ca.account_number AS collection_account_number,
    ca.account_name AS collection_account_name
FROM public.users u
LEFT JOIN public.collection_accounts ca ON ca.user_id = u.id
WHERE (
    sqlc.narg(search)::text IS NULL
    OR COALESCE(u.first_name, '') ILIKE '%' || sqlc.narg(search)::text || '%'
    OR COALESCE(u.last_name, '') ILIKE '%' || sqlc.narg(search)::text || '%'
    OR COALESCE(u.phone_number, '') ILIKE '%' || sqlc.narg(search)::text || '%'
    OR u.id::text = sqlc.narg(search)::text
)
AND (sqlc.narg(kyc_status)::text IS NULL OR u.kyc_status = sqlc.narg(kyc_status)::text)
ORDER BY u.created_at DESC, u.id DESC
LIMIT $1 OFFSET $2;

-- name: AdminListSalaryTransactions :many
SELECT
    ie.*,
    u.first_name AS user_first_name,
    u.last_name AS user_last_name,
    u.kyc_status AS user_kyc_status,
    se.id AS split_execution_id,
    se.status AS split_execution_status,
    se.allocated_amount_kobo AS split_allocated_amount_kobo
FROM public.income_events ie
JOIN public.users u ON u.id = ie.user_id
LEFT JOIN public.split_executions se ON se.income_event_id = ie.id
WHERE (sqlc.narg(user_id)::uuid IS NULL OR ie.user_id = sqlc.narg(user_id)::uuid)
AND (sqlc.narg(status)::text IS NULL OR ie.status = sqlc.narg(status)::text)
AND (sqlc.narg(date_from)::timestamptz IS NULL OR ie.created_at >= sqlc.narg(date_from)::timestamptz)
AND (sqlc.narg(date_to)::timestamptz IS NULL OR ie.created_at <= sqlc.narg(date_to)::timestamptz)
ORDER BY ie.created_at DESC, ie.id DESC
LIMIT $1 OFFSET $2;

-- name: CreateAdminTestPayin :one
INSERT INTO public.admin_test_payins (
    admin_id,
    user_id,
    collection_account_id,
    income_event_id,
    amount_kobo,
    provider,
    provider_reference,
    environment,
    status,
    notes
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, 'sandbox', 'pending', $8
)
RETURNING *;

-- name: GetAdminTestPayin :one
SELECT *
FROM public.admin_test_payins
WHERE id = $1;

-- name: ListAdminTestPayins :many
SELECT *
FROM public.admin_test_payins
WHERE (sqlc.narg(user_id)::uuid IS NULL OR user_id = sqlc.narg(user_id)::uuid)
ORDER BY created_at DESC, id DESC
LIMIT $1 OFFSET $2;

-- name: UpdateAdminTestPayinStatus :one
UPDATE public.admin_test_payins
SET status = $2,
    income_event_id = COALESCE($3, income_event_id),
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: SyncAdminTestPayinByProviderRef :exec
UPDATE public.admin_test_payins
SET status = $2,
    updated_at = NOW()
WHERE provider_reference = $1;
