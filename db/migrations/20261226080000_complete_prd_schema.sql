-- +goose Up

-- ============================================================
-- 1. Users: country, expected salary date, onboarding, closure
--    (FR-02, FR-03, FR-08, FR-25)
-- ============================================================
ALTER TABLE public.users
    ADD COLUMN country_code CHAR(2) NOT NULL DEFAULT 'NG'
        CHECK (country_code ~ '^[A-Z]{2}$'),
    ADD COLUMN expected_salary_day SMALLINT
        CHECK (expected_salary_day IS NULL OR expected_salary_day BETWEEN 1 AND 31),
    ADD COLUMN onboarding_completed_at TIMESTAMPTZ,
    ADD COLUMN closed_at TIMESTAMPTZ,
    ADD COLUMN closure_reason TEXT;

-- ============================================================
-- 2. Wallets: categories, optional target, description
--    (FR-09, FR-10)
-- ============================================================
ALTER TABLE public.wallets
    ADD COLUMN category VARCHAR(30) NOT NULL DEFAULT 'savings'
        CHECK (category IN (
            'savings', 'emergency', 'rent', 'bills',
            'education', 'travel', 'investment', 'other'
        )),
    ADD COLUMN target_amount_kobo BIGINT
        CHECK (target_amount_kobo IS NULL OR target_amount_kobo > 0),
    ADD COLUMN description TEXT;

-- ============================================================
-- 3. Beneficiaries: categories and optional narration/reference
--    (FR-12, FR-13)
-- ============================================================
ALTER TABLE public.beneficiaries
    ADD COLUMN category VARCHAR(30) NOT NULL DEFAULT 'other'
        CHECK (category IN (
            'family', 'personal', 'rent', 'utilities',
            'education', 'bills', 'other'
        )),
    ADD COLUMN narration VARCHAR(200);

-- ============================================================
-- 4. Split rules: lifecycle status & one rule per destination
--    (FR-14, FR-15, FR-16, FR-17)
-- ============================================================
ALTER TABLE public.split_rules
    ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN ('draft', 'active', 'paused', 'deleted')),
    ADD COLUMN paused_at TIMESTAMPTZ,
    ADD COLUMN deleted_at TIMESTAMPTZ;

UPDATE public.split_rules
SET status = CASE WHEN is_active THEN 'active' ELSE 'paused' END
WHERE status = 'active' AND is_active = FALSE;

CREATE UNIQUE INDEX idx_split_rules_one_wallet
ON public.split_rules (user_id, wallet_id)
WHERE wallet_id IS NOT NULL AND status <> 'deleted';

CREATE UNIQUE INDEX idx_split_rules_one_beneficiary
ON public.split_rules (user_id, beneficiary_id)
WHERE beneficiary_id IS NOT NULL AND status <> 'deleted';

-- ============================================================
-- 5. Split executions: expand statuses & per-rule item history
--    (FR-18, FR-19, FR-20, FR-31, FR-32)
-- ============================================================
ALTER TABLE public.split_executions
    DROP CONSTRAINT split_executions_status_check;

ALTER TABLE public.split_executions
    ADD CONSTRAINT split_executions_status_check
    CHECK (status IN (
        'pending', 'processing',
        'completed', 'successful',
        'partially_completed', 'partially_failed',
        'failed'
    ));

CREATE TABLE public.split_execution_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,
    split_execution_id UUID NOT NULL,
    split_rule_id UUID,

    rule_name VARCHAR(150) NOT NULL,
    destination_type VARCHAR(20) NOT NULL
        CHECK (destination_type IN ('wallet', 'beneficiary')),
    destination_id UUID NOT NULL,
    destination_name VARCHAR(150) NOT NULL,
    destination_category VARCHAR(30) NOT NULL DEFAULT 'other',

    allocation_type VARCHAR(20) NOT NULL
        CHECK (allocation_type IN ('fixed', 'percentage')),
    priority INTEGER NOT NULL CHECK (priority > 0),

    requested_amount_kobo BIGINT NOT NULL CHECK (requested_amount_kobo >= 0),
    actual_amount_kobo BIGINT NOT NULL DEFAULT 0 CHECK (actual_amount_kobo >= 0),
    available_before_kobo BIGINT NOT NULL CHECK (available_before_kobo >= 0),

    status VARCHAR(20) NOT NULL
        CHECK (status IN ('successful', 'pending', 'skipped', 'failed')),

    skip_reason TEXT,
    failure_reason TEXT,
    transfer_id UUID,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CHECK (actual_amount_kobo <= requested_amount_kobo),

    FOREIGN KEY (user_id, split_execution_id)
        REFERENCES public.split_executions(user_id, id)
        ON DELETE RESTRICT
);

CREATE INDEX idx_split_execution_items_exec
ON public.split_execution_items(split_execution_id, priority, created_at);

CREATE INDEX idx_split_execution_items_user_rule
ON public.split_execution_items(user_id, split_rule_id);

ALTER TABLE public.split_execution_items ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON public.split_execution_items FROM anon, authenticated;

-- ============================================================
-- 6. Transfers: payout lifecycle tracking & retry attempts
--    (FR-28)
-- ============================================================
ALTER TABLE public.transfers
    ADD COLUMN retry_count INTEGER NOT NULL DEFAULT 0
        CHECK (retry_count >= 0),
    ADD COLUMN last_requeried_at TIMESTAMPTZ,
    ADD COLUMN settled_at TIMESTAMPTZ,
    ADD COLUMN reversed_at TIMESTAMPTZ;

CREATE TABLE public.transfer_attempts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,
    transfer_id UUID NOT NULL
        REFERENCES public.transfers(id) ON DELETE RESTRICT,

    attempt_number INTEGER NOT NULL CHECK (attempt_number > 0),
    action VARCHAR(20) NOT NULL
        CHECK (action IN ('initiate', 'requery', 'retry', 'settle', 'release', 'reverse')),
    provider VARCHAR(50) NOT NULL,
    provider_reference VARCHAR(255),
    status VARCHAR(20) NOT NULL
        CHECK (status IN ('pending', 'processing', 'successful', 'failed', 'unknown', 'reversed')),
    reason TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (transfer_id, attempt_number)
);

CREATE INDEX idx_transfer_attempts_transfer
ON public.transfer_attempts(transfer_id, attempt_number);

ALTER TABLE public.transfer_attempts ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON public.transfer_attempts FROM anon, authenticated;

-- ============================================================
-- 7. Wallet return requests (FR-11 provider-conditional)
-- ============================================================
CREATE TABLE public.wallet_return_requests (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,
    wallet_id UUID NOT NULL,
    collection_account_id UUID,

    amount_kobo BIGINT NOT NULL CHECK (amount_kobo > 0),
    fee_kobo BIGINT NOT NULL DEFAULT 0 CHECK (fee_kobo >= 0),
    currency CHAR(3) NOT NULL DEFAULT 'NGN' CHECK (currency = 'NGN'),
    idempotency_key VARCHAR(255) NOT NULL UNIQUE,

    status VARCHAR(25) NOT NULL
        CHECK (status IN ('pending', 'successful', 'failed', 'unavailable')),
    failure_reason TEXT,
    ledger_transaction_id UUID
        REFERENCES public.ledger_transactions(id) ON DELETE RESTRICT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    FOREIGN KEY (user_id, wallet_id)
        REFERENCES public.wallets(user_id, id)
        ON DELETE RESTRICT
);

CREATE INDEX idx_wallet_return_requests_user
ON public.wallet_return_requests(user_id, created_at DESC);

ALTER TABLE public.wallet_return_requests ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON public.wallet_return_requests FROM anon, authenticated;

-- ============================================================
-- 8. Notification preferences (FR-24)
-- ============================================================
CREATE TABLE public.notification_preferences (
    user_id UUID PRIMARY KEY
        REFERENCES public.users(id) ON DELETE RESTRICT,

    email_salary_received BOOLEAN NOT NULL DEFAULT TRUE,
    email_split_summary BOOLEAN NOT NULL DEFAULT TRUE,
    email_disbursement_receipt BOOLEAN NOT NULL DEFAULT TRUE,
    email_transfer_failed BOOLEAN NOT NULL DEFAULT TRUE,
    email_monthly_summary BOOLEAN NOT NULL DEFAULT TRUE,
    email_upcoming_split BOOLEAN NOT NULL DEFAULT TRUE,
    email_security_alert BOOLEAN NOT NULL DEFAULT TRUE,

    in_app_split_updates BOOLEAN NOT NULL DEFAULT TRUE,
    in_app_transfer_updates BOOLEAN NOT NULL DEFAULT TRUE,
    in_app_insufficient_funds BOOLEAN NOT NULL DEFAULT TRUE,
    in_app_upcoming_split BOOLEAN NOT NULL DEFAULT TRUE,
    in_app_security_alert BOOLEAN NOT NULL DEFAULT TRUE,

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE public.notification_preferences ENABLE ROW LEVEL SECURITY;
REVOKE ALL ON public.notification_preferences FROM anon, authenticated;

-- ============================================================
-- 9. Admin users, sessions, password resets & test pay-ins
--    (FR-29, FR-30, FR-31, FR-32, FR-33)
-- ============================================================
CREATE TABLE public.admin_users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email VARCHAR(254) NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,

    first_name VARCHAR(100) NOT NULL,
    last_name VARCHAR(100) NOT NULL,
    phone_number VARCHAR(30),

    role VARCHAR(30) NOT NULL DEFAULT 'ops_admin'
        CHECK (role IN ('super_admin', 'ops_admin', 'viewer')),
    status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'suspended')),

    last_login_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE public.admin_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id UUID NOT NULL
        REFERENCES public.admin_users(id) ON DELETE RESTRICT,
    token_hash CHAR(64) NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    ip_address INET,
    user_agent TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_admin_sessions_admin
ON public.admin_sessions(admin_id, expires_at DESC);

CREATE TABLE public.admin_password_resets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id UUID NOT NULL
        REFERENCES public.admin_users(id) ON DELETE RESTRICT,
    code_hash CHAR(64) NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_admin_password_resets_admin
ON public.admin_password_resets(admin_id, expires_at DESC);

CREATE TABLE public.admin_test_payins (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id UUID NOT NULL
        REFERENCES public.admin_users(id) ON DELETE RESTRICT,
    user_id UUID NOT NULL
        REFERENCES public.users(id) ON DELETE RESTRICT,
    collection_account_id UUID NOT NULL,
    income_event_id UUID,

    amount_kobo BIGINT NOT NULL CHECK (amount_kobo > 0),
    currency CHAR(3) NOT NULL DEFAULT 'NGN' CHECK (currency = 'NGN'),
    provider VARCHAR(50) NOT NULL,
    provider_reference VARCHAR(255) NOT NULL UNIQUE,
    environment VARCHAR(10) NOT NULL DEFAULT 'sandbox'
        CHECK (environment = 'sandbox'),
    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'confirmed', 'failed')),
    notes TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    FOREIGN KEY (user_id, collection_account_id)
        REFERENCES public.collection_accounts(user_id, id)
        ON DELETE RESTRICT
);

CREATE INDEX idx_admin_test_payins_user
ON public.admin_test_payins(user_id, created_at DESC);

CREATE INDEX idx_admin_test_payins_admin
ON public.admin_test_payins(admin_id, created_at DESC);

ALTER TABLE public.admin_users ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.admin_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.admin_password_resets ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.admin_test_payins ENABLE ROW LEVEL SECURITY;

REVOKE ALL ON public.admin_users FROM anon, authenticated;
REVOKE ALL ON public.admin_sessions FROM anon, authenticated;
REVOKE ALL ON public.admin_password_resets FROM anon, authenticated;
REVOKE ALL ON public.admin_test_payins FROM anon, authenticated;

-- Extend audit_logs to track admin actors cleanly
ALTER TABLE public.audit_logs
    DROP CONSTRAINT audit_logs_actor_type_check;

ALTER TABLE public.audit_logs
    ADD CONSTRAINT audit_logs_actor_type_check
    CHECK (actor_type IN ('user', 'admin', 'system', 'provider'));

ALTER TABLE public.audit_logs
    ADD COLUMN admin_id UUID
        REFERENCES public.admin_users(id) ON DELETE RESTRICT;

CREATE INDEX idx_audit_logs_admin
ON public.audit_logs(admin_id, created_at DESC)
WHERE admin_id IS NOT NULL;

-- +goose Down

DROP INDEX IF EXISTS public.idx_audit_logs_admin;
ALTER TABLE public.audit_logs DROP COLUMN IF EXISTS admin_id;
ALTER TABLE public.audit_logs DROP CONSTRAINT IF EXISTS audit_logs_actor_type_check;
ALTER TABLE public.audit_logs
    ADD CONSTRAINT audit_logs_actor_type_check
    CHECK (actor_type IN ('user', 'system', 'provider'));

DROP TABLE IF EXISTS public.admin_test_payins;
DROP TABLE IF EXISTS public.admin_password_resets;
DROP TABLE IF EXISTS public.admin_sessions;
DROP TABLE IF EXISTS public.admin_users;
DROP TABLE IF EXISTS public.notification_preferences;
DROP TABLE IF EXISTS public.wallet_return_requests;
DROP TABLE IF EXISTS public.transfer_attempts;

ALTER TABLE public.transfers
    DROP COLUMN IF EXISTS reversed_at,
    DROP COLUMN IF EXISTS settled_at,
    DROP COLUMN IF EXISTS last_requeried_at,
    DROP COLUMN IF EXISTS retry_count;

DROP TABLE IF EXISTS public.split_execution_items;

ALTER TABLE public.split_executions
    DROP CONSTRAINT IF EXISTS split_executions_status_check;

ALTER TABLE public.split_executions
    ADD CONSTRAINT split_executions_status_check
    CHECK (status IN (
        'pending', 'processing',
        'completed', 'partially_failed', 'failed'
    ));

DROP INDEX IF EXISTS public.idx_split_rules_one_beneficiary;
DROP INDEX IF EXISTS public.idx_split_rules_one_wallet;

ALTER TABLE public.split_rules
    DROP COLUMN IF EXISTS deleted_at,
    DROP COLUMN IF EXISTS paused_at,
    DROP COLUMN IF EXISTS status;

ALTER TABLE public.beneficiaries
    DROP COLUMN IF EXISTS narration,
    DROP COLUMN IF EXISTS category;

ALTER TABLE public.wallets
    DROP COLUMN IF EXISTS description,
    DROP COLUMN IF EXISTS target_amount_kobo,
    DROP COLUMN IF EXISTS category;

ALTER TABLE public.users
    DROP COLUMN IF EXISTS closure_reason,
    DROP COLUMN IF EXISTS closed_at,
    DROP COLUMN IF EXISTS onboarding_completed_at,
    DROP COLUMN IF EXISTS expected_salary_day,
    DROP COLUMN IF EXISTS country_code;
