-- +goose Up

CREATE TABLE public.kyc_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,

    provider VARCHAR(50) NOT NULL,

    environment VARCHAR(20) NOT NULL
        CHECK (environment IN ('sandbox', 'live')),

    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN (
            'pending',
            'in_review',
            'verified',
            'rejected',
            'failed'
        )),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ,

    UNIQUE (id, user_id, provider, environment)
);

CREATE INDEX idx_kyc_sessions_user_id
ON public.kyc_sessions(user_id);

CREATE UNIQUE INDEX idx_kyc_active_session
ON public.kyc_sessions(user_id, environment)
WHERE status IN ('pending', 'in_review');

ALTER TABLE public.kyc_sessions
ENABLE ROW LEVEL SECURITY;

REVOKE ALL ON public.kyc_sessions
FROM anon, authenticated;

ALTER TABLE public.kyc_verifications
DROP CONSTRAINT kyc_verifications_verification_type_check;

ALTER TABLE public.kyc_verifications
ADD CONSTRAINT kyc_verifications_verification_type_check
CHECK (
    verification_type IN (
        'nin',
        'bvn',
        'liveness',
        'bvn_face',
        'nin_face'
    )
);

ALTER TABLE public.kyc_verifications
ADD COLUMN session_id UUID,
ADD COLUMN environment VARCHAR(20)
    NOT NULL DEFAULT 'sandbox',
ADD COLUMN response_code VARCHAR(30),
ADD COLUMN confidence_score DOUBLE PRECISION;

ALTER TABLE public.kyc_verifications
ADD CONSTRAINT kyc_verification_environment_check
CHECK (environment IN ('sandbox', 'live'));

ALTER TABLE public.kyc_verifications
ADD CONSTRAINT kyc_verification_session_fk
FOREIGN KEY (
    session_id,
    user_id,
    provider,
    environment
)
REFERENCES public.kyc_sessions (
    id,
    user_id,
    provider,
    environment
)
ON DELETE RESTRICT;

CREATE UNIQUE INDEX idx_kyc_session_verification_type
ON public.kyc_verifications (
    session_id,
    verification_type
)
WHERE session_id IS NOT NULL;

CREATE INDEX idx_kyc_verification_session
ON public.kyc_verifications(session_id);

-- +goose Down

DROP INDEX public.idx_kyc_verification_session;
DROP INDEX public.idx_kyc_session_verification_type;

ALTER TABLE public.kyc_verifications
DROP CONSTRAINT kyc_verification_session_fk;

ALTER TABLE public.kyc_verifications
DROP CONSTRAINT kyc_verification_environment_check;

ALTER TABLE public.kyc_verifications
DROP CONSTRAINT kyc_verifications_verification_type_check;

ALTER TABLE public.kyc_verifications
ADD CONSTRAINT kyc_verifications_verification_type_check
CHECK (verification_type IN ('nin', 'bvn', 'liveness'));

ALTER TABLE public.kyc_verifications
DROP COLUMN session_id,
DROP COLUMN environment,
DROP COLUMN response_code,
DROP COLUMN confidence_score;

DROP TABLE public.kyc_sessions;
