package db

import (
	"context"
	"net/netip"

	"github.com/jackc/pgx/v5/pgtype"
)

// Extended models matching migration 20261226080000_complete_prd_schema.sql.
// Existing generated structs remain untouched for full backwards compatibility.

type UserExtended struct {
	ID                    pgtype.UUID        `json:"id"`
	FirstName             pgtype.Text        `json:"first_name"`
	LastName              pgtype.Text        `json:"last_name"`
	PhoneNumber           pgtype.Text        `json:"phone_number"`
	CountryCode           string             `json:"country_code"`
	ExpectedSalaryDay     pgtype.Int2        `json:"expected_salary_day"`
	OnboardingCompletedAt pgtype.Timestamptz `json:"onboarding_completed_at"`
	ClosedAt              pgtype.Timestamptz `json:"closed_at"`
	ClosureReason         pgtype.Text        `json:"closure_reason"`
	KycStatus             string             `json:"kyc_status"`
	KycTier               int16              `json:"kyc_tier"`
	AccountStatus         string             `json:"account_status"`
	CreatedAt             pgtype.Timestamptz `json:"created_at"`
	UpdatedAt             pgtype.Timestamptz `json:"updated_at"`
}

type WalletExtended struct {
	ID               pgtype.UUID        `json:"id"`
	UserID           pgtype.UUID        `json:"user_id"`
	Name             string             `json:"name"`
	WalletType       string             `json:"wallet_type"`
	Category         string             `json:"category"`
	TargetAmountKobo pgtype.Int8        `json:"target_amount_kobo"`
	Description      pgtype.Text        `json:"description"`
	Currency         string             `json:"currency"`
	Status           string             `json:"status"`
	CreatedAt        pgtype.Timestamptz `json:"created_at"`
	UpdatedAt        pgtype.Timestamptz `json:"updated_at"`
}

type BeneficiaryExtended struct {
	ID            pgtype.UUID        `json:"id"`
	UserID        pgtype.UUID        `json:"user_id"`
	Name          string             `json:"name"`
	Category      string             `json:"category"`
	BankName      string             `json:"bank_name"`
	BankCode      string             `json:"bank_code"`
	AccountName   string             `json:"account_name"`
	AccountNumber string             `json:"account_number"`
	Narration     pgtype.Text        `json:"narration"`
	Provider      pgtype.Text        `json:"provider"`
	RecipientCode pgtype.Text        `json:"recipient_code"`
	IsVerified    bool               `json:"is_verified"`
	Status        string             `json:"status"`
	CreatedAt     pgtype.Timestamptz `json:"created_at"`
	UpdatedAt     pgtype.Timestamptz `json:"updated_at"`
}

type SplitRuleExtended struct {
	ID              pgtype.UUID        `json:"id"`
	UserID          pgtype.UUID        `json:"user_id"`
	Name            string             `json:"name"`
	DestinationType string             `json:"destination_type"`
	WalletID        pgtype.UUID        `json:"wallet_id"`
	BeneficiaryID   pgtype.UUID        `json:"beneficiary_id"`
	AllocationType  string             `json:"allocation_type"`
	FixedAmountKobo pgtype.Int8        `json:"fixed_amount_kobo"`
	PercentageBps   pgtype.Int4        `json:"percentage_bps"`
	Priority        int32              `json:"priority"`
	IsActive        bool               `json:"is_active"`
	Status          string             `json:"status"`
	PausedAt        pgtype.Timestamptz `json:"paused_at"`
	DeletedAt       pgtype.Timestamptz `json:"deleted_at"`
	CreatedAt       pgtype.Timestamptz `json:"created_at"`
	UpdatedAt       pgtype.Timestamptz `json:"updated_at"`
}

type SplitExecutionItem struct {
	ID                  pgtype.UUID        `json:"id"`
	UserID              pgtype.UUID        `json:"user_id"`
	SplitExecutionID    pgtype.UUID        `json:"split_execution_id"`
	SplitRuleID         pgtype.UUID        `json:"split_rule_id"`
	RuleName            string             `json:"rule_name"`
	DestinationType     string             `json:"destination_type"`
	DestinationID       pgtype.UUID        `json:"destination_id"`
	DestinationName     string             `json:"destination_name"`
	DestinationCategory string             `json:"destination_category"`
	AllocationType      string             `json:"allocation_type"`
	Priority            int32              `json:"priority"`
	RequestedAmountKobo int64              `json:"requested_amount_kobo"`
	ActualAmountKobo    int64              `json:"actual_amount_kobo"`
	AvailableBeforeKobo int64              `json:"available_before_kobo"`
	Status              string             `json:"status"`
	SkipReason          pgtype.Text        `json:"skip_reason"`
	FailureReason       pgtype.Text        `json:"failure_reason"`
	TransferID          pgtype.UUID        `json:"transfer_id"`
	CreatedAt           pgtype.Timestamptz `json:"created_at"`
	UpdatedAt           pgtype.Timestamptz `json:"updated_at"`
}

type RuleExecutionHistoryRow struct {
	Item               SplitExecutionItem `json:"item"`
	IncomeEventID      pgtype.UUID        `json:"income_event_id"`
	TriggerType        string             `json:"trigger_type"`
	ExecutionStatus    string             `json:"execution_status"`
	ExecutionCreatedAt pgtype.Timestamptz `json:"execution_created_at"`
}

type TransferAttempt struct {
	ID                pgtype.UUID        `json:"id"`
	UserID            pgtype.UUID        `json:"user_id"`
	TransferID        pgtype.UUID        `json:"transfer_id"`
	AttemptNumber     int32              `json:"attempt_number"`
	Action            string             `json:"action"`
	Provider          string             `json:"provider"`
	ProviderReference pgtype.Text        `json:"provider_reference"`
	Status            string             `json:"status"`
	Reason            pgtype.Text        `json:"reason"`
	CreatedAt         pgtype.Timestamptz `json:"created_at"`
}

type WalletReturnRequest struct {
	ID                  pgtype.UUID        `json:"id"`
	UserID              pgtype.UUID        `json:"user_id"`
	WalletID            pgtype.UUID        `json:"wallet_id"`
	CollectionAccountID pgtype.UUID        `json:"collection_account_id"`
	AmountKobo          int64              `json:"amount_kobo"`
	FeeKobo             int64              `json:"fee_kobo"`
	Currency            string             `json:"currency"`
	IdempotencyKey      string             `json:"idempotency_key"`
	Status              string             `json:"status"`
	FailureReason       pgtype.Text        `json:"failure_reason"`
	LedgerTransactionID pgtype.UUID        `json:"ledger_transaction_id"`
	CreatedAt           pgtype.Timestamptz `json:"created_at"`
	UpdatedAt           pgtype.Timestamptz `json:"updated_at"`
}

type NotificationPreference struct {
	UserID                   pgtype.UUID        `json:"user_id"`
	EmailSalaryReceived      bool               `json:"email_salary_received"`
	EmailSplitSummary        bool               `json:"email_split_summary"`
	EmailDisbursementReceipt bool               `json:"email_disbursement_receipt"`
	EmailTransferFailed      bool               `json:"email_transfer_failed"`
	EmailMonthlySummary      bool               `json:"email_monthly_summary"`
	EmailUpcomingSplit       bool               `json:"email_upcoming_split"`
	EmailSecurityAlert       bool               `json:"email_security_alert"`
	InAppSplitUpdates        bool               `json:"in_app_split_updates"`
	InAppTransferUpdates     bool               `json:"in_app_transfer_updates"`
	InAppInsufficientFunds   bool               `json:"in_app_insufficient_funds"`
	InAppUpcomingSplit       bool               `json:"in_app_upcoming_split"`
	InAppSecurityAlert       bool               `json:"in_app_security_alert"`
	UpdatedAt                pgtype.Timestamptz `json:"updated_at"`
}

type AdminUser struct {
	ID           pgtype.UUID        `json:"id"`
	Email        string             `json:"email"`
	PasswordHash string             `json:"-"`
	FirstName    string             `json:"first_name"`
	LastName     string             `json:"last_name"`
	PhoneNumber  pgtype.Text        `json:"phone_number"`
	Role         string             `json:"role"`
	Status       string             `json:"status"`
	LastLoginAt  pgtype.Timestamptz `json:"last_login_at"`
	CreatedAt    pgtype.Timestamptz `json:"created_at"`
	UpdatedAt    pgtype.Timestamptz `json:"updated_at"`
}

type AdminSessionInfo struct {
	SessionID   pgtype.UUID        `json:"session_id"`
	AdminID     pgtype.UUID        `json:"admin_id"`
	ExpiresAt   pgtype.Timestamptz `json:"expires_at"`
	Email       string             `json:"email"`
	FirstName   string             `json:"first_name"`
	LastName    string             `json:"last_name"`
	PhoneNumber pgtype.Text        `json:"phone_number"`
	Role        string             `json:"role"`
	Status      string             `json:"status"`
}

type AdminTestPayin struct {
	ID                  pgtype.UUID        `json:"id"`
	AdminID             pgtype.UUID        `json:"admin_id"`
	UserID              pgtype.UUID        `json:"user_id"`
	CollectionAccountID pgtype.UUID        `json:"collection_account_id"`
	IncomeEventID       pgtype.UUID        `json:"income_event_id"`
	AmountKobo          int64              `json:"amount_kobo"`
	Currency            string             `json:"currency"`
	Provider            string             `json:"provider"`
	ProviderReference   string             `json:"provider_reference"`
	Environment         string             `json:"environment"`
	Status              string             `json:"status"`
	Notes               pgtype.Text        `json:"notes"`
	CreatedAt           pgtype.Timestamptz `json:"created_at"`
	UpdatedAt           pgtype.Timestamptz `json:"updated_at"`
}

type AdminPlatformOverviewRow struct {
	TotalUsers               int64 `json:"total_users"`
	VerifiedUsers            int64 `json:"verified_users"`
	UnverifiedUsers          int64 `json:"unverified_users"`
	TotalConfirmedSalaryKobo int64 `json:"total_confirmed_salary_kobo"`
}

type AdminUserListRow struct {
	User                    UserExtended `json:"user"`
	CollectionAccountID     pgtype.UUID  `json:"collection_account_id"`
	CollectionAccountStatus pgtype.Text  `json:"collection_account_status"`
	CollectionBankName      pgtype.Text  `json:"collection_bank_name"`
	CollectionAccountNumber pgtype.Text  `json:"collection_account_number"`
	CollectionAccountName   pgtype.Text  `json:"collection_account_name"`
}

type AdminSalaryTxRow struct {
	IncomeEvent              IncomeEvent `json:"income_event"`
	UserFirstName            pgtype.Text `json:"user_first_name"`
	UserLastName             pgtype.Text `json:"user_last_name"`
	UserKycStatus            string      `json:"user_kyc_status"`
	SplitExecutionID         pgtype.UUID `json:"split_execution_id"`
	SplitExecutionStatus     pgtype.Text `json:"split_execution_status"`
	SplitAllocatedAmountKobo pgtype.Int8 `json:"split_allocated_amount_kobo"`
}

type CentralTransactionRow struct {
	ID                pgtype.UUID        `json:"id"`
	Reference         string             `json:"reference"`
	TransactionType   string             `json:"transaction_type"`
	Description       string             `json:"description"`
	Status            string             `json:"status"`
	AmountKobo        int64              `json:"amount_kobo"`
	Currency          string             `json:"currency"`
	Source            string             `json:"source"`
	Destination       string             `json:"destination"`
	DestinationID     string             `json:"destination_id"`
	OccurredAt        pgtype.Timestamptz `json:"occurred_at"`
	ProviderReference pgtype.Text        `json:"provider_reference"`
	FailureReason     pgtype.Text        `json:"failure_reason"`
}

type SplitExecutionSummaryRow struct {
	Execution              SplitExecution `json:"execution"`
	GrossSalaryKobo        int64          `json:"gross_salary_kobo"`
	SalaryFeeKobo          int64          `json:"salary_fee_kobo"`
	NetSalaryKobo          int64          `json:"net_salary_kobo"`
	IncomeReference        string         `json:"income_reference"`
	WalletAllocatedKobo    int64          `json:"wallet_allocated_kobo"`
	BeneficiarySettledKobo int64          `json:"beneficiary_settled_kobo"`
	BeneficiaryPendingKobo int64          `json:"beneficiary_pending_kobo"`
}

type WalletBalanceSummaryRow struct {
	Wallet       WalletExtended `json:"wallet"`
	TotalCredits int64          `json:"total_credits"`
	TotalDebits  int64          `json:"total_debits"`
	BalanceKobo  int64          `json:"balance_kobo"`
}

type WalletTotalsRow struct {
	TotalAllocatedKobo int64 `json:"total_allocated_kobo"`
	TotalReturnedKobo  int64 `json:"total_returned_kobo"`
}

type AuditLogExtended struct {
	ID           pgtype.UUID        `json:"id"`
	UserID       pgtype.UUID        `json:"user_id"`
	AdminID      pgtype.UUID        `json:"admin_id"`
	ActorType    string             `json:"actor_type"`
	Action       string             `json:"action"`
	ResourceType pgtype.Text        `json:"resource_type"`
	ResourceID   pgtype.Text        `json:"resource_id"`
	Metadata     []byte             `json:"metadata"`
	IpAddress    *netip.Addr        `json:"ip_address"`
	CreatedAt    pgtype.Timestamptz `json:"created_at"`
}

// ---------- Users Extended ----------

const userExtendedCols = `id, first_name, last_name, phone_number, country_code, expected_salary_day, onboarding_completed_at, closed_at, closure_reason, kyc_status, kyc_tier, account_status, created_at, updated_at`

func scanUserExtended(row interface{ Scan(...any) error }) (UserExtended, error) {
	var u UserExtended
	err := row.Scan(
		&u.ID, &u.FirstName, &u.LastName, &u.PhoneNumber,
		&u.CountryCode, &u.ExpectedSalaryDay, &u.OnboardingCompletedAt,
		&u.ClosedAt, &u.ClosureReason, &u.KycStatus, &u.KycTier,
		&u.AccountStatus, &u.CreatedAt, &u.UpdatedAt,
	)
	return u, err
}

func (q *Queries) GetUserExtended(ctx context.Context, id pgtype.UUID) (UserExtended, error) {
	row := q.db.QueryRow(ctx, `SELECT `+userExtendedCols+` FROM public.users WHERE id = $1`, id)
	return scanUserExtended(row)
}

func (q *Queries) UpdateUserCountryAndPhone(ctx context.Context, id pgtype.UUID, countryCode string, phone string) (UserExtended, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.users
		SET country_code = $2, phone_number = $3, updated_at = NOW()
		WHERE id = $1
		RETURNING `+userExtendedCols, id, countryCode, phone)
	return scanUserExtended(row)
}

func (q *Queries) UpdateUserExpectedSalaryDay(ctx context.Context, id pgtype.UUID, day int16) (UserExtended, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.users
		SET expected_salary_day = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING `+userExtendedCols, id, day)
	return scanUserExtended(row)
}

func (q *Queries) CompleteUserOnboarding(ctx context.Context, id pgtype.UUID) (UserExtended, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.users
		SET onboarding_completed_at = COALESCE(onboarding_completed_at, NOW()), updated_at = NOW()
		WHERE id = $1
		RETURNING `+userExtendedCols, id)
	return scanUserExtended(row)
}

func (q *Queries) CloseUserAccount(ctx context.Context, id pgtype.UUID, reason pgtype.Text) (UserExtended, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.users
		SET account_status = 'closed', closed_at = COALESCE(closed_at, NOW()), closure_reason = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING `+userExtendedCols, id, reason)
	return scanUserExtended(row)
}

// ---------- Wallets Extended ----------

const walletExtendedCols = `id, user_id, name, wallet_type, category, target_amount_kobo, description, currency, status, created_at, updated_at`

func scanWalletExtended(row interface{ Scan(...any) error }) (WalletExtended, error) {
	var w WalletExtended
	err := row.Scan(
		&w.ID, &w.UserID, &w.Name, &w.WalletType, &w.Category,
		&w.TargetAmountKobo, &w.Description, &w.Currency, &w.Status,
		&w.CreatedAt, &w.UpdatedAt,
	)
	return w, err
}

func (q *Queries) CreateSavingsWalletDetailed(ctx context.Context, userID pgtype.UUID, name, category string, target pgtype.Int8, desc pgtype.Text) (WalletExtended, error) {
	row := q.db.QueryRow(ctx, `
		INSERT INTO public.wallets (user_id, name, wallet_type, category, target_amount_kobo, description)
		VALUES ($1, $2, 'savings', $3, $4, $5)
		RETURNING `+walletExtendedCols, userID, name, category, target, desc)
	return scanWalletExtended(row)
}

func (q *Queries) GetWalletExtended(ctx context.Context, id, userID pgtype.UUID) (WalletExtended, error) {
	row := q.db.QueryRow(ctx, `
		SELECT `+walletExtendedCols+`
		FROM public.wallets WHERE id = $1 AND user_id = $2`, id, userID)
	return scanWalletExtended(row)
}

func (q *Queries) UpdateSavingsWalletDetails(ctx context.Context, id, userID pgtype.UUID, name, category string, target pgtype.Int8, desc pgtype.Text) (WalletExtended, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.wallets
		SET name = $3, category = $4, target_amount_kobo = $5, description = $6, updated_at = NOW()
		WHERE id = $1 AND user_id = $2 AND wallet_type = 'savings' AND status = 'active'
		RETURNING `+walletExtendedCols, id, userID, name, category, target, desc)
	return scanWalletExtended(row)
}

func (q *Queries) ListUserWalletBalances(ctx context.Context, userID pgtype.UUID) ([]WalletBalanceSummaryRow, error) {
	rows, err := q.db.Query(ctx, `
		SELECT
			w.id, w.user_id, w.name, w.wallet_type, w.category,
			w.target_amount_kobo, w.description, w.currency, w.status,
			w.created_at, w.updated_at,
			COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'credit'), 0)::bigint,
			COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'debit'), 0)::bigint,
			COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'credit'), 0)::bigint -
			COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'debit'), 0)::bigint
		FROM public.wallets w
		LEFT JOIN public.ledger_accounts la ON la.wallet_id = w.id AND la.user_id = w.user_id
		LEFT JOIN public.ledger_entries le ON le.account_id = la.id
		WHERE w.user_id = $1 AND w.status <> 'archived'
		GROUP BY w.id
		ORDER BY w.wallet_type, w.created_at, w.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]WalletBalanceSummaryRow, 0)
	for rows.Next() {
		var r WalletBalanceSummaryRow
		if err := rows.Scan(
			&r.Wallet.ID, &r.Wallet.UserID, &r.Wallet.Name, &r.Wallet.WalletType,
			&r.Wallet.Category, &r.Wallet.TargetAmountKobo, &r.Wallet.Description,
			&r.Wallet.Currency, &r.Wallet.Status, &r.Wallet.CreatedAt, &r.Wallet.UpdatedAt,
			&r.TotalCredits, &r.TotalDebits, &r.BalanceKobo,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (q *Queries) GetUserWalletTotals(ctx context.Context, userID, walletID pgtype.UUID) (WalletTotalsRow, error) {
	var r WalletTotalsRow
	err := q.db.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'credit'), 0)::bigint,
			COALESCE(SUM(le.amount_kobo) FILTER (WHERE le.entry_type = 'debit'), 0)::bigint
		FROM public.ledger_accounts la
		JOIN public.ledger_entries le ON le.account_id = la.id
		WHERE la.user_id = $1 AND la.wallet_id = $2`, userID, walletID).Scan(&r.TotalAllocatedKobo, &r.TotalReturnedKobo)
	return r, err
}

// ---------- Beneficiaries Extended ----------

const beneficiaryExtendedCols = `id, user_id, name, category, bank_name, bank_code, account_name, account_number, narration, provider, recipient_code, is_verified, status, created_at, updated_at`

func scanBeneficiaryExtended(row interface{ Scan(...any) error }) (BeneficiaryExtended, error) {
	var b BeneficiaryExtended
	err := row.Scan(
		&b.ID, &b.UserID, &b.Name, &b.Category, &b.BankName, &b.BankCode,
		&b.AccountName, &b.AccountNumber, &b.Narration, &b.Provider,
		&b.RecipientCode, &b.IsVerified, &b.Status, &b.CreatedAt, &b.UpdatedAt,
	)
	return b, err
}

func (q *Queries) CreateBeneficiaryDetailed(ctx context.Context, userID pgtype.UUID, name, category, bankName, bankCode, accountName, accountNumber string, narration pgtype.Text) (BeneficiaryExtended, error) {
	row := q.db.QueryRow(ctx, `
		INSERT INTO public.beneficiaries (user_id, name, category, bank_name, bank_code, account_name, account_number, narration)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING `+beneficiaryExtendedCols, userID, name, category, bankName, bankCode, accountName, accountNumber, narration)
	return scanBeneficiaryExtended(row)
}

func (q *Queries) GetBeneficiaryExtended(ctx context.Context, id, userID pgtype.UUID) (BeneficiaryExtended, error) {
	row := q.db.QueryRow(ctx, `
		SELECT `+beneficiaryExtendedCols+`
		FROM public.beneficiaries WHERE id = $1 AND user_id = $2`, id, userID)
	return scanBeneficiaryExtended(row)
}

func (q *Queries) ListBeneficiariesExtended(ctx context.Context, userID pgtype.UUID) ([]BeneficiaryExtended, error) {
	rows, err := q.db.Query(ctx, `
		SELECT `+beneficiaryExtendedCols+`
		FROM public.beneficiaries WHERE user_id = $1 AND status <> 'archived'
		ORDER BY created_at DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]BeneficiaryExtended, 0)
	for rows.Next() {
		b, err := scanBeneficiaryExtended(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (q *Queries) UpdateBeneficiaryDetails(ctx context.Context, id, userID pgtype.UUID, name, category string, narration pgtype.Text, bankName, bankCode, accountName, accountNumber string) (BeneficiaryExtended, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.beneficiaries
		SET name = $3, category = $4, narration = $5,
		    bank_name = $6, bank_code = $7, account_name = $8, account_number = $9,
		    is_verified = CASE
		        WHEN bank_code IS DISTINCT FROM $7 OR account_number IS DISTINCT FROM $9 OR account_name IS DISTINCT FROM $8
		        THEN FALSE
		        ELSE is_verified
		    END,
		    updated_at = NOW()
		WHERE id = $1 AND user_id = $2 AND status = 'active'
		RETURNING `+beneficiaryExtendedCols,
		id, userID, name, category, narration, bankName, bankCode, accountName, accountNumber)
	return scanBeneficiaryExtended(row)
}

// ---------- Split Rules Extended ----------

const splitRuleExtendedCols = `id, user_id, name, destination_type, wallet_id, beneficiary_id, allocation_type, fixed_amount_kobo, percentage_bps, priority, is_active, status, paused_at, deleted_at, created_at, updated_at`

func scanSplitRuleExtended(row interface{ Scan(...any) error }) (SplitRuleExtended, error) {
	var r SplitRuleExtended
	err := row.Scan(
		&r.ID, &r.UserID, &r.Name, &r.DestinationType, &r.WalletID, &r.BeneficiaryID,
		&r.AllocationType, &r.FixedAmountKobo, &r.PercentageBps, &r.Priority,
		&r.IsActive, &r.Status, &r.PausedAt, &r.DeletedAt, &r.CreatedAt, &r.UpdatedAt,
	)
	return r, err
}

func (q *Queries) CreateSplitRuleWithStatus(ctx context.Context, userID pgtype.UUID, name, destType string, walletID, beneficiaryID pgtype.UUID, allocType string, fixed pgtype.Int8, pct pgtype.Int4, priority int32, status string) (SplitRuleExtended, error) {
	isActive := status == "active"
	row := q.db.QueryRow(ctx, `
		INSERT INTO public.split_rules (user_id, name, destination_type, wallet_id, beneficiary_id, allocation_type, fixed_amount_kobo, percentage_bps, priority, is_active, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING `+splitRuleExtendedCols,
		userID, name, destType, walletID, beneficiaryID, allocType, fixed, pct, priority, isActive, status)
	return scanSplitRuleExtended(row)
}

func (q *Queries) GetSplitRuleExtended(ctx context.Context, id, userID pgtype.UUID) (SplitRuleExtended, error) {
	row := q.db.QueryRow(ctx, `
		SELECT `+splitRuleExtendedCols+`
		FROM public.split_rules WHERE id = $1 AND user_id = $2`, id, userID)
	return scanSplitRuleExtended(row)
}

func (q *Queries) ListUserSplitRulesByStatus(ctx context.Context, userID pgtype.UUID, status pgtype.Text) ([]SplitRuleExtended, error) {
	rows, err := q.db.Query(ctx, `
		SELECT `+splitRuleExtendedCols+`
		FROM public.split_rules
		WHERE user_id = $1
		AND (
			($2::text IS NULL AND status <> 'deleted')
			OR $2::text = 'all'
			OR status = $2::text
		)
		ORDER BY priority, created_at, id`, userID, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SplitRuleExtended, 0)
	for rows.Next() {
		r, err := scanSplitRuleExtended(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (q *Queries) SetSplitRuleStatus(ctx context.Context, id, userID pgtype.UUID, status string) (SplitRuleExtended, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.split_rules
		SET status = $3::text,
		    is_active = ($3::text = 'active'),
		    paused_at = CASE WHEN $3::text = 'paused' THEN NOW() ELSE NULL END,
		    deleted_at = CASE WHEN $3::text = 'deleted' THEN NOW() ELSE deleted_at END,
		    updated_at = NOW()
		WHERE id = $1 AND user_id = $2 AND status <> 'deleted'
		RETURNING `+splitRuleExtendedCols, id, userID, status)
	return scanSplitRuleExtended(row)
}

func (q *Queries) GetUserWalletLinkedRule(ctx context.Context, userID, walletID pgtype.UUID) (SplitRuleExtended, error) {
	row := q.db.QueryRow(ctx, `
		SELECT `+splitRuleExtendedCols+`
		FROM public.split_rules WHERE user_id = $1 AND wallet_id = $2 AND status <> 'deleted' LIMIT 1`, userID, walletID)
	return scanSplitRuleExtended(row)
}

func (q *Queries) GetUserBeneficiaryLinkedRule(ctx context.Context, userID, beneficiaryID pgtype.UUID) (SplitRuleExtended, error) {
	row := q.db.QueryRow(ctx, `
		SELECT `+splitRuleExtendedCols+`
		FROM public.split_rules WHERE user_id = $1 AND beneficiary_id = $2 AND status <> 'deleted' LIMIT 1`, userID, beneficiaryID)
	return scanSplitRuleExtended(row)
}

// ---------- Split Execution Items ----------

const splitExecItemCols = `id, user_id, split_execution_id, split_rule_id, rule_name, destination_type, destination_id, destination_name, destination_category, allocation_type, priority, requested_amount_kobo, actual_amount_kobo, available_before_kobo, status, skip_reason, failure_reason, transfer_id, created_at, updated_at`

func scanSplitExecutionItem(row interface{ Scan(...any) error }) (SplitExecutionItem, error) {
	var i SplitExecutionItem
	err := row.Scan(
		&i.ID, &i.UserID, &i.SplitExecutionID, &i.SplitRuleID, &i.RuleName,
		&i.DestinationType, &i.DestinationID, &i.DestinationName, &i.DestinationCategory,
		&i.AllocationType, &i.Priority, &i.RequestedAmountKobo, &i.ActualAmountKobo,
		&i.AvailableBeforeKobo, &i.Status, &i.SkipReason, &i.FailureReason,
		&i.TransferID, &i.CreatedAt, &i.UpdatedAt,
	)
	return i, err
}

func (q *Queries) CreateSplitExecutionItem(ctx context.Context, i SplitExecutionItem) (SplitExecutionItem, error) {
	row := q.db.QueryRow(ctx, `
		INSERT INTO public.split_execution_items (
			user_id, split_execution_id, split_rule_id, rule_name,
			destination_type, destination_id, destination_name, destination_category,
			allocation_type, priority, requested_amount_kobo, actual_amount_kobo,
			available_before_kobo, status, skip_reason, failure_reason, transfer_id
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
		RETURNING `+splitExecItemCols,
		i.UserID, i.SplitExecutionID, i.SplitRuleID, i.RuleName,
		i.DestinationType, i.DestinationID, i.DestinationName, i.DestinationCategory,
		i.AllocationType, i.Priority, i.RequestedAmountKobo, i.ActualAmountKobo,
		i.AvailableBeforeKobo, i.Status, i.SkipReason, i.FailureReason, i.TransferID)
	return scanSplitExecutionItem(row)
}

func (q *Queries) ListSplitExecutionItems(ctx context.Context, userID, executionID pgtype.UUID) ([]SplitExecutionItem, error) {
	rows, err := q.db.Query(ctx, `
		SELECT `+splitExecItemCols+`
		FROM public.split_execution_items
		WHERE user_id = $1 AND split_execution_id = $2
		ORDER BY priority, created_at, id`, userID, executionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SplitExecutionItem, 0)
	for rows.Next() {
		item, err := scanSplitExecutionItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (q *Queries) ListRuleExecutionHistory(ctx context.Context, userID, ruleID pgtype.UUID, limit, offset int32) ([]RuleExecutionHistoryRow, error) {
	rows, err := q.db.Query(ctx, `
		SELECT
			i.id, i.user_id, i.split_execution_id, i.split_rule_id, i.rule_name,
			i.destination_type, i.destination_id, i.destination_name, i.destination_category,
			i.allocation_type, i.priority, i.requested_amount_kobo, i.actual_amount_kobo,
			i.available_before_kobo, i.status, i.skip_reason, i.failure_reason,
			i.transfer_id, i.created_at, i.updated_at,
			se.income_event_id, se.trigger_type, se.status, se.created_at
		FROM public.split_execution_items i
		JOIN public.split_executions se ON se.id = i.split_execution_id AND se.user_id = i.user_id
		WHERE i.user_id = $1 AND i.split_rule_id = $2
		ORDER BY i.created_at DESC, i.id DESC
		LIMIT $3 OFFSET $4`, userID, ruleID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]RuleExecutionHistoryRow, 0)
	for rows.Next() {
		var r RuleExecutionHistoryRow
		if err := rows.Scan(
			&r.Item.ID, &r.Item.UserID, &r.Item.SplitExecutionID, &r.Item.SplitRuleID, &r.Item.RuleName,
			&r.Item.DestinationType, &r.Item.DestinationID, &r.Item.DestinationName, &r.Item.DestinationCategory,
			&r.Item.AllocationType, &r.Item.Priority, &r.Item.RequestedAmountKobo, &r.Item.ActualAmountKobo,
			&r.Item.AvailableBeforeKobo, &r.Item.Status, &r.Item.SkipReason, &r.Item.FailureReason,
			&r.Item.TransferID, &r.Item.CreatedAt, &r.Item.UpdatedAt,
			&r.IncomeEventID, &r.TriggerType, &r.ExecutionStatus, &r.ExecutionCreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (q *Queries) UpdateSplitExecutionItemStatusByTransfer(ctx context.Context, userID, transferID pgtype.UUID, status string, actual int64, failureReason pgtype.Text) error {
	_, err := q.db.Exec(ctx, `
		UPDATE public.split_execution_items
		SET status = $3, actual_amount_kobo = $4, failure_reason = $5, updated_at = NOW()
		WHERE user_id = $1 AND transfer_id = $2`, userID, transferID, status, actual, failureReason)
	return err
}

func (q *Queries) FinalizeSplitExecutionStatus(ctx context.Context, id, userID pgtype.UUID, status string) (SplitExecution, error) {
	var se SplitExecution
	err := q.db.QueryRow(ctx, `
		UPDATE public.split_executions
		SET status = $3,
		    completed_at = CASE
		        WHEN $3 IN ('completed','successful','partially_completed','partially_failed','failed')
		        THEN COALESCE(completed_at, NOW())
		        ELSE completed_at
		    END
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, pay_cycle_id, income_event_id, idempotency_key, trigger_type, total_amount_kobo, allocated_amount_kobo, status, created_at, completed_at`,
		id, userID, status).Scan(
		&se.ID, &se.UserID, &se.PayCycleID, &se.IncomeEventID, &se.IdempotencyKey,
		&se.TriggerType, &se.TotalAmountKobo, &se.AllocatedAmountKobo, &se.Status,
		&se.CreatedAt, &se.CompletedAt)
	return se, err
}

func (q *Queries) UpdatePayCycleStatus(ctx context.Context, id, userID pgtype.UUID, status string) error {
	_, err := q.db.Exec(ctx, `
		UPDATE public.pay_cycles
		SET status = $3,
		    executed_at = CASE WHEN $3 = 'completed' THEN COALESCE(executed_at, NOW()) ELSE executed_at END,
		    updated_at = NOW()
		WHERE id = $1 AND user_id = $2`, id, userID, status)
	return err
}

// ---------- Transfers & Attempts ----------

const transferCols = `id, user_id, split_execution_id, beneficiary_id, amount_kobo, currency, reference, provider, provider_reference, status, failure_reason, created_at, updated_at, environment, verification_id, verification_attempt_order, destination_fingerprint, destination_bank_code, destination_account_number, destination_account_name, destination_recipient_code, authorized_at`

func scanTransfer(row interface{ Scan(...any) error }) (Transfer, error) {
	var t Transfer
	err := row.Scan(
		&t.ID, &t.UserID, &t.SplitExecutionID, &t.BeneficiaryID,
		&t.AmountKobo, &t.Currency, &t.Reference, &t.Provider,
		&t.ProviderReference, &t.Status, &t.FailureReason, &t.CreatedAt,
		&t.UpdatedAt, &t.Environment, &t.VerificationID, &t.VerificationAttemptOrder,
		&t.DestinationFingerprint, &t.DestinationBankCode, &t.DestinationAccountNumber,
		&t.DestinationAccountName, &t.DestinationRecipientCode, &t.AuthorizedAt,
	)
	return t, err
}

func (q *Queries) LockUserTransfer(ctx context.Context, id, userID pgtype.UUID) (Transfer, error) {
	row := q.db.QueryRow(ctx, `SELECT `+transferCols+` FROM public.transfers WHERE id = $1 AND user_id = $2 FOR UPDATE`, id, userID)
	return scanTransfer(row)
}

func (q *Queries) GetUserTransfer(ctx context.Context, id, userID pgtype.UUID) (Transfer, error) {
	row := q.db.QueryRow(ctx, `SELECT `+transferCols+` FROM public.transfers WHERE id = $1 AND user_id = $2`, id, userID)
	return scanTransfer(row)
}

func (q *Queries) ListBeneficiaryTransfers(ctx context.Context, userID, beneficiaryID pgtype.UUID, limit, offset int32) ([]Transfer, error) {
	rows, err := q.db.Query(ctx, `
		SELECT `+transferCols+`
		FROM public.transfers WHERE user_id = $1 AND beneficiary_id = $2
		ORDER BY created_at DESC, id DESC LIMIT $3 OFFSET $4`, userID, beneficiaryID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Transfer, 0)
	for rows.Next() {
		t, err := scanTransfer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (q *Queries) ListTransfersNeedingReconciliation(ctx context.Context, limit int32) ([]Transfer, error) {
	rows, err := q.db.Query(ctx, `
		SELECT `+transferCols+`
		FROM public.transfers
		WHERE status IN ('pending','processing','unknown') AND environment = 'sandbox'
		ORDER BY updated_at ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Transfer, 0)
	for rows.Next() {
		t, err := scanTransfer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (q *Queries) MarkTransferProcessing(ctx context.Context, id, userID pgtype.UUID, providerRef pgtype.Text) (Transfer, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.transfers
		SET status = 'processing', provider_reference = COALESCE($3, provider_reference), retry_count = retry_count + 1, updated_at = NOW()
		WHERE id = $1 AND user_id = $2 AND status IN ('pending','unknown')
		RETURNING `+transferCols, id, userID, providerRef)
	return scanTransfer(row)
}

func (q *Queries) MarkTransferSettled(ctx context.Context, id, userID pgtype.UUID, providerRef pgtype.Text) (Transfer, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.transfers
		SET status = 'successful', provider_reference = COALESCE($3, provider_reference), failure_reason = NULL, settled_at = COALESCE(settled_at, NOW()), updated_at = NOW()
		WHERE id = $1 AND user_id = $2 AND status IN ('pending','processing','unknown')
		RETURNING `+transferCols, id, userID, providerRef)
	return scanTransfer(row)
}

func (q *Queries) MarkTransferFailed(ctx context.Context, id, userID pgtype.UUID, providerRef pgtype.Text, reason pgtype.Text) (Transfer, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.transfers
		SET status = 'failed', provider_reference = COALESCE($3, provider_reference), failure_reason = $4, updated_at = NOW()
		WHERE id = $1 AND user_id = $2 AND status IN ('pending','processing','unknown')
		RETURNING `+transferCols, id, userID, providerRef, reason)
	return scanTransfer(row)
}

func (q *Queries) MarkTransferUnknown(ctx context.Context, id, userID pgtype.UUID, providerRef pgtype.Text, reason pgtype.Text) (Transfer, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.transfers
		SET status = 'unknown', provider_reference = COALESCE($3, provider_reference), failure_reason = $4, last_requeried_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND user_id = $2 AND status IN ('pending','processing','unknown')
		RETURNING `+transferCols, id, userID, providerRef, reason)
	return scanTransfer(row)
}

func (q *Queries) MarkTransferReversed(ctx context.Context, id, userID pgtype.UUID, reason pgtype.Text) (Transfer, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.transfers
		SET status = 'reversed', failure_reason = $3, reversed_at = COALESCE(reversed_at, NOW()), updated_at = NOW()
		WHERE id = $1 AND user_id = $2 AND status = 'successful'
		RETURNING `+transferCols, id, userID, reason)
	return scanTransfer(row)
}

func (q *Queries) RecordTransferAttempt(ctx context.Context, userID, transferID pgtype.UUID, action, provider string, providerRef pgtype.Text, status string, reason pgtype.Text) (TransferAttempt, error) {
	var a TransferAttempt
	err := q.db.QueryRow(ctx, `
		INSERT INTO public.transfer_attempts (user_id, transfer_id, attempt_number, action, provider, provider_reference, status, reason)
		SELECT $1, $2, COALESCE(MAX(ta.attempt_number), 0) + 1, $3, $4, $5, $6, $7
		FROM public.transfer_attempts ta WHERE ta.transfer_id = $2
		RETURNING id, user_id, transfer_id, attempt_number, action, provider, provider_reference, status, reason, created_at`,
		userID, transferID, action, provider, providerRef, status, reason).Scan(
		&a.ID, &a.UserID, &a.TransferID, &a.AttemptNumber, &a.Action,
		&a.Provider, &a.ProviderReference, &a.Status, &a.Reason, &a.CreatedAt)
	return a, err
}

func (q *Queries) ListTransferAttempts(ctx context.Context, userID, transferID pgtype.UUID) ([]TransferAttempt, error) {
	rows, err := q.db.Query(ctx, `
		SELECT id, user_id, transfer_id, attempt_number, action, provider, provider_reference, status, reason, created_at
		FROM public.transfer_attempts
		WHERE user_id = $1 AND transfer_id = $2
		ORDER BY attempt_number ASC`, userID, transferID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]TransferAttempt, 0)
	for rows.Next() {
		var a TransferAttempt
		if err := rows.Scan(
			&a.ID, &a.UserID, &a.TransferID, &a.AttemptNumber, &a.Action,
			&a.Provider, &a.ProviderReference, &a.Status, &a.Reason, &a.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ---------- Wallet Returns ----------

func (q *Queries) CreateWalletReturnRequest(ctx context.Context, r WalletReturnRequest) (WalletReturnRequest, error) {
	var out WalletReturnRequest
	err := q.db.QueryRow(ctx, `
		INSERT INTO public.wallet_return_requests (
			user_id, wallet_id, collection_account_id, amount_kobo, fee_kobo,
			idempotency_key, status, failure_reason, ledger_transaction_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id, user_id, wallet_id, collection_account_id, amount_kobo, fee_kobo, currency, idempotency_key, status, failure_reason, ledger_transaction_id, created_at, updated_at`,
		r.UserID, r.WalletID, r.CollectionAccountID, r.AmountKobo, r.FeeKobo,
		r.IdempotencyKey, r.Status, r.FailureReason, r.LedgerTransactionID).Scan(
		&out.ID, &out.UserID, &out.WalletID, &out.CollectionAccountID, &out.AmountKobo,
		&out.FeeKobo, &out.Currency, &out.IdempotencyKey, &out.Status,
		&out.FailureReason, &out.LedgerTransactionID, &out.CreatedAt, &out.UpdatedAt)
	return out, err
}

func (q *Queries) ListWalletReturnRequests(ctx context.Context, userID, walletID pgtype.UUID, limit, offset int32) ([]WalletReturnRequest, error) {
	rows, err := q.db.Query(ctx, `
		SELECT id, user_id, wallet_id, collection_account_id, amount_kobo, fee_kobo, currency, idempotency_key, status, failure_reason, ledger_transaction_id, created_at, updated_at
		FROM public.wallet_return_requests
		WHERE user_id = $1 AND wallet_id = $2
		ORDER BY created_at DESC, id DESC LIMIT $3 OFFSET $4`, userID, walletID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]WalletReturnRequest, 0)
	for rows.Next() {
		var r WalletReturnRequest
		if err := rows.Scan(
			&r.ID, &r.UserID, &r.WalletID, &r.CollectionAccountID, &r.AmountKobo,
			&r.FeeKobo, &r.Currency, &r.IdempotencyKey, &r.Status,
			&r.FailureReason, &r.LedgerTransactionID, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------- Notifications & Preferences ----------

func (q *Queries) CreateNotification(ctx context.Context, userID pgtype.UUID, eventType, title, message, eventRef, emailStatus string) (Notification, error) {
	var n Notification
	err := q.db.QueryRow(ctx, `
		INSERT INTO public.notifications (user_id, event_type, title, message, event_reference, email_status)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (user_id, event_type, event_reference) DO NOTHING
		RETURNING id, user_id, event_type, title, message, event_reference, is_read, email_status, email_attempts, next_attempt_at, email_sent_at, read_at, created_at`,
		userID, eventType, title, message, eventRef, emailStatus).Scan(
		&n.ID, &n.UserID, &n.EventType, &n.Title, &n.Message, &n.EventReference,
		&n.IsRead, &n.EmailStatus, &n.EmailAttempts, &n.NextAttemptAt,
		&n.EmailSentAt, &n.ReadAt, &n.CreatedAt)
	return n, err
}

func (q *Queries) ListUserNotifications(ctx context.Context, userID pgtype.UUID, unreadOnly pgtype.Bool, limit, offset int32) ([]Notification, error) {
	rows, err := q.db.Query(ctx, `
		SELECT id, user_id, event_type, title, message, event_reference, is_read, email_status, email_attempts, next_attempt_at, email_sent_at, read_at, created_at
		FROM public.notifications
		WHERE user_id = $1
		AND ($2::boolean IS NULL OR ($2::boolean = TRUE AND is_read = FALSE) OR $2::boolean = FALSE)
		ORDER BY created_at DESC, id DESC LIMIT $3 OFFSET $4`, userID, unreadOnly, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Notification, 0)
	for rows.Next() {
		var n Notification
		if err := rows.Scan(
			&n.ID, &n.UserID, &n.EventType, &n.Title, &n.Message, &n.EventReference,
			&n.IsRead, &n.EmailStatus, &n.EmailAttempts, &n.NextAttemptAt,
			&n.EmailSentAt, &n.ReadAt, &n.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (q *Queries) CountUnreadNotifications(ctx context.Context, userID pgtype.UUID) (int64, error) {
	var c int64
	err := q.db.QueryRow(ctx, `SELECT COUNT(*)::bigint FROM public.notifications WHERE user_id = $1 AND is_read = FALSE`, userID).Scan(&c)
	return c, err
}

func (q *Queries) MarkNotificationRead(ctx context.Context, id, userID pgtype.UUID) (Notification, error) {
	var n Notification
	err := q.db.QueryRow(ctx, `
		UPDATE public.notifications
		SET is_read = TRUE, read_at = COALESCE(read_at, NOW())
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, event_type, title, message, event_reference, is_read, email_status, email_attempts, next_attempt_at, email_sent_at, read_at, created_at`,
		id, userID).Scan(
		&n.ID, &n.UserID, &n.EventType, &n.Title, &n.Message, &n.EventReference,
		&n.IsRead, &n.EmailStatus, &n.EmailAttempts, &n.NextAttemptAt,
		&n.EmailSentAt, &n.ReadAt, &n.CreatedAt)
	return n, err
}

func (q *Queries) MarkAllNotificationsRead(ctx context.Context, userID pgtype.UUID) error {
	_, err := q.db.Exec(ctx, `
		UPDATE public.notifications SET is_read = TRUE, read_at = COALESCE(read_at, NOW())
		WHERE user_id = $1 AND is_read = FALSE`, userID)
	return err
}

func (q *Queries) UpdateNotificationEmailStatus(ctx context.Context, id pgtype.UUID, status string, incAttempts int32, nextAttempt pgtype.Timestamptz) error {
	_, err := q.db.Exec(ctx, `
		UPDATE public.notifications
		SET email_status = $2,
		    email_attempts = email_attempts + $3,
		    email_sent_at = CASE WHEN $2 = 'sent' THEN NOW() ELSE email_sent_at END,
		    next_attempt_at = COALESCE($4, next_attempt_at)
		WHERE id = $1`, id, status, incAttempts, nextAttempt)
	return err
}

func (q *Queries) GetNotificationPreferences(ctx context.Context, userID pgtype.UUID) (NotificationPreference, error) {
	var p NotificationPreference
	err := q.db.QueryRow(ctx, `
		SELECT user_id, email_salary_received, email_split_summary, email_disbursement_receipt,
		       email_transfer_failed, email_monthly_summary, email_upcoming_split, email_security_alert,
		       in_app_split_updates, in_app_transfer_updates, in_app_insufficient_funds,
		       in_app_upcoming_split, in_app_security_alert, updated_at
		FROM public.notification_preferences WHERE user_id = $1`, userID).Scan(
		&p.UserID, &p.EmailSalaryReceived, &p.EmailSplitSummary, &p.EmailDisbursementReceipt,
		&p.EmailTransferFailed, &p.EmailMonthlySummary, &p.EmailUpcomingSplit, &p.EmailSecurityAlert,
		&p.InAppSplitUpdates, &p.InAppTransferUpdates, &p.InAppInsufficientFunds,
		&p.InAppUpcomingSplit, &p.InAppSecurityAlert, &p.UpdatedAt)
	return p, err
}

func (q *Queries) UpsertNotificationPreferences(ctx context.Context, p NotificationPreference) (NotificationPreference, error) {
	var out NotificationPreference
	err := q.db.QueryRow(ctx, `
		INSERT INTO public.notification_preferences (
			user_id, email_salary_received, email_split_summary, email_disbursement_receipt,
			email_transfer_failed, email_monthly_summary, email_upcoming_split, email_security_alert,
			in_app_split_updates, in_app_transfer_updates, in_app_insufficient_funds,
			in_app_upcoming_split, in_app_security_alert, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			email_salary_received = EXCLUDED.email_salary_received,
			email_split_summary = EXCLUDED.email_split_summary,
			email_disbursement_receipt = EXCLUDED.email_disbursement_receipt,
			email_transfer_failed = EXCLUDED.email_transfer_failed,
			email_monthly_summary = EXCLUDED.email_monthly_summary,
			email_upcoming_split = EXCLUDED.email_upcoming_split,
			email_security_alert = EXCLUDED.email_security_alert,
			in_app_split_updates = EXCLUDED.in_app_split_updates,
			in_app_transfer_updates = EXCLUDED.in_app_transfer_updates,
			in_app_insufficient_funds = EXCLUDED.in_app_insufficient_funds,
			in_app_upcoming_split = EXCLUDED.in_app_upcoming_split,
			in_app_security_alert = EXCLUDED.in_app_security_alert,
			updated_at = NOW()
		RETURNING user_id, email_salary_received, email_split_summary, email_disbursement_receipt,
		          email_transfer_failed, email_monthly_summary, email_upcoming_split, email_security_alert,
		          in_app_split_updates, in_app_transfer_updates, in_app_insufficient_funds,
		          in_app_upcoming_split, in_app_security_alert, updated_at`,
		p.UserID, p.EmailSalaryReceived, p.EmailSplitSummary, p.EmailDisbursementReceipt,
		p.EmailTransferFailed, p.EmailMonthlySummary, p.EmailUpcomingSplit, p.EmailSecurityAlert,
		p.InAppSplitUpdates, p.InAppTransferUpdates, p.InAppInsufficientFunds,
		p.InAppUpcomingSplit, p.InAppSecurityAlert).Scan(
		&out.UserID, &out.EmailSalaryReceived, &out.EmailSplitSummary, &out.EmailDisbursementReceipt,
		&out.EmailTransferFailed, &out.EmailMonthlySummary, &out.EmailUpcomingSplit, &out.EmailSecurityAlert,
		&out.InAppSplitUpdates, &out.InAppTransferUpdates, &out.InAppInsufficientFunds,
		&out.InAppUpcomingSplit, &out.InAppSecurityAlert, &out.UpdatedAt)
	return out, err
}

// ---------- Audit Logs ----------

func (q *Queries) CreateAuditLog(ctx context.Context, userID, adminID pgtype.UUID, actorType, action string, resourceType, resourceID pgtype.Text, metadata []byte, ip *netip.Addr) error {
	if len(metadata) == 0 {
		metadata = []byte(`{}`)
	}
	_, err := q.db.Exec(ctx, `
		INSERT INTO public.audit_logs (user_id, admin_id, actor_type, action, resource_type, resource_id, metadata, ip_address)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		userID, adminID, actorType, action, resourceType, resourceID, metadata, ip)
	return err
}

func (q *Queries) ListAdminAuditLogs(ctx context.Context, userID, adminID pgtype.UUID, actorType pgtype.Text, limit, offset int32) ([]AuditLogExtended, error) {
	rows, err := q.db.Query(ctx, `
		SELECT id, user_id, admin_id, actor_type, action, resource_type, resource_id, metadata, ip_address, created_at
		FROM public.audit_logs
		WHERE ($1::uuid IS NULL OR user_id = $1::uuid)
		AND ($2::uuid IS NULL OR admin_id = $2::uuid)
		AND ($3::text IS NULL OR actor_type = $3::text)
		ORDER BY created_at DESC, id DESC LIMIT $4 OFFSET $5`, userID, adminID, actorType, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AuditLogExtended, 0)
	for rows.Next() {
		var l AuditLogExtended
		if err := rows.Scan(
			&l.ID, &l.UserID, &l.AdminID, &l.ActorType, &l.Action,
			&l.ResourceType, &l.ResourceID, &l.Metadata, &l.IpAddress, &l.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ---------- Reporting (Dashboard, Executions, History, Statements) ----------

func (q *Queries) ListUserSplitExecutions(ctx context.Context, userID pgtype.UUID, limit, offset int32) ([]SplitExecutionSummaryRow, error) {
	rows, err := q.db.Query(ctx, `
		SELECT
			se.id, se.user_id, se.pay_cycle_id, se.income_event_id, se.idempotency_key,
			se.trigger_type, se.total_amount_kobo, se.allocated_amount_kobo, se.status,
			se.created_at, se.completed_at,
			ie.amount_kobo, ie.fee_kobo, ie.net_amount_kobo, ie.provider_reference,
			COALESCE((SELECT SUM(i.actual_amount_kobo) FROM public.split_execution_items i WHERE i.split_execution_id = se.id AND i.destination_type = 'wallet' AND i.status = 'successful'), 0)::bigint,
			COALESCE((SELECT SUM(i.actual_amount_kobo) FROM public.split_execution_items i WHERE i.split_execution_id = se.id AND i.destination_type = 'beneficiary' AND i.status = 'successful'), 0)::bigint,
			COALESCE((SELECT SUM(i.requested_amount_kobo) FROM public.split_execution_items i WHERE i.split_execution_id = se.id AND i.destination_type = 'beneficiary' AND i.status = 'pending'), 0)::bigint
		FROM public.split_executions se
		JOIN public.income_events ie ON ie.id = se.income_event_id AND ie.user_id = se.user_id
		WHERE se.user_id = $1
		ORDER BY se.created_at DESC, se.id DESC LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SplitExecutionSummaryRow, 0)
	for rows.Next() {
		var r SplitExecutionSummaryRow
		if err := rows.Scan(
			&r.Execution.ID, &r.Execution.UserID, &r.Execution.PayCycleID, &r.Execution.IncomeEventID,
			&r.Execution.IdempotencyKey, &r.Execution.TriggerType, &r.Execution.TotalAmountKobo,
			&r.Execution.AllocatedAmountKobo, &r.Execution.Status, &r.Execution.CreatedAt,
			&r.Execution.CompletedAt, &r.GrossSalaryKobo, &r.SalaryFeeKobo, &r.NetSalaryKobo,
			&r.IncomeReference, &r.WalletAllocatedKobo, &r.BeneficiarySettledKobo, &r.BeneficiaryPendingKobo,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (q *Queries) GetUserSplitExecution(ctx context.Context, userID, id pgtype.UUID) (SplitExecution, error) {
	var se SplitExecution
	err := q.db.QueryRow(ctx, `
		SELECT id, user_id, pay_cycle_id, income_event_id, idempotency_key, trigger_type, total_amount_kobo, allocated_amount_kobo, status, created_at, completed_at
		FROM public.split_executions WHERE user_id = $1 AND id = $2`, userID, id).Scan(
		&se.ID, &se.UserID, &se.PayCycleID, &se.IncomeEventID, &se.IdempotencyKey,
		&se.TriggerType, &se.TotalAmountKobo, &se.AllocatedAmountKobo, &se.Status,
		&se.CreatedAt, &se.CompletedAt)
	return se, err
}

func (q *Queries) GetUserConfirmedSalarySummary(ctx context.Context, userID pgtype.UUID, dateFrom, dateTo pgtype.Timestamptz) (int64, int64, error) {
	var total, count int64
	err := q.db.QueryRow(ctx, `
		SELECT COALESCE(SUM(net_amount_kobo), 0)::bigint, COUNT(*)::bigint
		FROM public.income_events
		WHERE user_id = $1 AND status = 'confirmed' AND settlement_status = 'settled'
		AND ($2::timestamptz IS NULL OR settled_at >= $2::timestamptz)
		AND ($3::timestamptz IS NULL OR settled_at <= $3::timestamptz)`,
		userID, dateFrom, dateTo).Scan(&total, &count)
	return total, count, err
}

func (q *Queries) ListUserUnallocatedSettledIncome(ctx context.Context, userID pgtype.UUID) ([]IncomeEvent, error) {
	rows, err := q.db.Query(ctx, `
		SELECT ie.id, ie.user_id, ie.collection_account_id, ie.provider, ie.provider_reference,
		       ie.amount_kobo, ie.currency, ie.status, ie.received_at, ie.created_at,
		       ie.environment, ie.fee_kobo, ie.net_amount_kobo, ie.settlement_status, ie.settled_at
		FROM public.income_events ie
		LEFT JOIN public.split_executions se ON se.income_event_id = ie.id AND se.user_id = ie.user_id
		WHERE ie.user_id = $1
		AND ie.environment = 'sandbox' AND ie.currency = 'NGN'
		AND ie.status = 'confirmed' AND ie.settlement_status = 'settled'
		AND ie.settled_at IS NOT NULL AND ie.net_amount_kobo > 0
		AND se.id IS NULL
		ORDER BY ie.settled_at ASC, ie.created_at ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]IncomeEvent, 0)
	for rows.Next() {
		var i IncomeEvent
		if err := rows.Scan(
			&i.ID, &i.UserID, &i.CollectionAccountID, &i.Provider, &i.ProviderReference,
			&i.AmountKobo, &i.Currency, &i.Status, &i.ReceivedAt, &i.CreatedAt,
			&i.Environment, &i.FeeKobo, &i.NetAmountKobo, &i.SettlementStatus, &i.SettledAt,
		); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

type CentralTxFilter struct {
	TxType        pgtype.Text
	Status        pgtype.Text
	DestinationID pgtype.Text
	DateFrom      pgtype.Timestamptz
	DateTo        pgtype.Timestamptz
	Search        pgtype.Text
	Limit         int32
	Offset        int32
}

func (q *Queries) ListUserCentralTransactions(ctx context.Context, userID pgtype.UUID, f CentralTxFilter) ([]CentralTransactionRow, error) {
	rows, err := q.db.Query(ctx, `
		SELECT tx.id, tx.reference, tx.transaction_type, tx.description, tx.status,
		       tx.amount_kobo, tx.currency, tx.source, tx.destination, tx.destination_id,
		       tx.occurred_at, tx.provider_reference, tx.failure_reason
		FROM (
			SELECT
				ie.id, ie.provider_reference AS reference, 'salary_receipt'::text AS transaction_type,
				('Salary received (' || ie.provider || ')')::text AS description,
				CASE
					WHEN ie.status = 'confirmed' AND ie.settlement_status = 'settled' THEN 'successful'
					WHEN ie.status = 'failed' OR ie.settlement_status = 'failed' THEN 'failed'
					ELSE 'pending'
				END::text AS status,
				ie.net_amount_kobo AS amount_kobo, ie.currency::text AS currency,
				ie.provider::text AS source, 'Collection Account'::text AS destination,
				ie.collection_account_id::text AS destination_id,
				COALESCE(ie.settled_at, ie.received_at, ie.created_at) AS occurred_at,
				ie.provider_reference::text AS provider_reference, NULL::text AS failure_reason
			FROM public.income_events ie WHERE ie.user_id = $1
			UNION ALL
			SELECT
				sei.id, ('split-item:' || sei.id::text)::text AS reference, 'wallet_allocation'::text AS transaction_type,
				('Allocation to ' || sei.destination_name)::text AS description, sei.status::text AS status,
				CASE WHEN sei.actual_amount_kobo > 0 THEN sei.actual_amount_kobo ELSE sei.requested_amount_kobo END AS amount_kobo,
				'NGN'::text AS currency, 'Salary Account'::text AS source, sei.destination_name::text AS destination,
				sei.destination_id::text AS destination_id, sei.created_at AS occurred_at,
				NULL::text AS provider_reference, COALESCE(sei.failure_reason, sei.skip_reason)::text AS failure_reason
			FROM public.split_execution_items sei WHERE sei.user_id = $1 AND sei.destination_type = 'wallet'
			UNION ALL
			SELECT
				t.id, t.reference::text AS reference, 'beneficiary_transfer'::text AS transaction_type,
				('Transfer to ' || t.destination_account_name)::text AS description, t.status::text AS status,
				t.amount_kobo AS amount_kobo, t.currency::text AS currency,
				'Salary Account'::text AS source, t.destination_account_name::text AS destination,
				t.beneficiary_id::text AS destination_id, t.created_at AS occurred_at,
				t.provider_reference::text AS provider_reference, t.failure_reason::text AS failure_reason
			FROM public.transfers t WHERE t.user_id = $1
			UNION ALL
			SELECT
				wr.id, wr.idempotency_key::text AS reference, 'wallet_return'::text AS transaction_type,
				'Wallet return to salary account'::text AS description, wr.status::text AS status,
				wr.amount_kobo AS amount_kobo, wr.currency::text AS currency,
				'Wallet'::text AS source, 'Salary Account'::text AS destination,
				wr.wallet_id::text AS destination_id, wr.created_at AS occurred_at,
				NULL::text AS provider_reference, wr.failure_reason::text AS failure_reason
			FROM public.wallet_return_requests wr WHERE wr.user_id = $1
		) tx
		WHERE ($2::text IS NULL OR tx.transaction_type = $2::text)
		AND ($3::text IS NULL OR tx.status = $3::text)
		AND ($4::text IS NULL OR tx.destination_id = $4::text)
		AND ($5::timestamptz IS NULL OR tx.occurred_at >= $5::timestamptz)
		AND ($6::timestamptz IS NULL OR tx.occurred_at <= $6::timestamptz)
		AND ($7::text IS NULL OR tx.description ILIKE '%' || $7::text || '%' OR tx.reference ILIKE '%' || $7::text || '%')
		ORDER BY tx.occurred_at DESC, tx.id DESC
		LIMIT $8 OFFSET $9`,
		userID, f.TxType, f.Status, f.DestinationID, f.DateFrom, f.DateTo, f.Search, f.Limit, f.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]CentralTransactionRow, 0)
	for rows.Next() {
		var r CentralTransactionRow
		if err := rows.Scan(
			&r.ID, &r.Reference, &r.TransactionType, &r.Description, &r.Status,
			&r.AmountKobo, &r.Currency, &r.Source, &r.Destination, &r.DestinationID,
			&r.OccurredAt, &r.ProviderReference, &r.FailureReason,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (q *Queries) GetPendingTransferReserveTotal(ctx context.Context, userID pgtype.UUID) (int64, error) {
	var total int64
	err := q.db.QueryRow(ctx, `SELECT COALESCE(SUM(amount_kobo), 0)::bigint FROM public.transfers WHERE user_id = $1 AND status IN ('pending','processing','unknown')`, userID).Scan(&total)
	return total, err
}

func (q *Queries) GetSuccessfulTransferTotal(ctx context.Context, userID pgtype.UUID) (int64, error) {
	var total int64
	err := q.db.QueryRow(ctx, `SELECT COALESCE(SUM(amount_kobo), 0)::bigint FROM public.transfers WHERE user_id = $1 AND status = 'successful'`, userID).Scan(&total)
	return total, err
}

func (q *Queries) GetSuccessfulWalletAllocationTotal(ctx context.Context, userID pgtype.UUID) (int64, error) {
	var total int64
	err := q.db.QueryRow(ctx, `SELECT COALESCE(SUM(actual_amount_kobo), 0)::bigint FROM public.split_execution_items WHERE user_id = $1 AND destination_type = 'wallet' AND status = 'successful'`, userID).Scan(&total)
	return total, err
}

// ---------- Admin Auth, Users, Salary Transactions & Test Pay-ins ----------

const adminUserCols = `id, email, password_hash, first_name, last_name, phone_number, role, status, last_login_at, created_at, updated_at`

func scanAdminUser(row interface{ Scan(...any) error }) (AdminUser, error) {
	var a AdminUser
	err := row.Scan(
		&a.ID, &a.Email, &a.PasswordHash, &a.FirstName, &a.LastName,
		&a.PhoneNumber, &a.Role, &a.Status, &a.LastLoginAt, &a.CreatedAt, &a.UpdatedAt,
	)
	return a, err
}

func (q *Queries) CreateAdminUser(ctx context.Context, email, passwordHash, firstName, lastName string, phone pgtype.Text, role string) (AdminUser, error) {
	row := q.db.QueryRow(ctx, `
		INSERT INTO public.admin_users (email, password_hash, first_name, last_name, phone_number, role)
		VALUES (LOWER($1), $2, $3, $4, $5, $6)
		RETURNING `+adminUserCols, email, passwordHash, firstName, lastName, phone, role)
	return scanAdminUser(row)
}

func (q *Queries) GetAdminByEmail(ctx context.Context, email string) (AdminUser, error) {
	row := q.db.QueryRow(ctx, `SELECT `+adminUserCols+` FROM public.admin_users WHERE LOWER(email) = LOWER($1)`, email)
	return scanAdminUser(row)
}

func (q *Queries) GetAdminByID(ctx context.Context, id pgtype.UUID) (AdminUser, error) {
	row := q.db.QueryRow(ctx, `SELECT `+adminUserCols+` FROM public.admin_users WHERE id = $1`, id)
	return scanAdminUser(row)
}

func (q *Queries) UpdateAdminProfile(ctx context.Context, id pgtype.UUID, firstName, lastName string, phone pgtype.Text) (AdminUser, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.admin_users SET first_name = $2, last_name = $3, phone_number = $4, updated_at = NOW()
		WHERE id = $1 RETURNING `+adminUserCols, id, firstName, lastName, phone)
	return scanAdminUser(row)
}

func (q *Queries) UpdateAdminPassword(ctx context.Context, id pgtype.UUID, passwordHash string) (AdminUser, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE public.admin_users SET password_hash = $2, updated_at = NOW()
		WHERE id = $1 RETURNING `+adminUserCols, id, passwordHash)
	return scanAdminUser(row)
}

func (q *Queries) TouchAdminLastLogin(ctx context.Context, id pgtype.UUID) error {
	_, err := q.db.Exec(ctx, `UPDATE public.admin_users SET last_login_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return err
}

func (q *Queries) CreateAdminSession(ctx context.Context, adminID pgtype.UUID, tokenHash string, expiresAt pgtype.Timestamptz, ip *netip.Addr, userAgent pgtype.Text) error {
	_, err := q.db.Exec(ctx, `
		INSERT INTO public.admin_sessions (admin_id, token_hash, expires_at, ip_address, user_agent)
		VALUES ($1, $2, $3, $4, $5)`, adminID, tokenHash, expiresAt, ip, userAgent)
	return err
}

func (q *Queries) GetActiveAdminSessionByHash(ctx context.Context, tokenHash string) (AdminSessionInfo, error) {
	var s AdminSessionInfo
	err := q.db.QueryRow(ctx, `
		SELECT s.id, s.admin_id, s.expires_at, a.email, a.first_name, a.last_name, a.phone_number, a.role, a.status
		FROM public.admin_sessions s
		JOIN public.admin_users a ON a.id = s.admin_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > NOW() AND a.status = 'active'`,
		tokenHash).Scan(
		&s.SessionID, &s.AdminID, &s.ExpiresAt, &s.Email, &s.FirstName,
		&s.LastName, &s.PhoneNumber, &s.Role, &s.Status)
	return s, err
}

func (q *Queries) RevokeAdminSessionByHash(ctx context.Context, tokenHash string) error {
	_, err := q.db.Exec(ctx, `UPDATE public.admin_sessions SET revoked_at = NOW() WHERE token_hash = $1 AND revoked_at IS NULL`, tokenHash)
	return err
}

func (q *Queries) RevokeAllAdminSessions(ctx context.Context, adminID pgtype.UUID) error {
	_, err := q.db.Exec(ctx, `UPDATE public.admin_sessions SET revoked_at = NOW() WHERE admin_id = $1 AND revoked_at IS NULL`, adminID)
	return err
}

func (q *Queries) CreateAdminPasswordReset(ctx context.Context, adminID pgtype.UUID, codeHash string, expiresAt pgtype.Timestamptz) error {
	_, err := q.db.Exec(ctx, `
		INSERT INTO public.admin_password_resets (admin_id, code_hash, expires_at)
		VALUES ($1, $2, $3)`, adminID, codeHash, expiresAt)
	return err
}

func (q *Queries) ConsumeAdminPasswordReset(ctx context.Context, adminID pgtype.UUID, codeHash string) (bool, error) {
	tag, err := q.db.Exec(ctx, `
		UPDATE public.admin_password_resets
		SET used_at = NOW()
		WHERE id = (
			SELECT id FROM public.admin_password_resets
			WHERE admin_id = $1 AND code_hash = $2 AND used_at IS NULL AND expires_at > NOW()
			ORDER BY created_at DESC LIMIT 1
		)`, adminID, codeHash)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (q *Queries) AdminPlatformOverview(ctx context.Context) (AdminPlatformOverviewRow, error) {
	var o AdminPlatformOverviewRow
	err := q.db.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint,
			COUNT(*) FILTER (WHERE kyc_status = 'verified')::bigint,
			COUNT(*) FILTER (WHERE kyc_status <> 'verified')::bigint,
			COALESCE((SELECT SUM(net_amount_kobo) FROM public.income_events WHERE status = 'confirmed' AND settlement_status = 'settled'), 0)::bigint
		FROM public.users`).Scan(&o.TotalUsers, &o.VerifiedUsers, &o.UnverifiedUsers, &o.TotalConfirmedSalaryKobo)
	return o, err
}

func (q *Queries) AdminListUsers(ctx context.Context, search, kycStatus pgtype.Text, limit, offset int32) ([]AdminUserListRow, error) {
	rows, err := q.db.Query(ctx, `
		SELECT
			u.id, u.first_name, u.last_name, u.phone_number, u.country_code, u.expected_salary_day,
			u.onboarding_completed_at, u.closed_at, u.closure_reason, u.kyc_status, u.kyc_tier,
			u.account_status, u.created_at, u.updated_at,
			ca.id, ca.status, ca.bank_name, ca.account_number, ca.account_name
		FROM public.users u
		LEFT JOIN public.collection_accounts ca ON ca.user_id = u.id
		WHERE (
			$1::text IS NULL
			OR COALESCE(u.first_name, '') ILIKE '%' || $1::text || '%'
			OR COALESCE(u.last_name, '') ILIKE '%' || $1::text || '%'
			OR COALESCE(u.phone_number, '') ILIKE '%' || $1::text || '%'
			OR u.id::text = $1::text
		)
		AND ($2::text IS NULL OR u.kyc_status = $2::text)
		ORDER BY u.created_at DESC, u.id DESC LIMIT $3 OFFSET $4`, search, kycStatus, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AdminUserListRow, 0)
	for rows.Next() {
		var r AdminUserListRow
		if err := rows.Scan(
			&r.User.ID, &r.User.FirstName, &r.User.LastName, &r.User.PhoneNumber,
			&r.User.CountryCode, &r.User.ExpectedSalaryDay, &r.User.OnboardingCompletedAt,
			&r.User.ClosedAt, &r.User.ClosureReason, &r.User.KycStatus, &r.User.KycTier,
			&r.User.AccountStatus, &r.User.CreatedAt, &r.User.UpdatedAt,
			&r.CollectionAccountID, &r.CollectionAccountStatus, &r.CollectionBankName,
			&r.CollectionAccountNumber, &r.CollectionAccountName,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (q *Queries) AdminListSalaryTransactions(ctx context.Context, userID pgtype.UUID, status pgtype.Text, dateFrom, dateTo pgtype.Timestamptz, limit, offset int32) ([]AdminSalaryTxRow, error) {
	rows, err := q.db.Query(ctx, `
		SELECT
			ie.id, ie.user_id, ie.collection_account_id, ie.provider, ie.provider_reference,
			ie.amount_kobo, ie.currency, ie.status, ie.received_at, ie.created_at,
			ie.environment, ie.fee_kobo, ie.net_amount_kobo, ie.settlement_status, ie.settled_at,
			u.first_name, u.last_name, u.kyc_status,
			se.id, se.status, se.allocated_amount_kobo
		FROM public.income_events ie
		JOIN public.users u ON u.id = ie.user_id
		LEFT JOIN public.split_executions se ON se.income_event_id = ie.id
		WHERE ($1::uuid IS NULL OR ie.user_id = $1::uuid)
		AND ($2::text IS NULL OR ie.status = $2::text)
		AND ($3::timestamptz IS NULL OR ie.created_at >= $3::timestamptz)
		AND ($4::timestamptz IS NULL OR ie.created_at <= $4::timestamptz)
		ORDER BY ie.created_at DESC, ie.id DESC LIMIT $5 OFFSET $6`,
		userID, status, dateFrom, dateTo, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AdminSalaryTxRow, 0)
	for rows.Next() {
		var r AdminSalaryTxRow
		if err := rows.Scan(
			&r.IncomeEvent.ID, &r.IncomeEvent.UserID, &r.IncomeEvent.CollectionAccountID,
			&r.IncomeEvent.Provider, &r.IncomeEvent.ProviderReference, &r.IncomeEvent.AmountKobo,
			&r.IncomeEvent.Currency, &r.IncomeEvent.Status, &r.IncomeEvent.ReceivedAt,
			&r.IncomeEvent.CreatedAt, &r.IncomeEvent.Environment, &r.IncomeEvent.FeeKobo,
			&r.IncomeEvent.NetAmountKobo, &r.IncomeEvent.SettlementStatus, &r.IncomeEvent.SettledAt,
			&r.UserFirstName, &r.UserLastName, &r.UserKycStatus,
			&r.SplitExecutionID, &r.SplitExecutionStatus, &r.SplitAllocatedAmountKobo,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (q *Queries) CreateAdminTestPayin(ctx context.Context, p AdminTestPayin) (AdminTestPayin, error) {
	var out AdminTestPayin
	err := q.db.QueryRow(ctx, `
		INSERT INTO public.admin_test_payins (
			admin_id, user_id, collection_account_id, income_event_id,
			amount_kobo, provider, provider_reference, environment, status, notes
		) VALUES ($1,$2,$3,$4,$5,$6,$7,'sandbox','pending',$8)
		RETURNING id, admin_id, user_id, collection_account_id, income_event_id, amount_kobo, currency, provider, provider_reference, environment, status, notes, created_at, updated_at`,
		p.AdminID, p.UserID, p.CollectionAccountID, p.IncomeEventID,
		p.AmountKobo, p.Provider, p.ProviderReference, p.Notes).Scan(
		&out.ID, &out.AdminID, &out.UserID, &out.CollectionAccountID, &out.IncomeEventID,
		&out.AmountKobo, &out.Currency, &out.Provider, &out.ProviderReference,
		&out.Environment, &out.Status, &out.Notes, &out.CreatedAt, &out.UpdatedAt)
	return out, err
}

func (q *Queries) ListAdminTestPayins(ctx context.Context, userID pgtype.UUID, limit, offset int32) ([]AdminTestPayin, error) {
	rows, err := q.db.Query(ctx, `
		SELECT id, admin_id, user_id, collection_account_id, income_event_id, amount_kobo, currency, provider, provider_reference, environment, status, notes, created_at, updated_at
		FROM public.admin_test_payins
		WHERE ($1::uuid IS NULL OR user_id = $1::uuid)
		ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AdminTestPayin, 0)
	for rows.Next() {
		var p AdminTestPayin
		if err := rows.Scan(
			&p.ID, &p.AdminID, &p.UserID, &p.CollectionAccountID, &p.IncomeEventID,
			&p.AmountKobo, &p.Currency, &p.Provider, &p.ProviderReference,
			&p.Environment, &p.Status, &p.Notes, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (q *Queries) SyncAdminTestPayinByProviderRef(ctx context.Context, providerRef, status string) error {
	_, err := q.db.Exec(ctx, `
		UPDATE public.admin_test_payins SET status = $2, updated_at = NOW()
		WHERE provider_reference = $1`, providerRef, status)
	return err
}
