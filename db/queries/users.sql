-- name: CreateUserProfile :one
INSERT INTO public.users (
    id,
    first_name,
    last_name,
    phone_number
) VALUES (
    $1, $2, $3, $4
)
RETURNING *;

-- name: GetUserByID :one
SELECT *
FROM public.users
WHERE id = $1;

-- name: UpdateUserProfile :one
UPDATE public.users
SET
    first_name = $2,
    last_name = $3,
    phone_number = $4,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: GetUserKYCStatus :one
SELECT
    kyc_status,
    kyc_tier,
    account_status
FROM public.users
WHERE id = $1;

-- name: EnsureUserProfile :exec
INSERT INTO public.users (id)
VALUES ($1)
ON CONFLICT (id) DO NOTHING;


-- name: UpdateUserCountryAndPhone :one
UPDATE public.users
SET country_code = $2,
    phone_number = $3,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateUserExpectedSalaryDay :one
UPDATE public.users
SET expected_salary_day = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: CompleteUserOnboarding :one
UPDATE public.users
SET onboarding_completed_at = COALESCE(onboarding_completed_at, NOW()),
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: CloseUserAccount :one
UPDATE public.users
SET account_status = 'closed',
    closed_at = COALESCE(closed_at, NOW()),
    closure_reason = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING *;
