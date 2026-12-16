package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
)

var (
	ErrAuthenticationFailed = errors.New("webhook authentication failed")
	ErrInvalidEvent         = errors.New("invalid webhook event")
	ErrReferenceConflict    = errors.New("conflicting webhook reference")
	ErrInvalidRecord        = errors.New("invalid stored webhook")
)

var providerPattern = regexp.MustCompile(`^[a-z0-9_-]{1,50}$`)
var eventTypePattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,50}$`)
var referencePattern = regexp.MustCompile(`^[!-~]{1,255}$`)

type VerifiedEvent struct {
	Provider             string
	EventType            string
	EventReference       string
	TransactionReference string
}

// Authenticator must verify the provider signature and extract
// metadata from the authenticated notification.
// Provider identity must come from trusted configuration.
type Authenticator func(
	payload []byte,
	signature string,
) (VerifiedEvent, error)

type eventStore interface {
	RecordAuthenticatedWebhook(
		context.Context,
		db.RecordAuthenticatedWebhookParams,
	) (db.WebhookEvent, error)

	GetWebhookEventByReference(
		context.Context,
		db.GetWebhookEventByReferenceParams,
	) (db.WebhookEvent, error)
}

type Service struct {
	store        eventStore
	authenticate Authenticator
}

type Result struct {
	Event    db.WebhookEvent
	Replayed bool
}

type eventMetadata struct {
	TransactionReference string `json:"transaction_reference"`
}

func NewService(
	queries *db.Queries,
	authenticate Authenticator,
) *Service {
	return &Service{
		store:        queries,
		authenticate: authenticate,
	}
}

func validateEvent(event VerifiedEvent) error {
	if !providerPattern.MatchString(event.Provider) ||
		!eventTypePattern.MatchString(event.EventType) ||
		!referencePattern.MatchString(event.EventReference) ||
		!referencePattern.MatchString(event.TransactionReference) {
		return ErrInvalidEvent
	}

	return nil
}

func (s *Service) Accept(
	ctx context.Context,
	payload []byte,
	signature string,
) (Result, error) {

	if s.authenticate == nil ||
		signature == "" ||
		len(payload) == 0 ||
		len(payload) > 1024*1024 {
		return Result{}, ErrAuthenticationFailed
	}

	verified, err := s.authenticate(payload, signature)
	if err != nil {
		return Result{}, ErrAuthenticationFailed
	}

	if err := validateEvent(verified); err != nil {
		return Result{}, err
	}

	metadata, err := json.Marshal(eventMetadata{
		TransactionReference: verified.TransactionReference,
	})

	if err != nil {
		return Result{}, err
	}

	event, err := s.store.RecordAuthenticatedWebhook(
		ctx,
		db.RecordAuthenticatedWebhookParams{
			Provider:       verified.Provider,
			EventType:      verified.EventType,
			EventReference: verified.EventReference,
			Payload:        metadata,
		},
	)

	if err == nil {
		if !validRecord(event) ||
			!matches(event, verified) ||
			event.Status != "pending" {
			return Result{}, ErrInvalidRecord
		}

		return Result{
			Event:    event,
			Replayed: false,
		}, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return Result{}, err
	}

	// The database rejected a duplicate reference.
	// Retrieve and compare the previously recorded event.
	existing, err := s.store.GetWebhookEventByReference(
		ctx,
		db.GetWebhookEventByReferenceParams{
			Provider:       verified.Provider,
			EventReference: verified.EventReference,
		},
	)

	if err != nil {
		return Result{}, err
	}

	if !validRecord(existing) {
		return Result{}, ErrInvalidRecord
	}

	if !matches(existing, verified) {
		return Result{}, ErrReferenceConflict
	}

	return Result{
		Event:    existing,
		Replayed: true,
	}, nil
}

func validRecord(event db.WebhookEvent) bool {
	return event.ID.Valid &&
		event.ID.Bytes != ([16]byte{}) &&
		event.SignatureVerified
}

func matches(
	stored db.WebhookEvent,
	verified VerifiedEvent,
) bool {

	var metadata eventMetadata

	if err := json.Unmarshal(stored.Payload, &metadata); err != nil {
		return false
	}

	return stored.Provider == verified.Provider &&
		stored.EventType == verified.EventType &&
		stored.EventReference == verified.EventReference &&
		metadata.TransactionReference == verified.TransactionReference
}
