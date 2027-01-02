package payout

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/ledger"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrProviderDisabled   = errors.New("external payout provider is disabled in this environment")
	ErrTransferNotFound   = errors.New("transfer not found")
	ErrInvalidTransition  = errors.New("invalid transfer state transition")
	ErrUnknownRequiresRec = errors.New("uncertain transfer outcome must be reconciled before retry")
)

type InitiateRequest struct {
	Reference     string
	AmountKobo    int64
	Currency      string
	BankCode      string
	AccountNumber string
	AccountName   string
	RecipientCode string
	Narration     string
}

type ProviderResult struct {
	Status            string // pending, successful, failed, unknown
	ProviderReference string
	FailureReason     string
}

// PayoutProvider is the vendor-independent outbound bank transfer port (FR-28).
type PayoutProvider interface {
	Name() string
	Initiate(ctx context.Context, req InitiateRequest) (ProviderResult, error)
	Requery(ctx context.Context, reference string, providerRef string) (ProviderResult, error)
}

// DisabledProvider safely blocks live/unconfigured external transfers without simulating success.
type DisabledProvider struct{ name string }

func NewDisabledProvider(name string) DisabledProvider {
	if name == "" {
		name = "squad"
	}
	return DisabledProvider{name: name}
}

func (p DisabledProvider) Name() string { return p.name }
func (p DisabledProvider) Initiate(_ context.Context, _ InitiateRequest) (ProviderResult, error) {
	return ProviderResult{}, ErrProviderDisabled
}
func (p DisabledProvider) Requery(_ context.Context, _, _ string) (ProviderResult, error) {
	return ProviderResult{}, ErrProviderDisabled
}

type Service struct {
	pool     *pgxpool.Pool
	provider PayoutProvider
}

func NewService(pool *pgxpool.Pool, provider PayoutProvider) *Service {
	if provider == nil {
		provider = NewDisabledProvider("squad")
	}
	return &Service{pool: pool, provider: provider}
}

func uuidString(id pgtype.UUID) string {
	b := id.Bytes
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func ensureControlAccount(ctx context.Context, tx pgx.Tx, userID pgtype.UUID, prefix, name, accType string) (pgtype.UUID, error) {
	code := prefix + ":" + uuidString(userID)
	if _, err := tx.Exec(ctx, `
		INSERT INTO public.ledger_accounts (user_id, account_code, name, account_type, currency)
		VALUES ($1, $2, $3, $4, 'NGN')
		ON CONFLICT (account_code) DO NOTHING`, userID, code, name, accType); err != nil {
		return pgtype.UUID{}, err
	}
	var id pgtype.UUID
	err := tx.QueryRow(ctx, `
		SELECT id FROM public.ledger_accounts
		WHERE account_code = $1 AND user_id = $2 AND wallet_id IS NULL AND account_type = $3 AND currency = 'NGN'`,
		code, userID, accType).Scan(&id)
	return id, err
}

func availableWalletLedger(ctx context.Context, tx pgx.Tx, userID pgtype.UUID) (pgtype.UUID, error) {
	var id pgtype.UUID
	err := tx.QueryRow(ctx, `
		SELECT la.id
		FROM public.wallets w
		JOIN public.ledger_accounts la ON la.wallet_id = w.id AND la.user_id = w.user_id
		WHERE w.user_id = $1 AND w.wallet_type = 'available' AND w.status = 'active' AND w.currency = 'NGN'
		FOR UPDATE OF w`, userID).Scan(&id)
	return id, err
}

// SettleTransfer atomically settles a confirmed successful external payout:
// debits salary-reserve, credits external-payout-settlement, updates transfer & execution item.
// Final states never regress; replaying returns the existing settled transfer safely.
func (s *Service) SettleTransfer(ctx context.Context, userID, transferID pgtype.UUID, providerRef string) (db.Transfer, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return db.Transfer{}, err
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(c)
	}()

	q := db.New(tx)
	t, err := q.LockUserTransfer(ctx, transferID, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Transfer{}, ErrTransferNotFound
	}
	if err != nil {
		return db.Transfer{}, err
	}

	if t.Status == "successful" {
		return t, nil
	}
	if t.Status != "pending" && t.Status != "processing" && t.Status != "unknown" {
		return db.Transfer{}, ErrInvalidTransition
	}

	reserve, err := ensureControlAccount(ctx, tx, userID, "salary-reserve", "Pending salary transfers", "liability")
	if err != nil {
		return db.Transfer{}, err
	}
	settlement, err := ensureControlAccount(ctx, tx, userID, "payout-settlement", "Confirmed external payouts", "asset")
	if err != nil {
		return db.Transfer{}, err
	}

	_, err = ledger.PostInTransaction(ctx, tx, ledger.PostRequest{
		UserID:          uuidString(userID),
		Reference:       "transfer-settle:" + t.Reference,
		Description:     "Confirmed beneficiary payout settlement",
		TransactionType: "transfer_settle",
		Entries: []ledger.Entry{
			{AccountID: uuidString(reserve), EntryType: "debit", AmountKobo: t.AmountKobo},
			{AccountID: uuidString(settlement), EntryType: "credit", AmountKobo: t.AmountKobo},
		},
	})
	if err != nil {
		return db.Transfer{}, err
	}

	var pRef pgtype.Text
	if providerRef != "" {
		pRef = pgtype.Text{String: providerRef, Valid: true}
	}
	updated, err := q.MarkTransferSettled(ctx, transferID, userID, pRef)
	if err != nil {
		return db.Transfer{}, err
	}

	_, _ = q.RecordTransferAttempt(ctx, userID, transferID, "settle", t.Provider, pRef, "successful", pgtype.Text{})
	_ = q.UpdateSplitExecutionItemStatusByTransfer(ctx, userID, transferID, "successful", t.AmountKobo, pgtype.Text{})
	if err := syncExecutionOutcome(ctx, tx, q, userID, t.SplitExecutionID); err != nil {
		return db.Transfer{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Transfer{}, err
	}
	return updated, nil
}

// ReleaseFailedTransfer atomically releases reserved funds back to the user's available wallet
// when the provider confirms a definitive payout failure.
func (s *Service) ReleaseFailedTransfer(ctx context.Context, userID, transferID pgtype.UUID, providerRef, reason string) (db.Transfer, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return db.Transfer{}, err
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(c)
	}()

	q := db.New(tx)
	t, err := q.LockUserTransfer(ctx, transferID, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Transfer{}, ErrTransferNotFound
	}
	if err != nil {
		return db.Transfer{}, err
	}
	if t.Status == "failed" {
		return t, nil
	}
	if t.Status != "pending" && t.Status != "processing" && t.Status != "unknown" {
		return db.Transfer{}, ErrInvalidTransition
	}

	reserve, err := ensureControlAccount(ctx, tx, userID, "salary-reserve", "Pending salary transfers", "liability")
	if err != nil {
		return db.Transfer{}, err
	}
	available, err := availableWalletLedger(ctx, tx, userID)
	if err != nil {
		return db.Transfer{}, err
	}

	_, err = ledger.PostInTransaction(ctx, tx, ledger.PostRequest{
		UserID:          uuidString(userID),
		Reference:       "transfer-release:" + t.Reference,
		Description:     "Release failed transfer reserve back to available wallet",
		TransactionType: "transfer_release",
		Entries: []ledger.Entry{
			{AccountID: uuidString(reserve), EntryType: "debit", AmountKobo: t.AmountKobo},
			{AccountID: uuidString(available), EntryType: "credit", AmountKobo: t.AmountKobo},
		},
	})
	if err != nil {
		return db.Transfer{}, err
	}

	var pRef pgtype.Text
	if providerRef != "" {
		pRef = pgtype.Text{String: providerRef, Valid: true}
	}
	rText := pgtype.Text{String: reason, Valid: reason != ""}
	updated, err := q.MarkTransferFailed(ctx, transferID, userID, pRef, rText)
	if err != nil {
		return db.Transfer{}, err
	}

	_, _ = q.RecordTransferAttempt(ctx, userID, transferID, "release", t.Provider, pRef, "failed", rText)
	_ = q.UpdateSplitExecutionItemStatusByTransfer(ctx, userID, transferID, "failed", 0, rText)
	if err := syncExecutionOutcome(ctx, tx, q, userID, t.SplitExecutionID); err != nil {
		return db.Transfer{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Transfer{}, err
	}
	return updated, nil
}

// ReverseSettledTransfer posts balanced compensating reversal entries for a previously settled payout
// without overwriting or deleting historical entries (FR-27, FR-28).
func (s *Service) ReverseSettledTransfer(ctx context.Context, userID, transferID pgtype.UUID, reason string) (db.Transfer, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return db.Transfer{}, err
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(c)
	}()

	q := db.New(tx)
	t, err := q.LockUserTransfer(ctx, transferID, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Transfer{}, ErrTransferNotFound
	}
	if err != nil {
		return db.Transfer{}, err
	}
	if t.Status == "reversed" {
		return t, nil
	}
	if t.Status != "successful" {
		return db.Transfer{}, ErrInvalidTransition
	}

	settlement, err := ensureControlAccount(ctx, tx, userID, "payout-settlement", "Confirmed external payouts", "asset")
	if err != nil {
		return db.Transfer{}, err
	}
	available, err := availableWalletLedger(ctx, tx, userID)
	if err != nil {
		return db.Transfer{}, err
	}

	_, err = ledger.PostInTransaction(ctx, tx, ledger.PostRequest{
		UserID:          uuidString(userID),
		Reference:       "transfer-reversal:" + t.Reference,
		Description:     "Reversal of settled beneficiary payout",
		TransactionType: "reversal",
		Entries: []ledger.Entry{
			{AccountID: uuidString(settlement), EntryType: "debit", AmountKobo: t.AmountKobo},
			{AccountID: uuidString(available), EntryType: "credit", AmountKobo: t.AmountKobo},
		},
	})
	if err != nil {
		return db.Transfer{}, err
	}

	rText := pgtype.Text{String: reason, Valid: reason != ""}
	updated, err := q.MarkTransferReversed(ctx, transferID, userID, rText)
	if err != nil {
		return db.Transfer{}, err
	}

	_, _ = q.RecordTransferAttempt(ctx, userID, transferID, "reverse", t.Provider, t.ProviderReference, "reversed", rText)
	_ = q.UpdateSplitExecutionItemStatusByTransfer(ctx, userID, transferID, "failed", 0, rText)
	if err := syncExecutionOutcome(ctx, tx, q, userID, t.SplitExecutionID); err != nil {
		return db.Transfer{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Transfer{}, err
	}
	return updated, nil
}

// RequeryAndReconcile queries the provider before retrying any uncertain payout (FR-28).
func (s *Service) RequeryAndReconcile(ctx context.Context, userID, transferID pgtype.UUID) (db.Transfer, error) {
	q := db.New(s.pool)
	t, err := q.GetUserTransfer(ctx, transferID, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Transfer{}, ErrTransferNotFound
	}
	if err != nil {
		return db.Transfer{}, err
	}
	if t.Status == "successful" || t.Status == "failed" || t.Status == "reversed" {
		return t, nil
	}

	res, err := s.provider.Requery(ctx, t.Reference, t.ProviderReference.String)
	if err != nil {
		return t, err
	}

	switch res.Status {
	case "successful":
		return s.SettleTransfer(ctx, userID, transferID, res.ProviderReference)
	case "failed":
		return s.ReleaseFailedTransfer(ctx, userID, transferID, res.ProviderReference, res.FailureReason)
	default:
		pRef := pgtype.Text{String: res.ProviderReference, Valid: res.ProviderReference != ""}
		rText := pgtype.Text{String: res.FailureReason, Valid: res.FailureReason != ""}
		_, _ = q.RecordTransferAttempt(ctx, userID, transferID, "requery", t.Provider, pRef, "unknown", rText)
		return q.MarkTransferUnknown(ctx, transferID, userID, pRef, rText)
	}
}

func syncExecutionOutcome(ctx context.Context, tx pgx.Tx, q *db.Queries, userID, executionID pgtype.UUID) error {
	var total, settled, pending, failed int64
	err := tx.QueryRow(ctx, `
		SELECT
			COUNT(*)::bigint,
			COUNT(*) FILTER (WHERE status = 'successful')::bigint,
			COUNT(*) FILTER (WHERE status IN ('pending','processing','unknown'))::bigint,
			COUNT(*) FILTER (WHERE status IN ('failed','reversed'))::bigint
		FROM public.transfers
		WHERE user_id = $1 AND split_execution_id = $2`,
		userID, executionID).Scan(&total, &settled, &pending, &failed)
	if err != nil {
		return err
	}

	var status string
	switch {
	case pending > 0:
		status = "processing"
	case total > 0 && failed == 0 && settled == total:
		status = "completed"
	case settled > 0 && failed > 0:
		status = "partially_failed"
	case failed == total && total > 0:
		status = "failed"
	default:
		status = "processing"
	}

	exec, err := q.FinalizeSplitExecutionStatus(ctx, executionID, userID, status)
	if err != nil {
		return err
	}
	if status == "completed" {
		_ = q.UpdatePayCycleStatus(ctx, exec.PayCycleID, userID, "completed")
	} else if status == "failed" {
		_ = q.UpdatePayCycleStatus(ctx, exec.PayCycleID, userID, "failed")
	}
	return nil
}
