-- +goose Up

CREATE TABLE public.users (
    id UUID PRIMARY KEY
        REFERENCES auth.users(id) ON DELETE RESTRICT,

    first_name VARCHAR(100),
    last_name VARCHAR(100),
    phone_number VARCHAR(30),

    kyc_status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (
            kyc_status IN (
                'pending',
                'in_review',
                'verified',
                'rejected'
            )
        ),

    kyc_tier SMALLINT NOT NULL DEFAULT 0
        CHECK (kyc_tier BETWEEN 0 AND 2),

    account_status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (
            account_status IN (
                'active',
                'suspended',
                'closed'
            )
        ),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE public.users ENABLE ROW LEVEL SECURITY;

REVOKE ALL ON public.users FROM anon, authenticated;

-- +goose Down

DROP TABLE public.users;
