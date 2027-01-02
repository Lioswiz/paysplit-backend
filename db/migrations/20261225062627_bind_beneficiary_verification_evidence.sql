-- +goose Up

ALTER TABLE public.beneficiary_verifications
ADD COLUMN details_fingerprint BYTEA;

ALTER TABLE public.beneficiary_verifications
ADD CONSTRAINT chk_beneficiary_evidence_fingerprint
CHECK (
    details_fingerprint IS NULL
    OR (
        octet_length(details_fingerprint) = 32
        AND status = 'verified'
        AND name_matched IS TRUE
        AND verified_at IS NOT NULL
    )
);

-- +goose Down

-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE public.beneficiary_verifications
        IN ACCESS EXCLUSIVE MODE;

    IF EXISTS (
        SELECT 1
        FROM public.beneficiary_verifications
        WHERE details_fingerprint IS NOT NULL
    ) THEN
        RAISE EXCEPTION
            'Cannot remove stored beneficiary verification evidence';
    END IF;
END;
$$;
-- +goose StatementEnd

ALTER TABLE public.beneficiary_verifications
DROP CONSTRAINT chk_beneficiary_evidence_fingerprint;

ALTER TABLE public.beneficiary_verifications
DROP COLUMN details_fingerprint;
