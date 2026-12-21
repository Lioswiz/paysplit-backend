package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrProcessingUnavailable = errors.New(
		"webhook processing unavailable",
	)

	ErrClaimLost = errors.New(
		"webhook processing claim lost",
	)

	ErrPermanentProcessing = errors.New(
		"permanent webhook processing failure",
	)
)

const maxProcessingAttempts int32 = 12

const processingTimeout = time.Minute

type ProcessFunc func(
	context.Context,
	VerifiedEvent,
) error

type processingStore interface {
	settlementRecoveryStore

	ClaimNextAuthenticatedWebhook(
		context.Context,
		string,
	) (db.WebhookEvent, error)

	ExpireExhaustedWebhookClaims(
		context.Context,
		string,
	) (int64, error)

	CompleteWebhookClaim(
		context.Context,
		db.CompleteWebhookClaimParams,
	) (db.WebhookEvent, error)

	RetryWebhookClaim(
		context.Context,
		db.RetryWebhookClaimParams,
	) (db.WebhookEvent, error)

	FailWebhookClaim(
		context.Context,
		db.FailWebhookClaimParams,
	) (db.WebhookEvent, error)
}

type Processor struct {
	store    processingStore
	provider string
	process  ProcessFunc
}

type ProcessingResult struct {
	Found bool
	Event db.WebhookEvent
}

func NewProcessor(
	pool *pgxpool.Pool,
	provider string,
	process ProcessFunc,
) (*Processor, error) {

	if pool == nil ||
		process == nil ||
		!providerPattern.MatchString(provider) {

		return nil, ErrProcessingUnavailable
	}

	return &Processor{
		store:    db.New(pool),
		provider: provider,
		process:  process,
	}, nil
}

func validProcessingClaim(
	event db.WebhookEvent,
	provider string,
) bool {

	return validRecord(event) &&
		event.Provider == provider &&
		event.Status == "processing" &&
		event.Attempts > 0 &&
		validSettlementRecoveryState(event) &&
		processingAttempts(event) > 0 &&
		processingAttempts(event) <= maxProcessingAttempts &&
		event.LeaseExpiresAt.Valid &&
		!event.ProcessedAt.Valid
}

func decodeStoredEvent(
	event db.WebhookEvent,
) (VerifiedEvent, error) {

	var metadata eventMetadata

	if !validRecord(event) ||
		json.Unmarshal(event.Payload, &metadata) != nil {

		return VerifiedEvent{}, ErrInvalidRecord
	}

	verified := VerifiedEvent{
		Provider:             event.Provider,
		EventType:            event.EventType,
		EventReference:       event.EventReference,
		TransactionReference: metadata.TransactionReference,
	}

	if err := validateEvent(verified); err != nil {
		return VerifiedEvent{}, err
	}

	return verified, nil
}

// ProcessNext processes at most one authenticated event.
// The callback must honor context cancellation and must
// be idempotent because an expired claim can be recovered.
func (p *Processor) ProcessNext(
	ctx context.Context,
) (ProcessingResult, error) {

	var empty ProcessingResult

	if p == nil ||
		p.store == nil ||
		p.process == nil ||
		!providerPattern.MatchString(p.provider) {

		return empty, ErrProcessingUnavailable
	}

	_, err := p.store.ExpireWebhookSettlementDeadlines(
		ctx,
		p.provider,
	)

	if err != nil {
		return empty, err
	}

	_, err = p.store.ExpireExhaustedWebhookClaims(
		ctx,
		p.provider,
	)

	if err != nil {
		return empty, err
	}

	event, err := p.store.ClaimNextAuthenticatedWebhook(
		ctx,
		p.provider,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return empty, nil
	}

	if err != nil {
		return empty, err
	}

	result := ProcessingResult{
		Found: true,
		Event: event,
	}

	if !validProcessingClaim(event, p.provider) {
		return result, ErrInvalidRecord
	}

	deadline := time.Now().Add(processingTimeout)

	leaseDeadline := event.LeaseExpiresAt.Time.Add(
		-5 * time.Second,
	)

	if leaseDeadline.Before(deadline) {
		deadline = leaseDeadline
	}

	if !deadline.After(time.Now()) {
		return result, ErrClaimLost
	}

	verified, decodeErr := decodeStoredEvent(event)

	var processingErr error

	if decodeErr != nil {
		processingErr = ErrPermanentProcessing
	} else {
		workCtx, cancel := context.WithDeadline(
			ctx,
			deadline,
		)

		if workCtx.Err() == nil {
			processingErr = p.process(
				workCtx,
				verified,
			)
		}

		if workCtx.Err() != nil {
			processingErr = workCtx.Err()
		}

		cancel()
	}

	// Leave the claim recoverable if the worker shuts down.
	if err := ctx.Err(); err != nil {
		return result, err
	}

	var updated db.WebhookEvent
	var expectedStatus string

	switch {
	case processingErr == nil:

		expectedStatus = "processed"

		updated, err = p.store.CompleteWebhookClaim(
			ctx,
			db.CompleteWebhookClaimParams{
				EventID:      event.ID,
				Provider:     event.Provider,
				ClaimAttempt: event.Attempts,
			},
		)

	case errors.Is(
		processingErr,
		ErrPermanentProcessing,
	):

		expectedStatus = "failed"

		updated, err = p.store.FailWebhookClaim(
			ctx,
			db.FailWebhookClaimParams{
				EventID:      event.ID,
				Provider:     event.Provider,
				ClaimAttempt: event.Attempts,
			},
		)

	case requiresSettlementReconciliation(processingErr):

		expectedStatus = "failed"

		updated, err = p.store.RequireWebhookReconciliation(
			ctx,
			db.RequireWebhookReconciliationParams{
				EventID:      event.ID,
				Provider:     event.Provider,
				ClaimAttempt: event.Attempts,
			},
		)

		if err == nil &&
			!validReconciliationResult(event, updated) {

			return result, ErrInvalidRecord
		}

	case isSettlementPending(processingErr):

		updated, err = p.store.DeferWebhookSettlement(
			ctx,
			db.DeferWebhookSettlementParams{
				EventID:      event.ID,
				Provider:     event.Provider,
				ClaimAttempt: event.Attempts,
			},
		)

		if err == nil {
			if !validSettlementDeferral(event, updated) {
				return result, ErrInvalidRecord
			}

			if updated.ReconciliationRequired {
				expectedStatus = "failed"
			} else {
				expectedStatus = "pending"
			}
		}

	default:

		expectedStatus = "pending"

		if processingAttempts(event) >= maxProcessingAttempts {
			expectedStatus = "failed"
		}

		updated, err = p.store.RetryWebhookClaim(
			ctx,
			db.RetryWebhookClaimParams{
				EventID:      event.ID,
				Provider:     event.Provider,
				ClaimAttempt: event.Attempts,
			},
		)
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrClaimLost
	}

	if err != nil {
		return result, err
	}

	if !validRecord(updated) ||
		updated.ID != event.ID ||
		updated.Provider != event.Provider ||
		updated.EventType != event.EventType ||
		updated.EventReference != event.EventReference ||
		updated.Attempts != event.Attempts ||
		updated.Status != expectedStatus ||
		updated.LeaseExpiresAt.Valid ||
		updated.ProcessedAt.Valid !=
			(expectedStatus == "processed") {

		return result, ErrInvalidRecord
	}

	return ProcessingResult{
		Found: true,
		Event: updated,
	}, nil
}
