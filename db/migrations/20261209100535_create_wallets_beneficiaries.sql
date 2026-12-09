-- +goose Up

CREATE TABLE public.wallets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,

    name VARCHAR(100) NOT NULL,

    wallet_type VARCHAR(20) NOT NULL
        CHECK (wallet_type IN ('available', 'savings')),

    currency CHAR(3) NOT NULL DEFAULT 'NGN'
        CHECK (currency = 'NGN'),

    status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'inactive', 'archived')),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (user_id, name),
    UNIQUE (user_id, id)
);

CREATE INDEX idx_wallets_user_id
ON public.wallets(user_id);

CREATE UNIQUE INDEX idx_one_available_wallet
ON public.wallets(user_id)
WHERE wallet_type = 'available';

CREATE TABLE public.beneficiaries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,

    name VARCHAR(150) NOT NULL,
    bank_name VARCHAR(150) NOT NULL,
    bank_code VARCHAR(20) NOT NULL,
    account_name VARCHAR(150) NOT NULL,

    account_number VARCHAR(10) NOT NULL
        CHECK (account_number ~ '^[0-9]{10}$'),

    provider VARCHAR(50),
    recipient_code VARCHAR(255),

    is_verified BOOLEAN NOT NULL DEFAULT FALSE,

    status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'inactive', 'archived')),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (user_id, bank_code, account_number),
    UNIQUE (provider, recipient_code),
    UNIQUE (user_id, id)
);

CREATE INDEX idx_beneficiaries_user_id
ON public.beneficiaries(user_id);

ALTER TABLE public.wallets ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.beneficiaries ENABLE ROW LEVEL SECURITY;

REVOKE ALL ON public.wallets FROM anon, authenticated;
REVOKE ALL ON public.beneficiaries FROM anon, authenticated;

-- +goose Down

DROP TABLE public.beneficiaries;
DROP TABLE public.wallets;
