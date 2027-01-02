-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION public.beneficiary_details_fingerprint(
    p_user_id UUID,
    p_beneficiary_id UUID,
    p_provider TEXT,
    p_environment TEXT,
    p_bank_code TEXT,
    p_account_number TEXT,
    p_account_name TEXT
)
RETURNS BYTEA
LANGUAGE SQL
IMMUTABLE
STRICT
SET search_path = pg_catalog
AS $$
    SELECT sha256(
        convert_to(
            replace(
                replace(
                    replace(
                        replace(
                            replace(
                                to_json(ARRAY[
                                    'paysplit-beneficiary-evidence-v1',
                                    replace(p_user_id::text, '-', ''),
                                    replace(p_beneficiary_id::text, '-', ''),
                                    p_provider,
                                    p_environment,
                                    p_bank_code,
                                    p_account_number,
                                    p_account_name
                                ])::text,
                                '&', chr(92) || 'u0026'
                            ),
                            '<', chr(92) || 'u003c'
                        ),
                        '>', chr(92) || 'u003e'
                    ),
                    chr(8232), chr(92) || 'u2028'
                ),
                chr(8233), chr(92) || 'u2029'
            ),
            'UTF8'
        )
    );
$$;
-- +goose StatementEnd


-- +goose StatementBegin
CREATE FUNCTION public.require_transfer_authorization()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.verification_id IS NULL
        OR NEW.verification_attempt_order IS NULL
        OR NEW.destination_fingerprint IS NULL
        OR NEW.destination_bank_code IS NULL
        OR NEW.destination_account_number IS NULL
        OR NEW.destination_account_name IS NULL
        OR NEW.destination_recipient_code IS NULL
        OR NEW.authorized_at IS NULL
    THEN
        RAISE EXCEPTION
            'New transfers require complete authorization evidence'
            USING ERRCODE = '23514';
    END IF;

    IF NEW.status IS DISTINCT FROM 'pending'
        OR NEW.provider_reference IS NOT NULL
        OR NEW.failure_reason IS NOT NULL
    THEN
        RAISE EXCEPTION
            'New transfers must begin in pending state'
            USING ERRCODE = '23514';
    END IF;

    IF NEW.destination_fingerprint IS DISTINCT FROM
        public.beneficiary_details_fingerprint(
            NEW.user_id,
            NEW.beneficiary_id,
            NEW.provider,
            NEW.environment,
            NEW.destination_bank_code,
            NEW.destination_account_number,
            NEW.destination_account_name
        )
    THEN
        RAISE EXCEPTION
            'Transfer destination fingerprint mismatch'
            USING ERRCODE = '23514';
    END IF;

    IF NEW.authorized_at IS DISTINCT FROM statement_timestamp()
    THEN
        RAISE EXCEPTION
            'Invalid transfer authorization timestamp'
            USING ERRCODE = '23514';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER trg_require_transfer_authorization
BEFORE INSERT ON public.transfers
FOR EACH ROW
EXECUTE FUNCTION public.require_transfer_authorization();

-- +goose StatementBegin
CREATE FUNCTION public.prevent_transfer_deletion()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION
        'Financial transfer records cannot be deleted'
        USING ERRCODE = '23514';

    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER trg_prevent_transfer_deletion
BEFORE DELETE ON public.transfers
FOR EACH ROW
EXECUTE FUNCTION public.prevent_transfer_deletion();

CREATE TRIGGER trg_prevent_transfer_truncation
BEFORE TRUNCATE ON public.transfers
FOR EACH STATEMENT
EXECUTE FUNCTION public.prevent_transfer_deletion();

-- +goose Down

DROP TRIGGER trg_prevent_transfer_truncation
ON public.transfers;

DROP TRIGGER trg_prevent_transfer_deletion
ON public.transfers;

DROP FUNCTION public.prevent_transfer_deletion();

DROP TRIGGER trg_require_transfer_authorization
ON public.transfers;

DROP FUNCTION public.require_transfer_authorization();

DROP FUNCTION public.beneficiary_details_fingerprint(
    UUID, UUID, TEXT, TEXT, TEXT, TEXT, TEXT
);