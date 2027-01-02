-- +goose Up

CREATE TABLE public.income_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL
        REFERENCES public.users(id),

    collection_account_id UUID NOT NULL
        REFERENCES public.collection_accounts(id),

    provider VARCHAR(50) NOT NULL,
    provider_reference VARCHAR(255) NOT NULL,

    amount_kobo BIGINT NOT NULL
        CHECK (amount_kobo > 0),

    currency CHAR(3) NOT NULL DEFAULT 'NGN'
        CHECK (currency = 'NGN'),

    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN (
            'pending', 'confirmed', 'failed'
        )),

    received_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (provider, provider_reference),
    UNIQUE (user_id, id)
);

CREATE TABLE public.split_executions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL
        REFERENCES public.users(id),

    pay_cycle_id UUID NOT NULL,
    income_event_id UUID NOT NULL,

    idempotency_key VARCHAR(255) NOT NULL UNIQUE,

    trigger_type VARCHAR(20) NOT NULL
        CHECK (trigger_type IN ('automatic', 'manual')),

    total_amount_kobo BIGINT NOT NULL
        CHECK (total_amount_kobo > 0),

    allocated_amount_kobo BIGINT NOT NULL DEFAULT 0
        CHECK (allocated_amount_kobo >= 0),

    status VARCHAR(25) NOT NULL DEFAULT 'pending'
        CHECK (status IN (
            'pending', 'processing',
            'completed', 'partially_failed', 'failed'
        )),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ,

    CHECK (allocated_amount_kobo <= total_amount_kobo),

    FOREIGN KEY (user_id, pay_cycle_id)
        REFERENCES public.pay_cycles(user_id, id),

    FOREIGN KEY (user_id, income_event_id)
        REFERENCES public.income_events(user_id, id),

    UNIQUE (pay_cycle_id),
    UNIQUE (income_event_id),
    UNIQUE (user_id, id)
);

CREATE TABLE public.ledger_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID REFERENCES public.users(id),
    wallet_id UUID UNIQUE,

    account_code VARCHAR(150) NOT NULL UNIQUE,
    name VARCHAR(150) NOT NULL,

    account_type VARCHAR(20) NOT NULL
        CHECK (account_type IN (
            'asset', 'liability',
            'equity', 'revenue', 'expense'
        )),

    currency CHAR(3) NOT NULL DEFAULT 'NGN'
        CHECK (currency = 'NGN'),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CHECK (wallet_id IS NULL OR user_id IS NOT NULL),

    FOREIGN KEY (user_id, wallet_id)
        REFERENCES public.wallets(user_id, id)
);

CREATE TABLE public.ledger_transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    reference VARCHAR(255) NOT NULL UNIQUE,
    description TEXT NOT NULL,

    transaction_type VARCHAR(30) NOT NULL
        CHECK (transaction_type IN (
            'income', 'savings',
            'transfer_reserve', 'transfer_settle',
            'transfer_release', 'fee', 'reversal'
        )),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE public.ledger_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    transaction_id UUID NOT NULL
        REFERENCES public.ledger_transactions(id),

    account_id UUID NOT NULL
        REFERENCES public.ledger_accounts(id),

    entry_type VARCHAR(10) NOT NULL
        CHECK (entry_type IN ('debit', 'credit')),

    amount_kobo BIGINT NOT NULL
        CHECK (amount_kobo > 0),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE public.transfers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES public.users(id),

    split_execution_id UUID NOT NULL,
    beneficiary_id UUID NOT NULL,

    amount_kobo BIGINT NOT NULL
        CHECK (amount_kobo > 0),

    currency CHAR(3) NOT NULL DEFAULT 'NGN'
        CHECK (currency = 'NGN'),

    reference VARCHAR(255) NOT NULL UNIQUE,

    provider VARCHAR(50) NOT NULL,
    provider_reference VARCHAR(255),

    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN (
            'pending', 'processing', 'successful',
            'failed', 'unknown', 'reversed'
        )),

    failure_reason TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    FOREIGN KEY (user_id, split_execution_id)
        REFERENCES public.split_executions(user_id, id),

    FOREIGN KEY (user_id, beneficiary_id)
        REFERENCES public.beneficiaries(user_id, id),

    UNIQUE (provider, provider_reference)
);

CREATE INDEX idx_income_events_user
ON public.income_events(user_id);

CREATE INDEX idx_split_executions_user
ON public.split_executions(user_id);

CREATE INDEX idx_ledger_entries_account
ON public.ledger_entries(account_id);

CREATE INDEX idx_ledger_entries_transaction
ON public.ledger_entries(transaction_id);

CREATE INDEX idx_transfers_user
ON public.transfers(user_id);

CREATE INDEX idx_transfers_status
ON public.transfers(status);

ALTER TABLE public.income_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.split_executions ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.ledger_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.ledger_transactions ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.ledger_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.transfers ENABLE ROW LEVEL SECURITY;

REVOKE ALL ON public.income_events FROM anon, authenticated;
REVOKE ALL ON public.split_executions FROM anon, authenticated;
REVOKE ALL ON public.ledger_accounts FROM anon, authenticated;
REVOKE ALL ON public.ledger_transactions FROM anon, authenticated;
REVOKE ALL ON public.ledger_entries FROM anon, authenticated;
REVOKE ALL ON public.transfers FROM anon, authenticated;

-- +goose Down

DROP TABLE public.transfers;
DROP TABLE public.ledger_entries;
DROP TABLE public.ledger_transactions;
DROP TABLE public.ledger_accounts;
DROP TABLE public.split_executions;
DROP TABLE public.income_events;
