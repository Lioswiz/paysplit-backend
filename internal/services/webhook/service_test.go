package webhook

import (
	"context"
	"errors"
	"testing"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type mockStore struct {
	event       db.WebhookEvent
	insertErr   error
	lookupErr   error
	insertCalls int
	lookupCalls int
}

func (m *mockStore) RecordAuthenticatedWebhook(
	ctx context.Context,
	params db.RecordAuthenticatedWebhookParams,
) (db.WebhookEvent, error) {
	m.insertCalls++
	return m.event, m.insertErr
}

func (m *mockStore) GetWebhookEventByReference(
	ctx context.Context,
	params db.GetWebhookEventByReferenceParams,
) (db.WebhookEvent, error) {
	m.lookupCalls++
	return m.event, m.lookupErr
}

func TestWebhookAccept(t *testing.T) {

	var id pgtype.UUID

	if err := id.Scan(
		"11111111-1111-4111-8111-111111111111",
	); err != nil {
		t.Fatal(err)
	}

	verified := VerifiedEvent{
		Provider:             "squad",
		EventType:            "test.payment",
		EventReference:       "EVENT-001",
		TransactionReference: "PAYMENT-001",
	}

	stored := db.WebhookEvent{
		ID:                id,
		Provider:          verified.Provider,
		EventType:         verified.EventType,
		EventReference:    verified.EventReference,
		SignatureVerified: true,
		Status:            "pending",
		Payload: []byte(
			`{"transaction_reference":"PAYMENT-001"}`,
		),
	}

	conflict := stored
	conflict.EventType = "other.event"

	conflictingPayment := stored
	conflictingPayment.Payload = []byte(
		`{"transaction_reference":"PAYMENT-002"}`,
	)

	unverified := stored
	unverified.SignatureVerified = false

	processed := stored
	processed.Status = "processed"

	invalid := verified
	invalid.EventReference = ""

	databaseError := errors.New("database unavailable")

	tests := []struct {
		name      string
		event     VerifiedEvent
		stored    db.WebhookEvent
		signature string
		insertErr error
		lookupErr error
		expected  error
		replayed  bool
		inserts   int
	}{
		{
			name:      "new authenticated webhook",
			event:     verified,
			stored:    stored,
			signature: "valid",
			inserts:   1,
		},
		{
			name:      "invalid signature",
			event:     verified,
			signature: "invalid",
			expected:  ErrAuthenticationFailed,
		},
		{
			name:     "missing signature",
			event:    verified,
			expected: ErrAuthenticationFailed,
		},
		{
			name:      "invalid event metadata",
			event:     invalid,
			signature: "valid",
			expected:  ErrInvalidEvent,
		},
		{
			name:      "identical duplicate",
			event:     verified,
			stored:    stored,
			signature: "valid",
			insertErr: pgx.ErrNoRows,
			replayed:  true,
			inserts:   1,
		},
		{
			name:      "conflicting event type",
			event:     verified,
			stored:    conflict,
			signature: "valid",
			insertErr: pgx.ErrNoRows,
			expected:  ErrReferenceConflict,
			inserts:   1,
		},
		{
			name:      "conflicting payment reference",
			event:     verified,
			stored:    conflictingPayment,
			signature: "valid",
			insertErr: pgx.ErrNoRows,
			expected:  ErrReferenceConflict,
			inserts:   1,
		},
		{
			name:      "reject unverified stored event",
			event:     verified,
			stored:    unverified,
			signature: "valid",
			insertErr: pgx.ErrNoRows,
			expected:  ErrInvalidRecord,
			inserts:   1,
		},
		{
			name:      "replay processed event",
			event:     verified,
			stored:    processed,
			signature: "valid",
			insertErr: pgx.ErrNoRows,
			replayed:  true,
			inserts:   1,
		},
		{
			name:      "reject premature processed status",
			event:     verified,
			stored:    processed,
			signature: "valid",
			expected:  ErrInvalidRecord,
			inserts:   1,
		},
		{
			name:      "database insertion failure",
			event:     verified,
			signature: "valid",
			insertErr: databaseError,
			expected:  databaseError,
			inserts:   1,
		},
		{
			name:      "duplicate lookup failure",
			event:     verified,
			signature: "valid",
			insertErr: pgx.ErrNoRows,
			lookupErr: databaseError,
			expected:  databaseError,
			inserts:   1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			store := &mockStore{
				event:     tt.stored,
				insertErr: tt.insertErr,
				lookupErr: tt.lookupErr,
			}

			service := &Service{
				store: store,
				authenticate: func(
					payload []byte,
					signature string,
				) (VerifiedEvent, error) {
					if signature != "valid" {
						return VerifiedEvent{},
							ErrAuthenticationFailed
					}

					return tt.event, nil
				},
			}

			result, err := service.Accept(
				context.Background(),
				[]byte(`{"test":"notification"}`),
				tt.signature,
			)

			if !errors.Is(err, tt.expected) {
				t.Fatalf(
					"expected %v, got %v",
					tt.expected,
					err,
				)
			}

			if store.insertCalls != tt.inserts {
				t.Fatal("incorrect database insert count")
			}

			if err == nil &&
				result.Replayed != tt.replayed {
				t.Fatal("incorrect replay result")
			}
		})
	}
}
