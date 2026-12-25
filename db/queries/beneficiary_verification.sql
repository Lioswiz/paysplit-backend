-- name: CreateBeneficiaryVerification :one
INSERT INTO public.beneficiary_verifications (
    user_id,
    beneficiary_id,
    provider,
    environment,
    bank_code,
    request_id,
    status
)
SELECT
    b.user_id,
    b.id,
    'squad',
    'sandbox',
    b.bank_code,
    sqlc.arg(request_id)::uuid,
    'pending'
FROM public.beneficiaries b
WHERE b.id = sqlc.arg(beneficiary_id)::uuid
AND b.user_id = sqlc.arg(user_id)::uuid
AND b.status = 'active'
AND b.bank_code ~ '^[0-9]{6}$'
AND b.account_number ~ '^[0-9]{10}$'
AND b.is_verified = FALSE
ON CONFLICT DO NOTHING
RETURNING *;


-- name: GetBeneficiaryVerification :one
SELECT *
FROM public.beneficiary_verifications
WHERE id = sqlc.arg(id)::uuid
AND user_id = sqlc.arg(user_id)::uuid
AND beneficiary_id = sqlc.arg(beneficiary_id)::uuid
AND provider = 'squad'
AND environment = 'sandbox';


-- name: GetBeneficiaryVerificationByRequest :one
SELECT *
FROM public.beneficiary_verifications
WHERE request_id = sqlc.arg(request_id)::uuid
AND user_id = sqlc.arg(user_id)::uuid
AND beneficiary_id = sqlc.arg(beneficiary_id)::uuid
AND provider = 'squad'
AND environment = 'sandbox';


-- name: GetPendingBeneficiaryVerification :one
SELECT *
FROM public.beneficiary_verifications
WHERE user_id = sqlc.arg(user_id)::uuid
AND beneficiary_id = sqlc.arg(beneficiary_id)::uuid
AND provider = 'squad'
AND environment = 'sandbox'
AND status = 'pending';


-- name: LockBeneficiaryVerification :one
SELECT *
FROM public.beneficiary_verifications
WHERE id = sqlc.arg(id)::uuid
AND user_id = sqlc.arg(user_id)::uuid
AND beneficiary_id = sqlc.arg(beneficiary_id)::uuid
AND provider = 'squad'
AND environment = 'sandbox'
FOR UPDATE;


-- name: CompleteBeneficiaryVerification :one
UPDATE public.beneficiary_verifications AS v
SET status = 'verified',
    details_fingerprint = sqlc.arg(details_fingerprint)::bytea,
    name_matched = TRUE,
    failure_reason = NULL,
    verified_at = NOW(),
    updated_at = NOW()
WHERE v.id = sqlc.arg(id)::uuid
AND v.user_id = sqlc.arg(user_id)::uuid
AND v.beneficiary_id = sqlc.arg(beneficiary_id)::uuid
AND v.request_id = sqlc.arg(request_id)::uuid
AND v.provider = 'squad'
AND v.environment = 'sandbox'
AND v.status = 'pending'
AND octet_length(sqlc.arg(details_fingerprint)::bytea) = 32
AND v.created_at > NOW() - INTERVAL '5 minutes'
AND EXISTS (
    SELECT 1
    FROM public.beneficiaries b
    WHERE b.id = v.beneficiary_id
    AND b.user_id = v.user_id
    AND b.status = 'active'
    AND b.bank_code = v.bank_code
    AND b.bank_code = sqlc.arg(expected_bank_code)::text
    AND b.account_number = sqlc.arg(expected_account_number)::text
    AND b.account_name = sqlc.arg(expected_account_name)::text
)
RETURNING v.*;


-- name: RecordBeneficiaryVerificationMismatch :one
UPDATE public.beneficiary_verifications
SET status = 'mismatch',
    name_matched = FALSE,
    failure_reason = 'name_mismatch',
    verified_at = NULL,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid
AND user_id = sqlc.arg(user_id)::uuid
AND beneficiary_id = sqlc.arg(beneficiary_id)::uuid
AND request_id = sqlc.arg(request_id)::uuid
AND provider = 'squad'
AND environment = 'sandbox'
AND status = 'pending'
AND created_at > NOW() - INTERVAL '5 minutes'
RETURNING *;


-- name: FailBeneficiaryVerification :one
UPDATE public.beneficiary_verifications
SET status = 'failed',
    name_matched = NULL,
    failure_reason = sqlc.arg(failure_reason)::text,
    verified_at = NULL,
    updated_at = NOW()
WHERE id = sqlc.arg(id)::uuid
AND user_id = sqlc.arg(user_id)::uuid
AND beneficiary_id = sqlc.arg(beneficiary_id)::uuid
AND request_id = sqlc.arg(request_id)::uuid
AND provider = 'squad'
AND environment = 'sandbox'
AND status = 'pending'
AND created_at > NOW() - INTERVAL '5 minutes'
AND sqlc.arg(failure_reason)::text IN (
    'invalid_bank_details',
    'account_mismatch',
    'provider_unavailable',
    'provider_rejected',
    'invalid_response',
    'request_timeout',
    'request_cancelled'
)
RETURNING *;


-- name: ExpirePendingBeneficiaryVerification :one
UPDATE public.beneficiary_verifications
SET status = 'failed',
    name_matched = NULL,
    failure_reason = 'verification_expired',
    verified_at = NULL,
    updated_at = NOW()
WHERE user_id = sqlc.arg(user_id)::uuid
AND beneficiary_id = sqlc.arg(beneficiary_id)::uuid
AND provider = 'squad'
AND environment = 'sandbox'
AND status = 'pending'
AND created_at <= NOW() - INTERVAL '5 minutes'
RETURNING *;


-- name: ListBeneficiaryVerificationHistory :many
SELECT *
FROM public.beneficiary_verifications
WHERE user_id = sqlc.arg(user_id)::uuid
AND beneficiary_id = sqlc.arg(beneficiary_id)::uuid
AND provider = 'squad'
AND environment = 'sandbox'
ORDER BY created_at DESC, id DESC
LIMIT 50;


-- name: GetLatestSuccessfulBeneficiaryVerification :one
SELECT *
FROM public.beneficiary_verifications
WHERE user_id = sqlc.arg(user_id)::uuid
AND beneficiary_id = sqlc.arg(beneficiary_id)::uuid
AND provider = 'squad'
AND environment = 'sandbox'
AND status = 'verified'
AND name_matched IS TRUE
AND verified_at IS NOT NULL
ORDER BY verified_at DESC, id DESC
LIMIT 1;
