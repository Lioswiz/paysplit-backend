package webhook

import (
	"context"
	"errors"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"
)

type settlementRecoveryStore interface {
	DeferWebhookSettlement(
		context.Context,
		db.DeferWebhookSettlementParams,
	) (db.WebhookEvent, error)

	RequireWebhookReconciliation(
		context.Context,
		db.RequireWebhookReconciliationParams,
	) (db.WebhookEvent, error)

	ExpireWebhookSettlementDeadlines(
		context.Context,
		string,
	) (int64, error)
}

// processingAttempts preserves the original claim counter.
// Settlement delays do not consume the ordinary retry budget.
func processingAttempts(event db.WebhookEvent) int32 {
	return event.Attempts - event.SettlementDeferrals
}

func validSettlementRecoveryState(
	event db.WebhookEvent,
) bool {

	if event.SettlementDeferrals < 0 ||
		event.SettlementDeferrals > event.Attempts ||
		event.ReconciliationRequired {

		return false
	}

	if event.SettlementDeferrals == 0 {
		return !event.SettlementDeadline.Valid
	}

	return event.ReceivedAt.Valid &&
		event.SettlementDeadline.Valid &&
		!event.ReceivedAt.Time.IsZero() &&
		!event.SettlementDeadline.Time.IsZero() &&
		event.SettlementDeadline.Time.After(
			event.ReceivedAt.Time,
		)
}

func requiresSettlementReconciliation(err error) bool {
	return errors.Is(err, squad.ErrFrozenPayment) ||
		errors.Is(err, squad.ErrSettlementUncertain) ||
		errors.Is(err, squad.ErrInvalidSettlement)
}

func isSettlementPending(err error) bool {
	return errors.Is(err, squad.ErrSettlementPending)
}

func validSettlementDeferral(
	previous db.WebhookEvent,
	updated db.WebhookEvent,
) bool {

	if updated.SettlementDeferrals !=
		previous.SettlementDeferrals+1 ||
		!updated.SettlementDeadline.Valid ||
		!updated.ReceivedAt.Valid ||
		!updated.SettlementDeadline.Time.After(
			updated.ReceivedAt.Time,
		) ||
		!updated.ErrorMessage.Valid {

		return false
	}

	// A retry must never extend an established deadline.
	if previous.SettlementDeadline.Valid &&
		!updated.SettlementDeadline.Time.Equal(
			previous.SettlementDeadline.Time,
		) {

		return false
	}

	switch updated.Status {

	case "pending":
		return !updated.ReconciliationRequired &&
			updated.NextAttemptAt.Valid &&
			!updated.NextAttemptAt.Time.After(
				updated.SettlementDeadline.Time,
			) &&
			updated.ErrorMessage.String ==
				"settlement_pending"

	case "failed":
		return updated.ReconciliationRequired &&
			updated.ErrorMessage.String ==
				"settlement_deadline_exceeded"

	default:
		return false
	}
}

func validReconciliationResult(
	previous db.WebhookEvent,
	updated db.WebhookEvent,
) bool {

	return updated.Status == "failed" &&
		updated.ReconciliationRequired &&
		updated.SettlementDeferrals ==
			previous.SettlementDeferrals &&
		updated.ErrorMessage.Valid &&
		updated.ErrorMessage.String ==
			"payment_review_required"
}
