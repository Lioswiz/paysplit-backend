package wallet

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "paysplit/internal/database/sqlc"
)

var (
	ErrInvalidWallet  = errors.New("invalid wallet details")
	ErrWalletNotFound = errors.New("wallet not found")
	ErrWalletNotEmpty = errors.New("wallet has outstanding funds")
)

type Service struct {
	pool *pgxpool.Pool
}

type WalletBalance struct {
	Wallet      db.Wallet `json:"wallet"`
	BalanceKobo int64     `json:"balance_kobo"`
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func parseID(value string) (pgtype.UUID, error) {
	var id pgtype.UUID

	if err := id.Scan(value); err != nil || !id.Valid {
		return id, ErrInvalidWallet
	}

	return id, nil
}

func ValidateName(name string) error {
	name = strings.TrimSpace(name)

	if !utf8.ValidString(name) ||
		utf8.RuneCountInString(name) < 2 ||
		utf8.RuneCountInString(name) > 100 ||
		strings.EqualFold(name, "Available Balance") {
		return ErrInvalidWallet
	}

	return nil
}

func ensureLedgerAccount(
	ctx context.Context,
	q *db.Queries,
	w db.Wallet,
) (db.LedgerAccount, error) {
	account, err := q.GetWalletLedgerAccount(
		ctx,
		db.GetWalletLedgerAccountParams{
			UserID:   w.UserID,
			WalletID: w.ID,
		},
	)

	if err == nil {
		return account, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return db.LedgerAccount{}, err
	}

	return q.CreateLedgerAccount(
		ctx,
		db.CreateLedgerAccountParams{
			UserID:      w.UserID,
			WalletID:    w.ID,
			AccountCode: "wallet:" + hex.EncodeToString(w.ID.Bytes[:]),
			Name:        w.Name,
			AccountType: "liability",
		},
	)
}

func (s *Service) EnsureAvailable(
	ctx context.Context,
	user string,
) (db.Wallet, error) {
	userID, err := parseID(user)
	if err != nil {
		return db.Wallet{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.Wallet{}, err
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)

	w, err := q.EnsureAvailableWallet(ctx, userID)
	if err != nil {
		return db.Wallet{}, err
	}

	if _, err := ensureLedgerAccount(ctx, q, w); err != nil {
		return db.Wallet{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Wallet{}, err
	}

	return w, nil
}

func (s *Service) CreateSavings(
	ctx context.Context,
	user string,
	name string,
) (db.Wallet, error) {
	userID, err := parseID(user)
	if err != nil {
		return db.Wallet{}, err
	}

	name = strings.TrimSpace(name)

	if err := ValidateName(name); err != nil {
		return db.Wallet{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.Wallet{}, err
	}
	defer tx.Rollback(ctx)

	q := db.New(tx)

	w, err := q.CreateWallet(
		ctx,
		db.CreateWalletParams{
			UserID:     userID,
			Name:       name,
			WalletType: "savings",
		},
	)
	if err != nil {
		return db.Wallet{}, err
	}

	if _, err := ensureLedgerAccount(ctx, q, w); err != nil {
		return db.Wallet{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Wallet{}, err
	}

	return w, nil
}

func (s *Service) List(
	ctx context.Context,
	user string,
) ([]db.Wallet, error) {
	userID, err := parseID(user)
	if err != nil {
		return nil, err
	}

	if _, err := s.EnsureAvailable(ctx, user); err != nil {
		return nil, err
	}

	return db.New(s.pool).ListUserWallets(ctx, userID)
}

func (s *Service) Get(
	ctx context.Context,
	user string,
	walletID string,
) (db.Wallet, error) {
	uid, err := parseID(user)
	if err != nil {
		return db.Wallet{}, err
	}

	wid, err := parseID(walletID)
	if err != nil {
		return db.Wallet{}, err
	}

	w, err := db.New(s.pool).GetUserWallet(
		ctx,
		db.GetUserWalletParams{
			ID:     wid,
			UserID: uid,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return db.Wallet{}, ErrWalletNotFound
	}

	return w, err
}

func (s *Service) Balance(
	ctx context.Context,
	user string,
	walletID string,
) (WalletBalance, error) {
	w, err := s.Get(ctx, user, walletID)
	if err != nil {
		return WalletBalance{}, err
	}

	q := db.New(s.pool)

	account, err := q.GetWalletLedgerAccount(
		ctx,
		db.GetWalletLedgerAccountParams{
			UserID:   w.UserID,
			WalletID: w.ID,
		},
	)
	if err != nil {
		return WalletBalance{}, err
	}

	balance, err := q.GetLedgerAccountBalance(
		ctx, account.ID,
	)
	if err != nil {
		return WalletBalance{}, err
	}

	return WalletBalance{
		Wallet: w,
		BalanceKobo: balance.TotalCredits -
			balance.TotalDebits,
	}, nil
}

func (s *Service) Rename(
	ctx context.Context,
	user string,
	walletID string,
	name string,
) (db.Wallet, error) {
	uid, err := parseID(user)
	if err != nil {
		return db.Wallet{}, err
	}

	wid, err := parseID(walletID)
	if err != nil {
		return db.Wallet{}, err
	}

	name = strings.TrimSpace(name)

	if err := ValidateName(name); err != nil {
		return db.Wallet{}, err
	}

	w, err := db.New(s.pool).RenameSavingsWallet(
		ctx,
		db.RenameSavingsWalletParams{
			ID:     wid,
			UserID: uid,
			Name:   name,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return db.Wallet{}, ErrWalletNotFound
	}

	return w, err
}

func (s *Service) Transactions(
	ctx context.Context,
	user string,
	walletID string,
) ([]db.LedgerEntry, error) {
	w, err := s.Get(ctx, user, walletID)
	if err != nil {
		return nil, err
	}

	q := db.New(s.pool)

	account, err := q.GetWalletLedgerAccount(
		ctx,
		db.GetWalletLedgerAccountParams{
			UserID:   w.UserID,
			WalletID: w.ID,
		},
	)
	if err != nil {
		return nil, err
	}

	return q.ListLedgerAccountEntries(ctx, account.ID)
}

var (
	ErrWalletHasActiveRules = errors.New(
		"wallet has active split rules",
	)

	ErrWalletNotArchivable = errors.New(
		"wallet cannot be archived",
	)
)

func (s *Service) Archive(
	ctx context.Context,
	user string,
	walletID string,
) (db.Wallet, error) {
	uid, err := parseID(user)
	if err != nil {
		return db.Wallet{}, err
	}

	wid, err := parseID(walletID)
	if err != nil {
		return db.Wallet{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.Wallet{}, err
	}

	defer tx.Rollback(ctx)

	q := db.New(tx)

	w, err := q.LockUserWallet(
		ctx,
		db.LockUserWalletParams{
			ID:     wid,
			UserID: uid,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return db.Wallet{}, ErrWalletNotFound
	}

	if err != nil {
		return db.Wallet{}, err
	}

	if w.WalletType != "savings" {
		return db.Wallet{}, ErrWalletNotArchivable
	}

	if w.Status == "archived" {
		return w, nil
	}

	if w.Status != "active" {
		return db.Wallet{}, ErrWalletNotArchivable
	}

	account, err := q.GetWalletLedgerAccount(
		ctx,
		db.GetWalletLedgerAccountParams{
			UserID:   uid,
			WalletID: wid,
		},
	)

	if err != nil {
		return db.Wallet{}, err
	}

	if _, err := q.LockLedgerAccount(
		ctx, account.ID,
	); err != nil {
		return db.Wallet{}, err
	}

	balance, err := q.GetLedgerAccountBalance(
		ctx, account.ID,
	)

	if err != nil {
		return db.Wallet{}, err
	}

	if balance.TotalCredits != balance.TotalDebits {
		return db.Wallet{}, ErrWalletNotEmpty
	}

	hasRules, err := q.HasActiveWalletSplitRules(
		ctx,
		db.HasActiveWalletSplitRulesParams{
			WalletID: wid,
			UserID:   uid,
		},
	)

	if err != nil {
		return db.Wallet{}, err
	}

	if hasRules {
		return db.Wallet{}, ErrWalletHasActiveRules
	}

	archived, err := q.ArchiveSavingsWallet(
		ctx,
		db.ArchiveSavingsWalletParams{
			ID:     wid,
			UserID: uid,
		},
	)

	if err != nil {
		return db.Wallet{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.Wallet{}, err
	}

	return archived, nil
}
