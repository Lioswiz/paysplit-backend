-- +goose Up

CREATE TABLE public.kyc_verifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,

    provider VARCHAR(50) NOT NULL,

    verification_type VARCHAR(20) NOT NULL
        CHECK (verification_type IN ('nin', 'bvn', 'liveness')),

    provider_reference VARCHAR(255),

    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN (
            'pending',
            'in_review',
            'verified',
            'rejected',
            'failed'
        )),

    failure_reason TEXT,
    verified_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (provider, provider_reference)
);

CREATE INDEX idx_kyc_user_id
ON public.kyc_verifications(user_id);

CREATE TABLE public.collection_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL UNIQUE
        REFERENCES public.users(id) ON DELETE RESTRICT,

    provider VARCHAR(50) NOT NULL,
    provider_reference VARCHAR(255),

    bank_name VARCHAR(150),
    bank_code VARCHAR(20),

    account_name VARCHAR(150),
    account_number VARCHAR(30),

    currency CHAR(3) NOT NULL DEFAULT 'NGN'
        CHECK (currency = 'NGN'),

    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN (
            'pending',
            'active',
            'inactive',
            'failed'
        )),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (provider, provider_reference),
    UNIQUE (bank_code, account_number)
);

ALTER TABLE public.kyc_verifications
ENABLE ROW LEVEL SECURITY;

ALTER TABLE public.collection_accounts
ENABLE ROW LEVEL SECURITY;

REVOKE ALL ON public.kyc_verifications
FROM anon, authenticated;

REVOKE ALL ON public.collection_accounts
FROM anon, authenticated;

-- +goose Down

DROP TABLE public.collection_accounts;
DROP TABLE public.kyc_verifications;
