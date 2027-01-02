package collectionaccount

import (
	"context"
	"errors"
	"testing"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type mockStore struct {
	account db.CollectionAccount
	err     error
}

func (m mockStore) GetUserCollectionAccount(
	ctx context.Context,
	userID pgtype.UUID,
) (db.CollectionAccount, error) {
	return m.account, m.err
}

func TestCollectionAccountService(t *testing.T) {
	userID := "11111111-1111-4111-8111-111111111111"

	var owner pgtype.UUID
	if err := owner.Scan(userID); err != nil {
		t.Fatal(err)
	}

	active := db.CollectionAccount{
		UserID:   owner,
		Provider: "test-provider",
		ProviderReference: pgtype.Text{
			String: "TEST-REFERENCE",
			Valid:  true,
		},
		BankCode: pgtype.Text{
			String: "058",
			Valid:  true,
		},
		AccountNumber: pgtype.Text{
			String: "1234567890",
			Valid:  true,
		},
		Currency:    "NGN",
		Environment: "sandbox",
		Status:      "active",
	}

	pending := active
	pending.Status = "pending"

	inactive := active
	inactive.Status = "inactive"

	failed := active
	failed.Status = "failed"

	wrongOwner := active
	wrongOwner.UserID.Bytes[0] ^= 1

	liveAccount := active
	liveAccount.Environment = "live"

	invalidNumber := active
	invalidNumber.AccountNumber.String = "123"

	wrongCurrency := active
	wrongCurrency.Currency = "USD"

	databaseError := errors.New("database unavailable")

	tests := []struct {
		name     string
		userID   string
		account  db.CollectionAccount
		storeErr error
		eligible bool
		request  bool
		expected error
	}{
		{
			name:    "retrieve active account",
			userID:  userID,
			account: active,
		},
		{
			name:     "invalid user UUID",
			userID:   "invalid",
			expected: ErrInvalidUser,
		},
		{
			name:     "zero user UUID",
			userID:   "00000000-0000-0000-0000-000000000000",
			expected: ErrInvalidUser,
		},
		{
			name:     "missing account",
			userID:   userID,
			storeErr: pgx.ErrNoRows,
			expected: ErrNotFound,
		},
		{
			name:     "wrong account owner",
			userID:   userID,
			account:  wrongOwner,
			expected: ErrInvalidAccount,
		},
		{
			name:     "reject live account",
			userID:   userID,
			account:  liveAccount,
			expected: ErrInvalidAccount,
		},
		{
			name:     "reject wrong currency",
			userID:   userID,
			account:  wrongCurrency,
			expected: ErrInvalidAccount,
		},
		{
			name:     "reject invalid account number",
			userID:   userID,
			account:  invalidNumber,
			expected: ErrInvalidAccount,
		},
		{
			name:     "database failure",
			userID:   userID,
			storeErr: databaseError,
			expected: databaseError,
		},
		{
			name:     "reject unverified user",
			userID:   userID,
			account:  active,
			request:  true,
			expected: ErrKYCRequired,
		},
		{
			name:     "reuse existing active account",
			userID:   userID,
			account:  active,
			eligible: true,
			request:  true,
		},
		{
			name:     "reuse existing pending account",
			userID:   userID,
			account:  pending,
			eligible: true,
			request:  true,
		},
		{
			name:     "reject inactive account request",
			userID:   userID,
			account:  inactive,
			eligible: true,
			request:  true,
			expected: ErrAccountInactive,
		},
		{
			name:     "reject failed account request",
			userID:   userID,
			account:  failed,
			eligible: true,
			request:  true,
			expected: ErrAccountInactive,
		},
		{
			name:     "provider unavailable for new account",
			userID:   userID,
			storeErr: pgx.ErrNoRows,
			eligible: true,
			request:  true,
			expected: ErrProviderUnavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &Service{
				store: mockStore{
					account: tt.account,
					err:     tt.storeErr,
				},
				eligible: func(
					context.Context,
					pgtype.UUID,
				) (bool, error) {
					return tt.eligible, nil
				},
			}

			var err error

			if tt.request {
				_, err = service.Request(
					context.Background(),
					tt.userID,
				)
			} else {
				_, err = service.Get(
					context.Background(),
					tt.userID,
				)
			}

			if !errors.Is(err, tt.expected) {
				t.Fatalf(
					"expected %v, got %v",
					tt.expected,
					err,
				)
			}
		})
	}
}
