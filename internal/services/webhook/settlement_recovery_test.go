package webhook

import (
	"errors"
	"fmt"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"

	"github.com/jackc/pgx/v5/pgtype"
)

func recoveryTestEvent() db.WebhookEvent {

	received := time.Date(
		2026, 1, 1, 10, 0, 0, 0, time.UTC,
	)

	return db.WebhookEvent{
		ID: pgtype.UUID{
			Bytes: [16]byte{1},
			Valid: true,
		},
		Provider:          "squad",
		EventType:         SquadVirtualAccountNotification,
		EventReference:    "REF-RECOVERY-001",
		SignatureVerified: true,
		Status:            "processing",
		Attempts:          1,
		ReceivedAt: pgtype.Timestamptz{
			Time:  received,
			Valid: true,
		},
		LeaseExpiresAt: pgtype.Timestamptz{
			Time:  time.Now().Add(5 * time.Minute),
			Valid: true,
		},
		Payload: []byte(
			`{"transaction_reference":"REF-RECOVERY-001"}`,
		),
	}
}

func TestSettlementRecoveryAttempts(t *testing.T) {

	tests := []struct {
		name      string
		attempts  int32
		deferrals int32
		expected  int32
		valid     bool
	}{
		{"first claim", 1, 0, 1, true},
		{"ordinary retry", 5, 0, 5, true},
		{"last ordinary attempt", 12, 0, 12, true},
		{"ordinary attempts exceeded", 13, 0, 13, false},
		{"settlement delays excluded", 15, 12, 3, true},
		{"many settlement checks", 30, 29, 1, true},
		{"last attempt after deferrals", 22, 10, 12, true},
		{"exhaustion after deferrals", 23, 10, 13, false},
		{"negative deferrals", 3, -1, 4, false},
		{"excessive deferrals", 3, 4, -1, false},
		{"no active attempt", 3, 3, 0, false},
		{"zero attempts", 0, 0, 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			event := recoveryTestEvent()

			event.Attempts = tt.attempts
			event.SettlementDeferrals = tt.deferrals

			if tt.deferrals > 0 {
				event.ReceivedAt.Time =
					time.Now().Add(-time.Hour)

				event.SettlementDeadline =
					pgtype.Timestamptz{
						Time: event.ReceivedAt.Time.Add(
							72 * time.Hour,
						),
						Valid: true,
					}
			}

			if got := processingAttempts(event); got != tt.expected {

				t.Fatalf(
					"Expected %d attempts, got %d",
					tt.expected,
					got,
				)
			}

			if validProcessingClaim(event, "squad") !=
				tt.valid {

				t.Fatal("Incorrect processing claim decision")
			}
		})
	}
}

func TestSettlementRecoveryState(t *testing.T) {

	valid := recoveryTestEvent()

	valid.Attempts = 5
	valid.SettlementDeferrals = 4

	valid.ReceivedAt.Time = time.Now().Add(-time.Hour)

	valid.SettlementDeadline = pgtype.Timestamptz{
		Time:  valid.ReceivedAt.Time.Add(72 * time.Hour),
		Valid: true,
	}

	tests := []struct {
		name     string
		change   func(*db.WebhookEvent)
		expected bool
	}{
		{
			name:     "valid deferred payment",
			expected: true,
		},
		{
			name: "missing settlement deadline",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeadline.Valid = false
			},
		},
		{
			name: "missing received timestamp",
			change: func(e *db.WebhookEvent) {
				e.ReceivedAt.Valid = false
			},
		},
		{
			name: "zero received timestamp",
			change: func(e *db.WebhookEvent) {
				e.ReceivedAt.Time = time.Time{}
			},
		},
		{
			name: "zero settlement deadline",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeadline.Time = time.Time{}
			},
		},
		{
			name: "deadline before receipt",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeadline.Time =
					e.ReceivedAt.Time.Add(-time.Minute)
			},
		},
		{
			name: "deadline equals receipt",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeadline.Time =
					e.ReceivedAt.Time
			},
		},
		{
			name: "reconciliation already required",
			change: func(e *db.WebhookEvent) {
				e.ReconciliationRequired = true
			},
		},
		{
			name: "deadline without deferrals",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeferrals = 0
			},
		},
		{
			name: "negative settlement deferrals",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeferrals = -1
			},
		},
		{
			name: "deferrals exceed attempts",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeferrals = 6
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			event := valid

			if tt.change != nil {
				tt.change(&event)
			}

			if validSettlementRecoveryState(event) !=
				tt.expected {

				t.Fatal("Incorrect settlement recovery state")
			}
		})
	}
}

func TestSettlementRecoveryClassification(t *testing.T) {

	tests := []struct {
		name    string
		err     error
		pending bool
		review  bool
	}{
		{
			"successful payment",
			nil, false, false,
		},
		{
			"settlement pending",
			squad.ErrSettlementPending,
			true, false,
		},
		{
			"wrapped settlement pending",
			fmt.Errorf(
				"provider: %w",
				squad.ErrSettlementPending,
			),
			true, false,
		},
		{
			"frozen payment",
			squad.ErrFrozenPayment,
			false, true,
		},
		{
			"wrapped frozen payment",
			fmt.Errorf(
				"provider: %w",
				squad.ErrFrozenPayment,
			),
			false, true,
		},
		{
			"uncertain settlement evidence",
			squad.ErrSettlementUncertain,
			false, true,
		},
		{
			"invalid settlement evidence",
			squad.ErrInvalidSettlement,
			false, true,
		},
		{
			"ordinary temporary failure",
			errors.New("temporary provider failure"),
			false, false,
		},
		{
			"permanent processing error",
			ErrPermanentProcessing,
			false, false,
		},
		{
			"amount mismatch",
			squad.ErrAmountMismatch,
			false, false,
		},
		{
			"matching error text without identity",
			errors.New("payment frozen"),
			false, false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			if isSettlementPending(tt.err) != tt.pending {
				t.Fatal("Incorrect settlement delay decision")
			}

			if requiresSettlementReconciliation(
				tt.err,
			) != tt.review {

				t.Fatal("Incorrect reconciliation decision")
			}
		})
	}
}

func TestSettlementRecoveryDeferral(t *testing.T) {

	previous := recoveryTestEvent()

	previous.Attempts = 6
	previous.SettlementDeferrals = 4

	previous.SettlementDeadline = pgtype.Timestamptz{
		Time:  previous.ReceivedAt.Time.Add(72 * time.Hour),
		Valid: true,
	}

	valid := previous

	valid.Status = "pending"
	valid.SettlementDeferrals++
	valid.LeaseExpiresAt = pgtype.Timestamptz{}

	valid.NextAttemptAt = pgtype.Timestamptz{
		Time:  previous.ReceivedAt.Time.Add(6 * time.Hour),
		Valid: true,
	}

	valid.ErrorMessage = pgtype.Text{
		String: "settlement_pending",
		Valid:  true,
	}

	tests := []struct {
		name     string
		change   func(*db.WebhookEvent)
		expected bool
	}{
		{
			name:     "valid deferred settlement",
			expected: true,
		},
		{
			name: "deferral counter unchanged",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeferrals--
			},
		},
		{
			name: "deferral counter increased twice",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeferrals++
			},
		},
		{
			name: "missing deadline",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeadline.Valid = false
			},
		},
		{
			name: "extended recovery deadline",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeadline.Time =
					e.SettlementDeadline.Time.Add(time.Hour)
			},
		},
		{
			name: "changed recovery deadline",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeadline.Time =
					e.SettlementDeadline.Time.Add(-time.Hour)
			},
		},
		{
			name: "retry after deadline",
			change: func(e *db.WebhookEvent) {
				e.NextAttemptAt.Time =
					e.SettlementDeadline.Time.Add(time.Minute)
			},
		},
		{
			name: "missing next attempt",
			change: func(e *db.WebhookEvent) {
				e.NextAttemptAt.Valid = false
			},
		},
		{
			name: "missing error message",
			change: func(e *db.WebhookEvent) {
				e.ErrorMessage.Valid = false
			},
		},
		{
			name: "incorrect pending reason",
			change: func(e *db.WebhookEvent) {
				e.ErrorMessage.String = "unknown"
			},
		},
		{
			name: "pending payment flagged for review",
			change: func(e *db.WebhookEvent) {
				e.ReconciliationRequired = true
			},
		},
		{
			name: "premature processed state",
			change: func(e *db.WebhookEvent) {
				e.Status = "processed"
			},
		},
		{
			name: "valid deadline exhaustion result",
			change: func(e *db.WebhookEvent) {
				e.Status = "failed"
				e.ReconciliationRequired = true
				e.ErrorMessage.String =
					"settlement_deadline_exceeded"
			},
			expected: true,
		},
		{
			name: "deadline failure without review",
			change: func(e *db.WebhookEvent) {
				e.Status = "failed"
				e.ErrorMessage.String =
					"settlement_deadline_exceeded"
			},
		},
		{
			name: "incorrect failure reason",
			change: func(e *db.WebhookEvent) {
				e.Status = "failed"
				e.ReconciliationRequired = true
				e.ErrorMessage.String = "unknown"
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			updated := valid

			if tt.change != nil {
				tt.change(&updated)
			}

			if validSettlementDeferral(
				previous,
				updated,
			) != tt.expected {

				t.Fatal("Incorrect deferral validation")
			}
		})
	}
}

func TestSettlementRecoveryReconciliation(t *testing.T) {

	previous := recoveryTestEvent()

	valid := previous
	valid.Status = "failed"
	valid.ReconciliationRequired = true
	valid.LeaseExpiresAt = pgtype.Timestamptz{}

	valid.ErrorMessage = pgtype.Text{
		String: "payment_review_required",
		Valid:  true,
	}

	tests := []struct {
		name     string
		change   func(*db.WebhookEvent)
		expected bool
	}{
		{
			name:     "valid reconciliation result",
			expected: true,
		},
		{
			name: "missing reconciliation flag",
			change: func(e *db.WebhookEvent) {
				e.ReconciliationRequired = false
			},
		},
		{
			name: "incorrect payment status",
			change: func(e *db.WebhookEvent) {
				e.Status = "pending"
			},
		},
		{
			name: "incorrect reconciliation reason",
			change: func(e *db.WebhookEvent) {
				e.ErrorMessage.String = "unknown"
			},
		},
		{
			name: "missing reconciliation reason",
			change: func(e *db.WebhookEvent) {
				e.ErrorMessage.Valid = false
			},
		},
		{
			name: "unexpected deferral increment",
			change: func(e *db.WebhookEvent) {
				e.SettlementDeferrals++
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			updated := valid

			if tt.change != nil {
				tt.change(&updated)
			}

			if validReconciliationResult(
				previous,
				updated,
			) != tt.expected {

				t.Fatal("Incorrect reconciliation result")
			}
		})
	}
}
