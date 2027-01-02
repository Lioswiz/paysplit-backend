-- name: CreateKYCSession :one
INSERT INTO public.kyc_sessions (
    user_id,
    provider,
    environment
) VALUES (
    $1, $2, $3
)
RETURNING *;

-- name: GetKYCSession :one
SELECT *
FROM public.kyc_sessions
WHERE id = $1
AND user_id = $2;

-- name: ListUserKYCSessions :many
SELECT *
FROM public.kyc_sessions
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT 50;

-- name: CreateKYCVerification :one
INSERT INTO public.kyc_verifications (
    user_id,
    session_id,
    provider,
    verification_type,
    environment
) VALUES (
    $1, $2, $3, $4, $5
)
RETURNING *;

-- name: UpdateKYCVerificationResult :one
UPDATE public.kyc_verifications
SET
    status = sqlc.arg(status)::varchar,
    provider_reference = sqlc.narg(provider_reference),
    response_code = sqlc.narg(response_code),
    confidence_score = sqlc.narg(confidence_score),
    failure_reason = sqlc.narg(failure_reason),
    verified_at = CASE
        WHEN sqlc.arg(status)::varchar = 'verified'
        THEN NOW()
        ELSE NULL
    END,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid
AND user_id = sqlc.arg(user_id)::uuid
AND status IN ('pending', 'in_review')
RETURNING *;

-- name: ListKYCSessionVerifications :many
SELECT *
FROM public.kyc_verifications
WHERE session_id = $1
AND user_id = $2
ORDER BY created_at ASC;

-- name: ListUserKYCVerifications :many
SELECT *
FROM public.kyc_verifications
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT 100;

-- name: CountVerifiedKYCChecks :one
SELECT COUNT(*)
FROM public.kyc_verifications
WHERE session_id = $1
AND user_id = $2
AND environment = $3
AND status = 'verified'
AND provider_reference IS NOT NULL
AND provider_reference <> '';

-- name: UpdateKYCSessionStatus :one
UPDATE public.kyc_sessions
SET
    status = sqlc.arg(status)::varchar,
    updated_at = NOW(),
    completed_at = CASE
        WHEN sqlc.arg(status)::varchar IN (
            'verified', 'rejected', 'failed'
        )
        THEN NOW()
        ELSE NULL
    END
WHERE id = sqlc.arg(id)::uuid
AND user_id = sqlc.arg(user_id)::uuid
AND status IN ('pending', 'in_review')
RETURNING *;

-- name: GetLatestKYCSession :one
SELECT *
FROM public.kyc_sessions
WHERE user_id = $1
AND environment = $2
ORDER BY created_at DESC
LIMIT 1;

-- name: ExpireAbandonedKYCSessions :exec
UPDATE public.kyc_sessions
SET
    status = 'failed',
    updated_at = NOW(),
    completed_at = NOW()
WHERE user_id = $1
AND environment = $2
AND status = 'pending'
AND updated_at < NOW() - INTERVAL '5 minutes';
