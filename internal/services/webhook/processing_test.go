package webhook

import (
	"context"
	"errors"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestDecodeStoredWebhookEvent(t *testing.T) {
	valid := db.WebhookEvent{
		ID: pgtype.UUID{
			Bytes: [16]byte{1},
			Valid: true,
		},
		Provider:       "squad",
		EventType:      "payment.received",
		EventReference: "EVENT-TEST-001",
		Payload: []byte(
			`{"transaction_reference":"PAYMENT-TEST-001"}`,
		),
		SignatureVerified: true,
	}

	tests := []struct {
		name    string
		change  func(*db.WebhookEvent)
		wantErr bool
	}{
		{
			name: "valid authenticated event",
		},
		{
			name: "unverified event",
			change: func(e *db.WebhookEvent) {
				e.SignatureVerified = false
			},
			wantErr: true,
		},
		{
			name: "invalid event identifier",
			change: func(e *db.WebhookEvent) {
				e.ID.Valid = false
			},
			wantErr: true,
		},
		{
			name: "malformed metadata",
			change: func(e *db.WebhookEvent) {
				e.Payload = []byte(`{`)
			},
			wantErr: true,
		},
		{
			name: "missing transaction reference",
			change: func(e *db.WebhookEvent) {
				e.Payload = []byte(`{}`)
			},
			wantErr: true,
		},
		{
			name: "invalid event type",
			change: func(e *db.WebhookEvent) {
				e.EventType = ""
			},
			wantErr: true,
		},
		{
			name: "invalid provider",
			change: func(e *db.WebhookEvent) {
				e.Provider = ""
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := valid

			if tt.change != nil {
				tt.change(&event)
			}

			verified, err := decodeStoredEvent(event)

			if (err != nil) != tt.wantErr {
				t.Fatalf("Unexpected error: %v", err)
			}

			if !tt.wantErr &&
				verified.TransactionReference !=
					"PAYMENT-TEST-001" {

				t.Fatal("Transaction reference mismatch")
			}
		})
	}
}

func TestProcessingClaimValidation(t *testing.T) {
	valid := db.WebhookEvent{
		ID: pgtype.UUID{
			Bytes: [16]byte{1},
			Valid: true,
		},
		Provider:          "squad",
		SignatureVerified: true,
		Status:            "processing",
		Attempts:          1,
		LeaseExpiresAt: pgtype.Timestamptz{
			Time:  time.Now().Add(time.Minute),
			Valid: true,
		},
	}

	tests := []struct {
		name     string
		change   func(*db.WebhookEvent)
		expected bool
	}{
		{
			name:     "valid claim",
			expected: true,
		},
		{
			name: "wrong provider",
			change: func(e *db.WebhookEvent) {
				e.Provider = "another-provider"
			},
		},
		{
			name: "unverified claim",
			change: func(e *db.WebhookEvent) {
				e.SignatureVerified = false
			},
		},
		{
			name: "missing lease",
			change: func(e *db.WebhookEvent) {
				e.LeaseExpiresAt.Valid = false
			},
		},
		{
			name: "incorrect status",
			change: func(e *db.WebhookEvent) {
				e.Status = "pending"
			},
		},
		{
			name: "zero attempts",
			change: func(e *db.WebhookEvent) {
				e.Attempts = 0
			},
		},
		{
			name: "excessive attempts",
			change: func(e *db.WebhookEvent) {
				e.Attempts = 13
			},
		},
		{
			name: "already processed",
			change: func(e *db.WebhookEvent) {
				e.ProcessedAt.Valid = true
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := valid

			if tt.change != nil {
				tt.change(&event)
			}

			if validProcessingClaim(
				event, "squad",
			) != tt.expected {
				t.Fatal("Incorrect claim validation")
			}
		})
	}
}

func TestProcessorUnavailable(t *testing.T) {
	p := &Processor{}

	_, err := p.ProcessNext(context.Background())

	if !errors.Is(err, ErrProcessingUnavailable) {
		t.Fatalf("Unexpected error: %v", err)
	}

	_, err = NewProcessor(nil, "squad", nil)

	if !errors.Is(err, ErrProcessingUnavailable) {
		t.Fatalf("Unexpected constructor error: %v", err)
	}
}
