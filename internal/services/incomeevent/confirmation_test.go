package incomeevent

import (
	"context"
	"errors"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type mockSettlementStore struct {
	account       db.CollectionAccount
	event         db.IncomeEvent
	accountErr    error
	incomeErr     error
	updateErr     error
	invalidUpdate bool
	updates       int
	lastUpdate    db.ConfirmPendingSandboxIncomeEventParams
}

func (m *mockSettlementStore) LockUserCollectionAccount(
	context.Context,
	pgtype.UUID,
) (db.CollectionAccount, error) {
	return m.account, m.accountErr
}

func (m *mockSettlementStore) LockUserIncomeEvent(
	context.Context,
	db.LockUserIncomeEventParams,
) (db.IncomeEvent, error) {
	return m.event, m.incomeErr
}

func (m *mockSettlementStore) ConfirmPendingSandboxIncomeEvent(
	ctx context.Context,
	arg db.ConfirmPendingSandboxIncomeEventParams,
) (db.IncomeEvent, error) {

	m.updates++
	m.lastUpdate = arg

	if m.updateErr != nil {
		return db.IncomeEvent{}, m.updateErr
	}

	updated := m.event
	updated.Status = "confirmed"
	updated.SettlementStatus = "settled"
	updated.SettledAt = arg.SettledAt

	if m.invalidUpdate {
		updated.NetAmountKobo++
	}

	m.event = updated

	return updated, nil
}

func TestConfirmVerifiedSettlement(t *testing.T) {

	req := validRequest()

	req.Provider = "squad"
	req.ReceivedAt = time.Now().UTC().
		Truncate(time.Microsecond).
		Add(-2 * time.Hour)

	settledAt := req.ReceivedAt.Add(time.Hour)

	fixture := newMock(req)

	fixture.account.ProviderReference = pgtype.Text{
		String: "TESTCUSTOMER001",
		Valid:  true,
	}

	fixture.account.AccountNumber = pgtype.Text{
		String: "1234567890",
		Valid:  true,
	}

	incomeID := fixture.event.ID
	originalAccount := fixture.account

	dbError := errors.New("database unavailable")

	tests := []struct {
		name     string
		modify   func(*mockSettlementStore)
		expected error
		replayed bool
		updates  int
	}{
		{
			name:    "confirm pending settlement",
			updates: 1,
		},
		{
			name: "identical settlement replay",
			modify: func(m *mockSettlementStore) {
				m.event.Status = "confirmed"
				m.event.SettlementStatus = "settled"
				m.event.SettledAt = pgtype.Timestamptz{
					Time:  settledAt,
					Valid: true,
				}
			},
			replayed: true,
		},
		{
			name: "conflicting settlement replay",
			modify: func(m *mockSettlementStore) {
				m.event.Status = "confirmed"
				m.event.SettlementStatus = "settled"
				m.event.SettledAt = pgtype.Timestamptz{
					Time:  settledAt.Add(time.Minute),
					Valid: true,
				}
			},
			expected: ErrIdempotencyConflict,
		},
		{
			name: "conflicting gross amount",
			modify: func(m *mockSettlementStore) {
				m.event.AmountKobo++
				m.event.NetAmountKobo++
			},
			expected: ErrIdempotencyConflict,
		},
		{
			name: "conflicting fee",
			modify: func(m *mockSettlementStore) {
				m.event.FeeKobo++
				m.event.NetAmountKobo--
			},
			expected: ErrIdempotencyConflict,
		},
		{
			name: "incorrect net amount",
			modify: func(m *mockSettlementStore) {
				m.event.NetAmountKobo++
			},
			expected: ErrIdempotencyConflict,
		},
		{
			name: "conflicting payment reference",
			modify: func(m *mockSettlementStore) {
				m.event.ProviderReference = "OTHER-REFERENCE"
			},
			expected: ErrIdempotencyConflict,
		},
		{
			name: "incorrect income owner",
			modify: func(m *mockSettlementStore) {
				m.event.UserID.Bytes[0] ^= 1
			},
			expected: ErrIdempotencyConflict,
		},
		{
			name: "incorrect collection account owner",
			modify: func(m *mockSettlementStore) {
				m.account.UserID.Bytes[0] ^= 1
			},
			expected: ErrAccountUnavailable,
		},
		{
			name: "inactive collection account",
			modify: func(m *mockSettlementStore) {
				m.account.Status = "inactive"
			},
			expected: ErrAccountUnavailable,
		},
		{
			name: "changed customer identifier",
			modify: func(m *mockSettlementStore) {
				m.account.ProviderReference.String = "OTHERUSER"
			},
			expected: ErrAccountUnavailable,
		},
		{
			name: "changed account number",
			modify: func(m *mockSettlementStore) {
				m.account.AccountNumber.String = "9876543210"
			},
			expected: ErrAccountUnavailable,
		},
		{
			name: "reject live collection account",
			modify: func(m *mockSettlementStore) {
				m.account.Environment = "live"
			},
			expected: ErrAccountUnavailable,
		},
		{
			name: "reject live income event",
			modify: func(m *mockSettlementStore) {
				m.event.Environment = "live"
			},
			expected: ErrIdempotencyConflict,
		},
		{
			name: "missing income event",
			modify: func(m *mockSettlementStore) {
				m.incomeErr = pgx.ErrNoRows
			},
			expected: ErrIncomeNotFound,
		},
		{
			name: "missing collection account",
			modify: func(m *mockSettlementStore) {
				m.accountErr = pgx.ErrNoRows
			},
			expected: ErrAccountUnavailable,
		},
		{
			name: "failed income event",
			modify: func(m *mockSettlementStore) {
				m.event.Status = "failed"
			},
			expected: ErrSettlementNotPending,
		},
		{
			name: "account database failure",
			modify: func(m *mockSettlementStore) {
				m.accountErr = dbError
			},
			expected: dbError,
		},
		{
			name: "income database failure",
			modify: func(m *mockSettlementStore) {
				m.incomeErr = dbError
			},
			expected: dbError,
		},
		{
			name: "settlement update failure",
			modify: func(m *mockSettlementStore) {
				m.updateErr = dbError
			},
			expected: dbError,
			updates:  1,
		},
		{
			name: "settlement update rejected",
			modify: func(m *mockSettlementStore) {
				m.updateErr = pgx.ErrNoRows
			},
			expected: ErrSettlementNotPending,
			updates:  1,
		},
		{
			name: "incorrect returned settlement record",
			modify: func(m *mockSettlementStore) {
				m.invalidUpdate = true
			},
			expected: ErrInvalidRecord,
			updates:  1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			store := &mockSettlementStore{
				account: fixture.account,
				event:   fixture.event,
			}

			if tt.modify != nil {
				tt.modify(store)
			}

			result, err := confirmVerifiedSettlement(
				context.Background(),
				store,
				originalAccount,
				incomeID,
				req,
				settledAt,
			)

			if !errors.Is(err, tt.expected) {
				t.Fatalf("expected %v, got %v", tt.expected, err)
			}

			if store.updates != tt.updates {
				t.Fatalf(
					"expected %d updates, got %d",
					tt.updates, store.updates,
				)
			}

			if err != nil {
				if result.Event.ID.Valid {
					t.Fatal("rejected settlement returned an income event")
				}
				return
			}

			if result.Replayed != tt.replayed {
				t.Fatal("incorrect replay result")
			}

			if result.Event.Status != "confirmed" ||
				result.Event.SettlementStatus != "settled" ||
				!result.Event.SettledAt.Valid ||
				!result.Event.SettledAt.Time.Equal(settledAt) {
				t.Fatal("incorrect settlement status")
			}

			if result.Event.NetAmountKobo != req.AmountKobo-req.FeeKobo {
				t.Fatal("incorrect confirmed net income")
			}

			if store.updates == 1 {
				arg := store.lastUpdate

				if arg.ID != incomeID ||
					arg.UserID != req.UserID ||
					arg.CollectionAccountID != req.CollectionAccountID ||
					arg.Provider != req.Provider ||
					arg.ProviderReference != req.ProviderReference ||
					arg.AmountKobo != req.AmountKobo ||
					arg.FeeKobo != req.FeeKobo ||
					arg.NetAmountKobo != req.AmountKobo-req.FeeKobo ||
					!arg.ReceivedAt.Valid ||
					!arg.ReceivedAt.Time.Equal(req.ReceivedAt) ||
					!arg.SettledAt.Valid ||
					!arg.SettledAt.Time.Equal(settledAt) {
					t.Fatal("incorrect settlement update parameters")
				}
			}
		})
	}
}
