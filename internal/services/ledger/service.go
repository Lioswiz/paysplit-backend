package ledger

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "paysplit/internal/database/sqlc"
)

var (
	ErrInvalidTransaction  = errors.New("invalid transaction")
	ErrAccountOwnership    = errors.New("invalid account ownership")
	ErrInsufficientBalance = errors.New("insufficient balance")
	ErrIdempotencyConflict = errors.New("transaction reference conflict")
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

type PostRequest struct {
	UserID          string
	Reference       string
	Description     string
	TransactionType string
	Entries         []Entry
}

type PostResult struct {
	Transaction db.LedgerTransaction
	Replayed    bool
}

type entryKey struct {
	AccountID pgtype.UUID
	EntryType string
	Amount    int64
}

type accountMovement struct {
	Debits  int64
	Credits int64
}

func PostTransactionTypeAllowed(value string) bool {
	switch value {
	case "income", "savings", "transfer_reserve",
		"transfer_settle", "transfer_release",
		"fee", "reversal":
		return true
	default:
		return false
	}
}

func (s *Service) Post(
	ctx context.Context,
	req PostRequest,
) (PostResult, error) {
	var empty PostResult

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		return empty, err
	}

	defer tx.Rollback(ctx)

	result, err := postInTx(ctx, tx, req)
	if err != nil {
		return empty, err
	}

	if err := tx.Commit(ctx); err != nil {
		return empty, err
	}

	return result, nil
}

func postInTx(
	ctx context.Context,
	tx pgx.Tx,
	req PostRequest,
) (PostResult, error) {
	var empty PostResult
	var userID pgtype.UUID

	if err := userID.Scan(req.UserID); err != nil || !userID.Valid {
		return empty, ErrInvalidTransaction
	}

	if strings.TrimSpace(req.Reference) == "" ||
		len(req.Reference) > 255 ||
		strings.TrimSpace(req.Description) == "" ||
		len(req.Description) > 1000 ||
		!PostTransactionTypeAllowed(req.TransactionType) ||
		len(req.Entries) > 100 {
		return empty, ErrInvalidTransaction
	}

	if err := ValidateEntries(req.Entries); err != nil {
		return empty, err
	}

	movements := make(map[pgtype.UUID]accountMovement)
	expected := make(map[entryKey]int)
	ids := make([]pgtype.UUID, 0)

	for _, entry := range req.Entries {
		var id pgtype.UUID

		if err := id.Scan(entry.AccountID); err != nil || !id.Valid {
			return empty, ErrInvalidEntry
		}

		movement, exists := movements[id]

		if !exists {
			ids = append(ids, id)
		}

		if entry.EntryType == Debit {
			movement.Debits += entry.AmountKobo
		} else {
			movement.Credits += entry.AmountKobo
		}

		movements[id] = movement

		expected[entryKey{
			AccountID: id,
			EntryType: entry.EntryType,
			Amount:    entry.AmountKobo,
		}]++
	}

	if len(ids) < 2 {
		return empty, ErrInvalidTransaction
	}

	// Always lock accounts in the same order.
	sort.Slice(ids, func(i, j int) bool {
		return bytes.Compare(ids[i].Bytes[:], ids[j].Bytes[:]) < 0
	})

	// Serialize requests using the same reference.
	_, err := tx.Exec(ctx, `
		SELECT pg_advisory_xact_lock(
			hashtextextended($1::text, 0)
		)
	`, req.Reference)

	if err != nil {
		return empty, err
	}

	q := db.New(tx)

	accounts := make(map[pgtype.UUID]db.LedgerAccount)

	for _, id := range ids {
		account, err := q.LockLedgerAccount(ctx, id)

		if errors.Is(err, pgx.ErrNoRows) {
			return empty, ErrAccountOwnership
		}
		if err != nil {
			return empty, err
		}

		if !account.UserID.Valid ||
			account.UserID.Bytes != userID.Bytes ||
			account.Currency != "NGN" {
			return empty, ErrAccountOwnership
		}

		accounts[id] = account
	}

	// Check whether this transaction was already posted.
	existing, err := q.GetLedgerTransactionByReference(
		ctx, req.Reference,
	)

	if err == nil {
		if existing.TransactionType != req.TransactionType ||
			existing.Description != req.Description {
			return empty, ErrIdempotencyConflict
		}

		entries, err := q.ListLedgerTransactionEntries(
			ctx, existing.ID,
		)
		if err != nil {
			return empty, err
		}

		if len(entries) != len(req.Entries) {
			return empty, ErrIdempotencyConflict
		}

		for _, entry := range entries {
			key := entryKey{
				AccountID: entry.AccountID,
				EntryType: entry.EntryType,
				Amount:    entry.AmountKobo,
			}

			if expected[key] == 0 {
				return empty, ErrIdempotencyConflict
			}

			expected[key]--
		}

		return PostResult{
			Transaction: existing,
			Replayed:    true,
		}, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return empty, err
	}

	for _, id := range ids {
		account := accounts[id]

		if account.WalletID.Valid {
			var status string

			err := tx.QueryRow(ctx, `
                SELECT status
                FROM public.wallets
                WHERE id = $1
                AND user_id = $2
            `, account.WalletID, userID).Scan(&status)

			if err != nil {
				return empty, err
			}

			if status != "active" {
				return empty, ErrInvalidTransaction
			}
		}
	}

	// Validate balances while affected accounts are locked.
	for _, id := range ids {
		balance, err := q.GetLedgerAccountBalance(ctx, id)
		if err != nil {
			return empty, err
		}

		movement := movements[id]

		if balance.TotalDebits >
			math.MaxInt64-movement.Debits ||
			balance.TotalCredits >
				math.MaxInt64-movement.Credits {
			return empty, ErrOverflow
		}

		debits := balance.TotalDebits + movement.Debits
		credits := balance.TotalCredits + movement.Credits

		switch accounts[id].AccountType {
		case "asset", "expense":
			if debits < credits {
				return empty, ErrInsufficientBalance
			}

		case "liability", "revenue", "equity":
			if credits < debits {
				return empty, ErrInsufficientBalance
			}

		default:
			return empty, ErrInvalidTransaction
		}
	}

	// Create the transaction header.
	transaction, err := q.CreateLedgerTransaction(
		ctx,
		db.CreateLedgerTransactionParams{
			Reference:       req.Reference,
			Description:     req.Description,
			TransactionType: req.TransactionType,
		},
	)
	if err != nil {
		return empty, err
	}

	// Create all debit and credit entries.
	for _, entry := range req.Entries {
		var accountID pgtype.UUID

		if err := accountID.Scan(entry.AccountID); err != nil {
			return empty, ErrInvalidEntry
		}

		_, err = q.CreateLedgerEntry(
			ctx,
			db.CreateLedgerEntryParams{
				TransactionID: transaction.ID,
				AccountID:     accountID,
				EntryType:     entry.EntryType,
				AmountKobo:    entry.AmountKobo,
			},
		)

		if err != nil {
			return empty, fmt.Errorf(
				"ledger entry creation failed: %w", err,
			)
		}
	}

	return PostResult{
		Transaction: transaction,
		Replayed:    false,
	}, nil
}
