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

func testUUID(value string) pgtype.UUID {
	var id pgtype.UUID
	if err := id.Scan(value); err != nil {
		panic(err)
	}
	return id
}

func validRequest() RecordRequest {
	return RecordRequest{
		UserID: testUUID(
			"11111111-1111-4111-8111-111111111111",
		),
		CollectionAccountID: testUUID(
			"22222222-2222-4222-8222-222222222222",
		),
		Provider:          "test-provider",
		ProviderReference: "PAY-001",
		AmountKobo:        60000000,
		FeeKobo:           10000,
		Currency:          "NGN",
		ReceivedAt: time.Date(
			2026, 12, 16, 9, 0, 0, 0, time.UTC,
		),
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*RecordRequest)
		invalid bool
	}{
		{"valid payment", func(r *RecordRequest) {}, false},
		{"missing user", func(r *RecordRequest) {
			r.UserID = pgtype.UUID{}
		}, true},
		{"missing collection account", func(r *RecordRequest) {
			r.CollectionAccountID = pgtype.UUID{}
		}, true},
		{"missing provider", func(r *RecordRequest) {
			r.Provider = ""
		}, true},
		{"missing reference", func(r *RecordRequest) {
			r.ProviderReference = ""
		}, true},
		{"invalid reference", func(r *RecordRequest) {
			r.ProviderReference = "PAY 001"
		}, true},
		{"zero amount", func(r *RecordRequest) {
			r.AmountKobo = 0
		}, true},
		{"negative amount", func(r *RecordRequest) {
			r.AmountKobo = -100
		}, true},
		{"negative fee", func(r *RecordRequest) {
			r.FeeKobo = -1
		}, true},
		{"fee exceeds amount", func(r *RecordRequest) {
			r.FeeKobo = r.AmountKobo + 1
		}, true},
		{"wrong currency", func(r *RecordRequest) {
			r.Currency = "USD"
		}, true},
		{"missing timestamp", func(r *RecordRequest) {
			r.ReceivedAt = time.Time{}
		}, true},
		{"zero fee", func(r *RecordRequest) {
			r.FeeKobo = 0
		}, false},
		{"fee equals amount", func(r *RecordRequest) {
			r.FeeKobo = r.AmountKobo
		}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validRequest()
			tt.modify(&req)

			err := Validate(req)

			if tt.invalid && !errors.Is(err, ErrInvalidPayment) {
				t.Fatalf("expected invalid payment, got %v", err)
			}

			if !tt.invalid && err != nil {
				t.Fatal(err)
			}
		})
	}
}

type mockStore struct {
	account          db.CollectionAccount
	event            db.IncomeEvent
	existing         bool
	concurrentInsert bool
	createCalls      int
	lookupCalls      int
}

func (m *mockStore) LockUserCollectionAccount(
	context.Context,
	pgtype.UUID,
) (db.CollectionAccount, error) {
	return m.account, nil
}

func (m *mockStore) GetIncomeEventByProviderReference(
	context.Context,
	db.GetIncomeEventByProviderReferenceParams,
) (db.IncomeEvent, error) {
	m.lookupCalls++

	if m.existing ||
		(m.concurrentInsert && m.lookupCalls > 1) {
		return m.event, nil
	}

	return db.IncomeEvent{}, pgx.ErrNoRows
}

func (m *mockStore) CreatePendingIncomeEvent(
	context.Context,
	db.CreatePendingIncomeEventParams,
) (db.IncomeEvent, error) {
	m.createCalls++

	if m.concurrentInsert {
		return db.IncomeEvent{}, pgx.ErrNoRows
	}

	return m.event, nil
}

func newMock(req RecordRequest) *mockStore {
	return &mockStore{
		account: db.CollectionAccount{
			ID:          req.CollectionAccountID,
			UserID:      req.UserID,
			Provider:    req.Provider,
			Currency:    "NGN",
			Environment: "sandbox",
			Status:      "active",
		},
		event: db.IncomeEvent{
			ID: testUUID(
				"33333333-3333-4333-8333-333333333333",
			),
			UserID:              req.UserID,
			CollectionAccountID: req.CollectionAccountID,
			Provider:            req.Provider,
			ProviderReference:   req.ProviderReference,
			AmountKobo:          req.AmountKobo,
			FeeKobo:             req.FeeKobo,
			NetAmountKobo:       req.AmountKobo - req.FeeKobo,
			Currency:            "NGN",
			Environment:         "sandbox",
			Status:              "pending",
			SettlementStatus:    "pending",
			ReceivedAt: pgtype.Timestamptz{
				Time:  req.ReceivedAt,
				Valid: true,
			},
		},
	}
}

func TestRecordPending(t *testing.T) {
	tests := []struct {
		name     string
		modify   func(*mockStore)
		expected error
		replayed bool
		creates  int
	}{
		{
			"new payment",
			func(m *mockStore) {},
			nil, false, 1,
		},
		{
			"identical replay",
			func(m *mockStore) {
				m.existing = true
			},
			nil, true, 0,
		},
		{
			"conflicting amount",
			func(m *mockStore) {
				m.existing = true
				m.event.AmountKobo++
				m.event.NetAmountKobo++
			},
			ErrIdempotencyConflict, false, 0,
		},
		{
			"conflicting fee",
			func(m *mockStore) {
				m.existing = true
				m.event.FeeKobo++
				m.event.NetAmountKobo--
			},
			ErrIdempotencyConflict, false, 0,
		},
		{
			"wrong account owner",
			func(m *mockStore) {
				m.account.UserID.Bytes[0] ^= 1
			},
			ErrAccountUnavailable, false, 0,
		},
		{
			"inactive collection account",
			func(m *mockStore) {
				m.account.Status = "inactive"
			},
			ErrAccountUnavailable, false, 0,
		},
		{
			"wrong payment provider",
			func(m *mockStore) {
				m.account.Provider = "other-provider"
			},
			ErrAccountUnavailable, false, 0,
		},
		{
			"reject live account",
			func(m *mockStore) {
				m.account.Environment = "live"
			},
			ErrAccountUnavailable, false, 0,
		},
		{
			"concurrent identical transaction",
			func(m *mockStore) {
				m.concurrentInsert = true
			},
			nil, true, 1,
		},
		{
			"concurrent conflicting transaction",
			func(m *mockStore) {
				m.concurrentInsert = true
				m.event.AmountKobo++
				m.event.NetAmountKobo++
			},
			ErrIdempotencyConflict, false, 1,
		},
		{
			"incorrect net amount",
			func(m *mockStore) {
				m.event.NetAmountKobo++
			},
			ErrInvalidRecord, false, 1,
		},
		{
			"reject premature settlement",
			func(m *mockStore) {
				m.event.SettlementStatus = "settled"
			},
			ErrInvalidRecord, false, 1,
		},
		{
			"replay after account deactivation",
			func(m *mockStore) {
				m.existing = true
				m.account.Status = "inactive"
			},
			nil, true, 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validRequest()
			store := newMock(req)

			tt.modify(store)

			result, err := recordPending(
				context.Background(),
				store,
				req,
			)

			if !errors.Is(err, tt.expected) {
				t.Fatalf("expected %v, got %v", tt.expected, err)
			}

			if store.createCalls != tt.creates {
				t.Fatalf("expected %d inserts, got %d",
					tt.creates, store.createCalls)
			}

			if err == nil {
				if result.Replayed != tt.replayed {
					t.Fatal("incorrect replay result")
				}

				if result.Event.NetAmountKobo != 59990000 {
					t.Fatal("incorrect net income")
				}
			}
		})
	}
}
