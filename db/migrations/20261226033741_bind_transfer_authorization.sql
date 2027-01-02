-- +goose Up

ALTER TABLE public.beneficiary_verifications
ADD CONSTRAINT uq_verification_transfer_evidence
UNIQUE (
    user_id,
    beneficiary_id,
    id,
    provider,
    environment,
    attempt_order,
    details_fingerprint,
    bank_code
);

ALTER TABLE public.transfers
    ADD COLUMN verification_id UUID,
    ADD COLUMN verification_attempt_order BIGINT,
    ADD COLUMN destination_fingerprint BYTEA,
    ADD COLUMN destination_bank_code VARCHAR(20),
    ADD COLUMN destination_account_number VARCHAR(10),
    ADD COLUMN destination_account_name VARCHAR(150),
    ADD COLUMN destination_recipient_code VARCHAR(255),
    ADD COLUMN authorized_at TIMESTAMPTZ;

ALTER TABLE public.transfers
ADD CONSTRAINT chk_transfer_authorization
CHECK (
    (
        verification_id IS NULL
        AND verification_attempt_order IS NULL
        AND destination_fingerprint IS NULL
        AND destination_bank_code IS NULL
        AND destination_account_number IS NULL
        AND destination_account_name IS NULL
        AND destination_recipient_code IS NULL
        AND authorized_at IS NULL
    )
    OR
    (
        verification_id IS NOT NULL
        AND verification_attempt_order IS NOT NULL
        AND verification_attempt_order > 0
        AND destination_fingerprint IS NOT NULL
        AND octet_length(destination_fingerprint) = 32
        AND destination_bank_code IS NOT NULL
        AND destination_bank_code ~ '^[0-9]{6}$'
        AND destination_account_number IS NOT NULL
        AND destination_account_number ~ '^[0-9]{10}$'
        AND destination_account_name IS NOT NULL
        AND btrim(destination_account_name) <> ''
        AND destination_recipient_code IS NOT NULL
        AND btrim(destination_recipient_code) <> ''
        AND authorized_at IS NOT NULL
        AND isfinite(authorized_at)
        AND provider = 'squad'
        AND environment = 'sandbox'
    )
);

ALTER TABLE public.transfers
ADD CONSTRAINT fk_transfer_verification_evidence
FOREIGN KEY (
    user_id,
    beneficiary_id,
    verification_id,
    provider,
    environment,
    verification_attempt_order,
    destination_fingerprint,
    destination_bank_code
)
REFERENCES public.beneficiary_verifications (
    user_id,
    beneficiary_id,
    id,
    provider,
    environment,
    attempt_order,
    details_fingerprint,
    bank_code
)
ON DELETE RESTRICT
ON UPDATE RESTRICT;

CREATE INDEX idx_transfers_verification_id
ON public.transfers (verification_id)
WHERE verification_id IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION public.protect_transfer_authorization()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF ROW(
        NEW.id,
        NEW.user_id,
        NEW.split_execution_id,
        NEW.beneficiary_id,
        NEW.amount_kobo,
        NEW.currency,
        NEW.reference,
        NEW.provider,
        NEW.environment,
        NEW.verification_id,
        NEW.verification_attempt_order,
        NEW.destination_fingerprint,
        NEW.destination_bank_code,
        NEW.destination_account_number,
        NEW.destination_account_name,
        NEW.destination_recipient_code,
        NEW.authorized_at,
        NEW.created_at
    ) IS DISTINCT FROM ROW(
        OLD.id,
        OLD.user_id,
        OLD.split_execution_id,
        OLD.beneficiary_id,
        OLD.amount_kobo,
        OLD.currency,
        OLD.reference,
        OLD.provider,
        OLD.environment,
        OLD.verification_id,
        OLD.verification_attempt_order,
        OLD.destination_fingerprint,
        OLD.destination_bank_code,
        OLD.destination_account_number,
        OLD.destination_account_name,
        OLD.destination_recipient_code,
        OLD.authorized_at,
        OLD.created_at
    ) THEN
        RAISE EXCEPTION
            'Transfer authorization and financial identity are immutable'
            USING ERRCODE = '23514';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER trg_protect_transfer_authorization
BEFORE UPDATE ON public.transfers
FOR EACH ROW
EXECUTE FUNCTION public.protect_transfer_authorization();

-- +goose Down

-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE public.transfers IN ACCESS EXCLUSIVE MODE;

    IF EXISTS (
        SELECT 1
        FROM public.transfers
        WHERE verification_id IS NOT NULL
    ) THEN
        RAISE EXCEPTION
            'Cannot remove recorded transfer authorization evidence';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP TRIGGER trg_protect_transfer_authorization
ON public.transfers;

DROP FUNCTION public.protect_transfer_authorization();

DROP INDEX public.idx_transfers_verification_id;

ALTER TABLE public.transfers
DROP CONSTRAINT fk_transfer_verification_evidence;

ALTER TABLE public.transfers
DROP CONSTRAINT chk_transfer_authorization;

ALTER TABLE public.transfers
    DROP COLUMN verification_id,
    DROP COLUMN verification_attempt_order,
    DROP COLUMN destination_fingerprint,
    DROP COLUMN destination_bank_code,
    DROP COLUMN destination_account_number,
    DROP COLUMN destination_account_name,
    DROP COLUMN destination_recipient_code,
    DROP COLUMN authorized_at;

ALTER TABLE public.beneficiary_verifications
DROP CONSTRAINT uq_verification_transfer_evidence;
