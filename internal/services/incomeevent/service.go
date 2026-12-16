package incomeevent

import (
	"context"
	"errors"
	"regexp"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalidPayment      = errors.New("invalid income payment")
	ErrAccountUnavailable  = errors.New("collection account unavailable")
	ErrIdempotencyConflict = errors.New("conflicting payment reference")
	ErrInvalidRecord       = errors.New("invalid stored income event")
)

var providerPattern = regexp.MustCompile(`^[a-z0-9_-]{1,50}$`)
var referencePattern = regexp.MustCompile(`^[!-~]{1,255}$`)

type RecordRequest struct {
	UserID              pgtype.UUID
	CollectionAccountID pgtype.UUID
	Provider            string
	ProviderReference   string
	AmountKobo          int64
	FeeKobo             int64
	Currency            string
	ReceivedAt          time.Time
}

type RecordResult struct {
	Event    db.IncomeEvent
	Replayed bool
}

type incomeStore interface {
	LockUserCollectionAccount(
		context.Context,
		pgtype.UUID,
	) (db.CollectionAccount, error)

	CreatePendingIncomeEvent(
		context.Context,
		db.CreatePendingIncomeEventParams,
	) (db.IncomeEvent, error)

	GetIncomeEventByProviderReference(
		context.Context,
		db.GetIncomeEventByProviderReferenceParams,
	) (db.IncomeEvent, error)
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func validUUID(id pgtype.UUID) bool {
	return id.Valid && id.Bytes != ([16]byte{})
}

func Validate(req RecordRequest) error {
	if !validUUID(req.UserID) ||
		!validUUID(req.CollectionAccountID) {
		return ErrInvalidPayment
	}

	if !providerPattern.MatchString(req.Provider) ||
		!referencePattern.MatchString(req.ProviderReference) {
		return ErrInvalidPayment
	}

	if req.Currency != "NGN" ||
		req.AmountKobo <= 0 ||
		req.FeeKobo < 0 ||
		req.FeeKobo > req.AmountKobo ||
		req.ReceivedAt.IsZero() {
		return ErrInvalidPayment
	}

	return nil
}

// RecordPending is for trusted internal payment integrations.
// Never expose it directly to an unverified client request.
func (s *Service) RecordPending(
	ctx context.Context,
	req RecordRequest,
) (RecordResult, error) {
	if err := Validate(req); err != nil {
		return RecordResult{}, err
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})

	if err != nil {
		return RecordResult{}, err
	}

	defer func() {
		cleanup, cancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()

	result, err := recordPending(
		ctx,
		db.New(tx),
		req,
	)

	if err != nil {
		return RecordResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return RecordResult{}, err
	}

	return result, nil
}

func recordPending(
	ctx context.Context,
	store incomeStore,
	req RecordRequest,
) (RecordResult, error) {
	if err := Validate(req); err != nil {
		return RecordResult{}, err
	}

	req.ReceivedAt = req.ReceivedAt.UTC().Truncate(time.Microsecond)

	account, err := store.LockUserCollectionAccount(
		ctx,
		req.UserID,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return RecordResult{}, ErrAccountUnavailable
	}

	if err != nil {
		return RecordResult{}, err
	}

	if account.ID != req.CollectionAccountID ||
		account.UserID != req.UserID ||
		account.Provider != req.Provider ||
		account.Environment != "sandbox" ||
		account.Currency != "NGN" {
		return RecordResult{}, ErrAccountUnavailable
	}

	lookup := db.GetIncomeEventByProviderReferenceParams{
		Provider:          req.Provider,
		ProviderReference: req.ProviderReference,
	}

	existing, err := store.GetIncomeEventByProviderReference(
		ctx,
		lookup,
	)

	if err == nil {
		return replay(existing, req)
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return RecordResult{}, err
	}

	if account.Status != "active" {
		return RecordResult{}, ErrAccountUnavailable
	}

	event, err := store.CreatePendingIncomeEvent(
		ctx,
		db.CreatePendingIncomeEventParams{
			UserID:              req.UserID,
			CollectionAccountID: req.CollectionAccountID,
			Provider:            req.Provider,
			ProviderReference:   req.ProviderReference,
			AmountKobo:          req.AmountKobo,
			FeeKobo:             req.FeeKobo,
			ReceivedAt: pgtype.Timestamptz{
				Time:  req.ReceivedAt,
				Valid: true,
			},
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		// Another transaction may have inserted this reference.
		// Read it again under READ COMMITTED.
		existing, err = store.GetIncomeEventByProviderReference(
			ctx,
			lookup,
		)

		if errors.Is(err, pgx.ErrNoRows) {
			return RecordResult{}, ErrAccountUnavailable
		}

		if err != nil {
			return RecordResult{}, err
		}

		return replay(existing, req)
	}

	if err != nil {
		return RecordResult{}, err
	}

	if !matches(event, req) ||
		!validUUID(event.ID) ||
		event.Status != "pending" ||
		event.SettlementStatus != "pending" ||
		event.SettledAt.Valid {
		return RecordResult{}, ErrInvalidRecord
	}

	return RecordResult{
		Event:    event,
		Replayed: false,
	}, nil
}

func matches(event db.IncomeEvent, req RecordRequest) bool {
	return event.UserID == req.UserID &&
		event.CollectionAccountID == req.CollectionAccountID &&
		event.Provider == req.Provider &&
		event.ProviderReference == req.ProviderReference &&
		event.AmountKobo == req.AmountKobo &&
		event.FeeKobo == req.FeeKobo &&
		event.NetAmountKobo == req.AmountKobo-req.FeeKobo &&
		event.Currency == req.Currency &&
		event.Environment == "sandbox" &&
		event.ReceivedAt.Valid &&
		event.ReceivedAt.Time.Equal(req.ReceivedAt)
}

func replay(
	event db.IncomeEvent,
	req RecordRequest,
) (RecordResult, error) {
	if !matches(event, req) {
		return RecordResult{}, ErrIdempotencyConflict
	}

	if !validUUID(event.ID) {
		return RecordResult{}, ErrInvalidRecord
	}

	return RecordResult{
		Event:    event,
		Replayed: true,
	}, nil
}
