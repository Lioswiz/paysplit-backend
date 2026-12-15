package collectionaccount

import (
	"context"
	"errors"
	"strings"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/kyc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrInvalidUser         = errors.New("invalid user")
	ErrNotFound            = errors.New("collection account not found")
	ErrKYCRequired         = errors.New("complete KYC verification required")
	ErrProviderUnavailable = errors.New("collection account provider unavailable")
	ErrAccountInactive     = errors.New("collection account is inactive")
	ErrInvalidAccount      = errors.New("invalid collection account")
)

type accountStore interface {
	GetUserCollectionAccount(
		context.Context,
		pgtype.UUID,
	) (db.CollectionAccount, error)
}

type Service struct {
	store    accountStore
	eligible func(context.Context, pgtype.UUID) (bool, error)
}

func NewService(queries *db.Queries) *Service {
	return &Service{
		store: queries,
		eligible: func(ctx context.Context, userID pgtype.UUID) (bool, error) {
			eligibility, err := kyc.GetEligibility(ctx, queries, userID)
			if err != nil {
				return false, err
			}

			return eligibility.DisbursementAllowed, nil
		},
	}
}

func parseUserID(value string) (pgtype.UUID, error) {
	var id pgtype.UUID

	if err := id.Scan(value); err != nil ||
		!id.Valid ||
		id.Bytes == ([16]byte{}) {
		return pgtype.UUID{}, ErrInvalidUser
	}

	return id, nil
}

func (s *Service) Get(
	ctx context.Context,
	userID string,
) (db.CollectionAccount, error) {
	id, err := parseUserID(userID)
	if err != nil {
		return db.CollectionAccount{}, err
	}

	return s.getAccount(ctx, id)
}

func (s *Service) getAccount(
	ctx context.Context,
	userID pgtype.UUID,
) (db.CollectionAccount, error) {

	account, err := s.store.GetUserCollectionAccount(ctx, userID)

	if errors.Is(err, pgx.ErrNoRows) {
		return db.CollectionAccount{}, ErrNotFound
	}

	if err != nil {
		return db.CollectionAccount{}, err
	}

	if !account.UserID.Valid ||
		account.UserID.Bytes != userID.Bytes ||
		account.Environment != "sandbox" ||
		account.Currency != "NGN" {
		return db.CollectionAccount{}, ErrInvalidAccount
	}

	switch account.Status {
	case "active", "pending", "inactive", "failed":
	default:
		return db.CollectionAccount{}, ErrInvalidAccount
	}

	if account.Status == "active" {
		if !account.AccountNumber.Valid ||
			!account.ProviderReference.Valid ||
			strings.TrimSpace(account.ProviderReference.String) == "" ||
			!account.BankCode.Valid ||
			strings.TrimSpace(account.BankCode.String) == "" ||
			!validAccountNumber(account.AccountNumber.String) {
			return db.CollectionAccount{}, ErrInvalidAccount
		}
	}

	return account, nil
}

func validAccountNumber(value string) bool {
	if len(value) != 10 {
		return false
	}

	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return false
		}
	}

	return true
}

func (s *Service) Request(
	ctx context.Context,
	userID string,
) (db.CollectionAccount, error) {

	id, err := parseUserID(userID)
	if err != nil {
		return db.CollectionAccount{}, err
	}

	allowed, err := s.eligible(ctx, id)
	if err != nil {
		return db.CollectionAccount{}, err
	}

	if !allowed {
		return db.CollectionAccount{}, ErrKYCRequired
	}

	account, err := s.getAccount(ctx, id)

	if errors.Is(err, ErrNotFound) {
		// New provisioning is disabled until a supported
		// sandbox provider and settlement flow are verified.
		return db.CollectionAccount{}, ErrProviderUnavailable
	}

	if err != nil {
		return db.CollectionAccount{}, err
	}

	switch account.Status {
	case "active", "pending":
		return account, nil

	case "inactive", "failed":
		return db.CollectionAccount{}, ErrAccountInactive

	default:
		return db.CollectionAccount{}, ErrInvalidAccount
	}
}
