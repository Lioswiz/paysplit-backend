-- +goose Up

CREATE TABLE public.split_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,

    name VARCHAR(150) NOT NULL,

    destination_type VARCHAR(20) NOT NULL
        CHECK (destination_type IN ('wallet', 'beneficiary')),

    wallet_id UUID,
    beneficiary_id UUID,

    allocation_type VARCHAR(20) NOT NULL
        CHECK (allocation_type IN ('fixed', 'percentage')),

    fixed_amount_kobo BIGINT,
    percentage_bps INTEGER,

    priority INTEGER NOT NULL DEFAULT 1
        CHECK (priority > 0),

    is_active BOOLEAN NOT NULL DEFAULT TRUE,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    FOREIGN KEY (user_id, wallet_id)
        REFERENCES public.wallets(user_id, id)
        ON DELETE RESTRICT,

    FOREIGN KEY (user_id, beneficiary_id)
        REFERENCES public.beneficiaries(user_id, id)
        ON DELETE RESTRICT,

    CHECK (
        (destination_type = 'wallet'
            AND wallet_id IS NOT NULL
            AND beneficiary_id IS NULL)
        OR
        (destination_type = 'beneficiary'
            AND beneficiary_id IS NOT NULL
            AND wallet_id IS NULL)
    ),

    CHECK (
        (allocation_type = 'fixed'
            AND fixed_amount_kobo IS NOT NULL
            AND fixed_amount_kobo > 0
            AND percentage_bps IS NULL)
        OR
        (allocation_type = 'percentage'
            AND percentage_bps IS NOT NULL
            AND percentage_bps BETWEEN 1 AND 10000
            AND fixed_amount_kobo IS NULL)
    )
);

CREATE INDEX idx_split_rules_user
ON public.split_rules(user_id);

CREATE TABLE public.pay_cycles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,

    period_start DATE NOT NULL,
    period_end DATE NOT NULL,

    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN (
            'pending',
            'processing',
            'completed',
            'failed'
        )),

    executed_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CHECK (period_end >= period_start),

    UNIQUE (user_id, period_start),
    UNIQUE (user_id, id)
);

CREATE INDEX idx_pay_cycles_user
ON public.pay_cycles(user_id);

ALTER TABLE public.split_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.pay_cycles ENABLE ROW LEVEL SECURITY;

REVOKE ALL ON public.split_rules FROM anon, authenticated;
REVOKE ALL ON public.pay_cycles FROM anon, authenticated;

-- +goose Down

DROP TABLE public.pay_cycles;
DROP TABLE public.split_rules;
