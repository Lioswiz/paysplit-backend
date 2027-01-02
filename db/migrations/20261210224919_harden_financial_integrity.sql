-- +goose Up

-- Collection account ownership and sandbox protection

ALTER TABLE public.collection_accounts
ADD COLUMN environment VARCHAR(10)
NOT NULL DEFAULT 'sandbox'
CHECK (environment = 'sandbox');

ALTER TABLE public.collection_accounts
ADD CONSTRAINT collection_accounts_user_id_id_unique
UNIQUE (user_id, id);

ALTER TABLE public.income_events
ADD CONSTRAINT income_events_collection_owner_fk
FOREIGN KEY (user_id, collection_account_id)
REFERENCES public.collection_accounts(user_id, id);

-- Income reconciliation

ALTER TABLE public.income_events
ADD COLUMN environment VARCHAR(10)
NOT NULL DEFAULT 'sandbox'
CHECK (environment = 'sandbox');

ALTER TABLE public.income_events
ADD COLUMN fee_kobo BIGINT NOT NULL DEFAULT 0
CHECK (fee_kobo >= 0);

ALTER TABLE public.income_events
ADD COLUMN net_amount_kobo BIGINT;

UPDATE public.income_events
SET net_amount_kobo = amount_kobo - fee_kobo;

ALTER TABLE public.income_events
ALTER COLUMN net_amount_kobo SET NOT NULL;

ALTER TABLE public.income_events
ADD CONSTRAINT income_amount_reconciliation
CHECK (
    fee_kobo <= amount_kobo
    AND net_amount_kobo >= 0
    AND net_amount_kobo = amount_kobo - fee_kobo
);

ALTER TABLE public.income_events
ADD COLUMN settlement_status VARCHAR(20)
NOT NULL DEFAULT 'pending'
CHECK (
    settlement_status IN (
        'pending',
        'settled',
        'failed'
    )
);

ALTER TABLE public.income_events
ADD COLUMN settled_at TIMESTAMPTZ;

ALTER TABLE public.income_events
ADD CONSTRAINT income_settlement_timestamp_check
CHECK (
    settlement_status <> 'settled'
    OR settled_at IS NOT NULL
);

-- Sandbox transfer protection

ALTER TABLE public.transfers
ADD COLUMN environment VARCHAR(10)
NOT NULL DEFAULT 'sandbox'
CHECK (environment = 'sandbox');

-- Wallet ledger accounts represent user liabilities

ALTER TABLE public.ledger_accounts
ADD CONSTRAINT wallet_ledger_liability_check
CHECK (
    wallet_id IS NULL
    OR account_type = 'liability'
);

-- Prevent modification or deletion of financial history

-- +goose StatementBegin
CREATE FUNCTION public.prevent_ledger_mutation()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION
        'Financial ledger records are immutable'
        USING ERRCODE = '23514';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER prevent_ledger_transaction_mutation
BEFORE UPDATE OR DELETE
ON public.ledger_transactions
FOR EACH ROW
EXECUTE FUNCTION public.prevent_ledger_mutation();

CREATE TRIGGER prevent_ledger_entry_mutation
BEFORE UPDATE OR DELETE
ON public.ledger_entries
FOR EACH ROW
EXECUTE FUNCTION public.prevent_ledger_mutation();

-- Validate balanced transactions at commit time

-- +goose StatementBegin
CREATE FUNCTION public.validate_ledger_balance()
RETURNS TRIGGER AS $$
DECLARE
    target_transaction UUID;
    total_debits NUMERIC;
    total_credits NUMERIC;
BEGIN
    IF TG_TABLE_NAME = 'ledger_transactions' THEN
        target_transaction := NEW.id;
    ELSE
        target_transaction := NEW.transaction_id;
    END IF;

    SELECT
        COALESCE(SUM(amount_kobo)
            FILTER (WHERE entry_type = 'debit'), 0),
        COALESCE(SUM(amount_kobo)
            FILTER (WHERE entry_type = 'credit'), 0)
    INTO total_debits, total_credits
    FROM public.ledger_entries
    WHERE transaction_id = target_transaction;

    IF total_debits = 0
       OR total_credits = 0
       OR total_debits <> total_credits THEN

        RAISE EXCEPTION
            'Ledger transaction must have balanced debit and credit entries'
            USING ERRCODE = '23514';
    END IF;

    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER validate_new_ledger_transaction
AFTER INSERT ON public.ledger_transactions
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION public.validate_ledger_balance();

CREATE CONSTRAINT TRIGGER validate_new_ledger_entry
AFTER INSERT ON public.ledger_entries
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION public.validate_ledger_balance();

-- Additional reconciliation indexes

CREATE INDEX idx_income_settlement_status
ON public.income_events(settlement_status);

CREATE INDEX idx_ledger_accounts_user
ON public.ledger_accounts(user_id);

CREATE INDEX idx_transfers_user_status
ON public.transfers(user_id, status);

-- +goose Down

DROP INDEX public.idx_transfers_user_status;
DROP INDEX public.idx_ledger_accounts_user;
DROP INDEX public.idx_income_settlement_status;

DROP TRIGGER validate_new_ledger_entry
ON public.ledger_entries;

DROP TRIGGER validate_new_ledger_transaction
ON public.ledger_transactions;

DROP FUNCTION public.validate_ledger_balance();

DROP TRIGGER prevent_ledger_entry_mutation
ON public.ledger_entries;

DROP TRIGGER prevent_ledger_transaction_mutation
ON public.ledger_transactions;

DROP FUNCTION public.prevent_ledger_mutation();

ALTER TABLE public.ledger_accounts
DROP CONSTRAINT wallet_ledger_liability_check;

ALTER TABLE public.transfers
DROP COLUMN environment;

ALTER TABLE public.income_events
DROP CONSTRAINT income_settlement_timestamp_check;

ALTER TABLE public.income_events
DROP COLUMN settled_at,
DROP COLUMN settlement_status;

ALTER TABLE public.income_events
DROP CONSTRAINT income_amount_reconciliation;

ALTER TABLE public.income_events
DROP COLUMN net_amount_kobo,
DROP COLUMN fee_kobo,
DROP COLUMN environment;

ALTER TABLE public.income_events
DROP CONSTRAINT income_events_collection_owner_fk;

ALTER TABLE public.collection_accounts
DROP CONSTRAINT collection_accounts_user_id_id_unique;

ALTER TABLE public.collection_accounts
DROP COLUMN environment;
