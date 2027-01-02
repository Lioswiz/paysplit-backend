-- +goose Up

CREATE TABLE public.beneficiary_verifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL,

    beneficiary_id UUID NOT NULL,

    provider VARCHAR(50) NOT NULL
        CHECK (provider = 'squad'),

    environment VARCHAR(20) NOT NULL
        CHECK (environment = 'sandbox'),

    bank_code VARCHAR(6) NOT NULL
        CHECK (bank_code ~ '^[0-9]{6}$'),

    request_id UUID NOT NULL,

    status VARCHAR(20) NOT NULL
        CHECK (
            status IN (
                'pending',
                'verified',
                'mismatch',
                'failed'
            )
        ),

    name_matched BOOLEAN,

    failure_reason VARCHAR(50),

    verified_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT fk_beneficiary_verification_owner
        FOREIGN KEY (user_id, beneficiary_id)
        REFERENCES public.beneficiaries(user_id, id)
        ON DELETE RESTRICT,

    CONSTRAINT uq_beneficiary_verification_request
        UNIQUE (provider, environment, request_id),

    CONSTRAINT chk_beneficiary_verification_failure
        CHECK (
            failure_reason IS NULL OR
            failure_reason IN (
                'invalid_bank_details',
                'account_mismatch',
                'name_mismatch',
                'provider_unavailable',
                'provider_rejected',
                'invalid_response',
                'request_timeout',
                'request_cancelled',
                'verification_expired'
            )
        ),

    CONSTRAINT chk_beneficiary_verification_state
        CHECK (
            (
                status = 'pending'
                AND name_matched IS NULL
                AND failure_reason IS NULL
                AND verified_at IS NULL
            )
            OR
            (
                status = 'verified'
                AND name_matched IS TRUE
                AND failure_reason IS NULL
                AND verified_at IS NOT NULL
            )
            OR
            (
                status = 'mismatch'
                AND name_matched IS FALSE
                AND failure_reason IS NOT NULL
                AND failure_reason = 'name_mismatch'
                AND verified_at IS NULL
            )
            OR
            (
                status = 'failed'
                AND name_matched IS NULL
                AND failure_reason IS NOT NULL
                AND failure_reason <> 'name_mismatch'
                AND verified_at IS NULL
            )
        ),

    CONSTRAINT chk_beneficiary_verification_dates
        CHECK (
            updated_at >= created_at
            AND (
                verified_at IS NULL OR
                (
                    verified_at >= created_at
                    AND verified_at <= updated_at
                )
            )
        )
);

CREATE INDEX idx_beneficiary_verifications_history
ON public.beneficiary_verifications (
    user_id,
    beneficiary_id,
    created_at DESC,
    id
);

CREATE UNIQUE INDEX uq_beneficiary_verifications_pending
ON public.beneficiary_verifications (
    user_id,
    beneficiary_id,
    provider,
    environment
)
WHERE status = 'pending';

CREATE INDEX idx_beneficiary_verifications_success
ON public.beneficiary_verifications (
    user_id,
    beneficiary_id,
    provider,
    environment,
    verified_at DESC
)
WHERE status = 'verified';

ALTER TABLE public.beneficiary_verifications
ENABLE ROW LEVEL SECURITY;

REVOKE ALL ON public.beneficiary_verifications
FROM PUBLIC, anon, authenticated;

-- +goose Down

-- Prevent accidental deletion of verification history.
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE public.beneficiary_verifications
        IN ACCESS EXCLUSIVE MODE;

    IF EXISTS (
        SELECT 1
        FROM public.beneficiary_verifications
    ) THEN
        RAISE EXCEPTION
            'Cannot remove non-empty beneficiary verification history';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP TABLE public.beneficiary_verifications;
