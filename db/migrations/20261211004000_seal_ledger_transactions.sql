-- +goose Up

ALTER TABLE public.ledger_transactions
ADD COLUMN posting_xid TEXT NOT NULL DEFAULT 'legacy';

ALTER TABLE public.ledger_transactions
ALTER COLUMN posting_xid
SET DEFAULT (pg_current_xact_id()::TEXT);

-- +goose StatementBegin
CREATE FUNCTION public.stamp_ledger_posting_xid()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = pg_catalog
AS $$
BEGIN
    NEW.posting_xid := pg_current_xact_id()::TEXT;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER stamp_ledger_posting_xid
BEFORE INSERT ON public.ledger_transactions
FOR EACH ROW
EXECUTE FUNCTION public.stamp_ledger_posting_xid();

-- +goose StatementBegin
CREATE FUNCTION public.prevent_finalized_ledger_append()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = pg_catalog
AS $$
DECLARE
    original_xid TEXT;
BEGIN
    EXECUTE format(
        'SELECT posting_xid
         FROM %I.ledger_transactions
         WHERE id = $1',
        TG_TABLE_SCHEMA
    )
    INTO original_xid
    USING NEW.transaction_id;

    IF original_xid IS DISTINCT FROM
        pg_current_xact_id()::TEXT THEN

        RAISE EXCEPTION
            'Cannot append entries to a finalized ledger transaction'
            USING ERRCODE = '23514';

    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER prevent_finalized_ledger_append
BEFORE INSERT ON public.ledger_entries
FOR EACH ROW
EXECUTE FUNCTION public.prevent_finalized_ledger_append();

-- +goose Down

DROP TRIGGER prevent_finalized_ledger_append
ON public.ledger_entries;

DROP FUNCTION public.prevent_finalized_ledger_append();

DROP TRIGGER stamp_ledger_posting_xid
ON public.ledger_transactions;

DROP FUNCTION public.stamp_ledger_posting_xid();

ALTER TABLE public.ledger_transactions
DROP COLUMN posting_xid;
