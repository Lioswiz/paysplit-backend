-- +goose Up

CREATE SEQUENCE public.beneficiary_verification_attempt_seq
    AS BIGINT
    START WITH 1
    INCREMENT BY 1
    CACHE 1
    NO CYCLE;

ALTER TABLE public.beneficiary_verifications
ADD COLUMN attempt_order BIGINT;

ALTER SEQUENCE public.beneficiary_verification_attempt_seq
OWNED BY public.beneficiary_verifications.attempt_order;

ALTER TABLE public.beneficiary_verifications
ALTER COLUMN attempt_order
SET DEFAULT nextval(
    'public.beneficiary_verification_attempt_seq'::regclass
);

ALTER TABLE public.beneficiary_verifications
ADD CONSTRAINT chk_verification_attempt_order
CHECK (
    attempt_order IS NULL OR attempt_order > 0
);

CREATE UNIQUE INDEX uq_verification_attempt_order
ON public.beneficiary_verifications (attempt_order)
WHERE attempt_order IS NOT NULL;

CREATE INDEX idx_verification_latest_attempt
ON public.beneficiary_verifications (
    user_id,
    beneficiary_id,
    provider,
    environment,
    attempt_order DESC
)
WHERE attempt_order IS NOT NULL;

REVOKE ALL ON SEQUENCE
public.beneficiary_verification_attempt_seq
FROM PUBLIC, anon, authenticated;

-- +goose Down

-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE public.beneficiary_verifications
    IN ACCESS EXCLUSIVE MODE;

    IF EXISTS (
        SELECT 1
        FROM public.beneficiary_verifications
        WHERE attempt_order IS NOT NULL
    ) THEN
        RAISE EXCEPTION
            'Cannot remove recorded verification attempt ordering';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP INDEX public.idx_verification_latest_attempt;

DROP INDEX public.uq_verification_attempt_order;

ALTER TABLE public.beneficiary_verifications
DROP CONSTRAINT chk_verification_attempt_order;

ALTER TABLE public.beneficiary_verifications
DROP COLUMN attempt_order;