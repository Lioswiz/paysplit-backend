package webhook

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"
	"paysplit/internal/services/incomeevent"
	"paysplit/internal/services/salaryexecution"
)

func TestSquadSalaryConfiguration(t *testing.T) {

	client := new(squad.Client)
	income := new(incomeevent.Service)
	salary := new(salaryexecution.Service)

	tests := []struct {
		name    string
		enabled bool
		client  *squad.Client
		unit    squad.VirtualAmountUnit
		income  *incomeevent.Service
		salary  *salaryexecution.Service
		valid   bool
	}{
		{
			"disabled automatic execution",
			false, client, squad.AmountUnitNaira,
			income, salary, false,
		},
		{
			"missing provider client",
			true, nil, squad.AmountUnitNaira,
			income, salary, false,
		},
		{
			"missing income service",
			true, client, squad.AmountUnitNaira,
			nil, salary, false,
		},
		{
			"missing salary service",
			true, client, squad.AmountUnitNaira,
			income, nil, false,
		},
		{
			"missing amount unit",
			true, client, "",
			income, salary, false,
		},
		{
			"unsupported amount unit",
			true, client, "invalid",
			income, salary, false,
		},
		{
			"valid naira configuration",
			true, client, squad.AmountUnitNaira,
			income, salary, true,
		},
		{
			"valid kobo configuration",
			true, client, squad.AmountUnitKobo,
			income, salary, true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			process, err := NewSquadSalaryProcess(
				tt.enabled,
				tt.client,
				tt.unit,
				tt.income,
				tt.salary,
			)

			if tt.valid {
				if err != nil || process == nil {
					t.Fatalf("Valid configuration rejected: %v", err)
				}
				return
			}

			if process != nil ||
				!errors.Is(err, ErrProcessingUnavailable) {
				t.Fatalf("Unsafe configuration accepted: %v", err)
			}
		})
	}
}

func TestSquadSalaryProcess(t *testing.T) {

	id := func(n byte) pgtype.UUID {
		return pgtype.UUID{
			Valid: true,
			Bytes: [16]byte{n},
		}
	}

	now := time.Now().UTC()

	const reference = "REFTEST123"

	tests := []string{
		"successful wallet execution",
		"pending beneficiary transfers",
		"identical automatic replay",
		"previous manual execution",
		"wrong provider",
		"unsupported event type",
		"conflicting event reference",
		"pending settlement",
		"frozen payment",
		"uncertain settlement",
		"conflicting payment",
		"ambiguous collection ownership",
		"incorrect payment amount",
		"unconfirmed income",
		"unsettled income",
		"live income rejected",
		"incorrect net amount",
		"incorrect payment reference",
		"missing income owner",
		"future settlement",
		"ineligible customer",
		"unavailable salary cycle",
		"unavailable destination",
		"execution conflict",
		"incorrect execution owner",
		"incorrect execution income",
		"incorrect execution total",
		"excess allocation",
		"negative allocation",
		"invalid idempotency key",
		"failed execution",
		"unexpected manual execution",
		"cancelled before ingestion",
		"cancelled after ingestion",
		"retry after income confirmation",
	}

	for _, name := range tests {
		t.Run(name, func(t *testing.T) {

			ctx, cancel := context.WithCancel(
				context.Background(),
			)
			defer cancel()

			event := VerifiedEvent{
				Provider:             "squad",
				EventType:            SquadVirtualAccountNotification,
				EventReference:       reference,
				TransactionReference: reference,
			}

			income := db.IncomeEvent{
				ID:                  id(1),
				UserID:              id(2),
				CollectionAccountID: id(3),
				Provider:            "squad",
				ProviderReference:   reference,
				Environment:         "sandbox",
				Currency:            "NGN",
				Status:              "confirmed",
				SettlementStatus:    "settled",
				AmountKobo:          60010000,
				FeeKobo:             10000,
				NetAmountKobo:       60000000,

				ReceivedAt: pgtype.Timestamptz{
					Valid: true,
					Time:  now.Add(-2 * time.Hour),
				},

				SettledAt: pgtype.Timestamptz{
					Valid: true,
					Time:  now.Add(-time.Hour),
				},
			}

			execution := db.SplitExecution{
				ID:                  id(4),
				UserID:              id(2),
				PayCycleID:          id(5),
				IncomeEventID:       id(1),
				IdempotencyKey:      "salary:01000000-0000-0000-0000-000000000000",
				TriggerType:         "automatic",
				TotalAmountKobo:     60000000,
				AllocatedAmountKobo: 22000000,
				Status:              "completed",
			}

			var ingestionErr error
			var executionErr error
			var expectedErr error

			replayed := false

			expectedIngestionCalls := 1
			expectedExecutionCalls := 1

			switch name {

			case "successful wallet execution":

			case "pending beneficiary transfers":
				execution.Status = "processing"

			case "identical automatic replay":
				replayed = true

			case "previous manual execution":
				execution.TriggerType = "manual"
				replayed = true

			case "wrong provider":
				event.Provider = "other"
				expectedIngestionCalls = 0
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "unsupported event type":
				event.EventType = "unsupported"
				expectedIngestionCalls = 0
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "conflicting event reference":
				event.EventReference = "REFOTHER"
				expectedIngestionCalls = 0
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "pending settlement":
				ingestionErr = squad.ErrSettlementPending
				expectedExecutionCalls = 0
				expectedErr = ingestionErr

			case "frozen payment":
				ingestionErr = squad.ErrFrozenPayment
				expectedExecutionCalls = 0
				expectedErr = ingestionErr

			case "uncertain settlement":
				ingestionErr = squad.ErrSettlementUncertain
				expectedExecutionCalls = 0
				expectedErr = ingestionErr

			case "conflicting payment":
				ingestionErr = incomeevent.ErrIdempotencyConflict
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "ambiguous collection ownership":
				ingestionErr = incomeevent.ErrAmbiguousCollectionOwnership
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "incorrect payment amount":
				ingestionErr = squad.ErrAmountMismatch
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "unconfirmed income":
				income.Status = "pending"
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "unsettled income":
				income.SettlementStatus = "pending"
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "live income rejected":
				income.Environment = "live"
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "incorrect net amount":
				income.NetAmountKobo++
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "incorrect payment reference":
				income.ProviderReference = "REFOTHER"
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "missing income owner":
				income.UserID = pgtype.UUID{}
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "future settlement":
				income.SettledAt.Time = now.Add(time.Hour)
				expectedExecutionCalls = 0
				expectedErr = ErrPermanentProcessing

			case "ineligible customer":
				executionErr = salaryexecution.ErrNotEligible
				expectedErr = executionErr

			case "unavailable salary cycle":
				executionErr = salaryexecution.ErrCycleUnavailable
				expectedErr = executionErr

			case "unavailable destination":
				executionErr = salaryexecution.ErrDestinationUnavailable
				expectedErr = executionErr

			case "execution conflict":
				executionErr = salaryexecution.ErrExecutionConflict
				expectedErr = ErrPermanentProcessing

			case "incorrect execution owner":
				execution.UserID = id(9)
				expectedErr = ErrPermanentProcessing

			case "incorrect execution income":
				execution.IncomeEventID = id(9)
				expectedErr = ErrPermanentProcessing

			case "incorrect execution total":
				execution.TotalAmountKobo++
				expectedErr = ErrPermanentProcessing

			case "excess allocation":
				execution.AllocatedAmountKobo = 60000001
				expectedErr = ErrPermanentProcessing

			case "negative allocation":
				execution.AllocatedAmountKobo = -1
				expectedErr = ErrPermanentProcessing

			case "invalid idempotency key":
				execution.IdempotencyKey = "incorrect"
				expectedErr = ErrPermanentProcessing

			case "failed execution":
				execution.Status = "failed"
				expectedErr = ErrPermanentProcessing

			case "unexpected manual execution":
				execution.TriggerType = "manual"
				expectedErr = ErrPermanentProcessing

			case "cancelled before ingestion":
				cancel()
				expectedIngestionCalls = 0
				expectedExecutionCalls = 0
				expectedErr = context.Canceled

			case "cancelled after ingestion":
				expectedExecutionCalls = 0
				expectedErr = context.Canceled

			case "retry after income confirmation":
				expectedIngestionCalls = 2
				expectedExecutionCalls = 2

			default:
				t.Fatal("Unknown test case")
			}

			ingestionCalls := 0
			executionCalls := 0

			temporaryFailure := errors.New(
				"temporary execution failure",
			)

			process := squadSalaryProcess(

				func(
					workCtx context.Context,
					ref string,
				) (incomeevent.RecordResult, error) {

					ingestionCalls++

					if workCtx != ctx || ref != reference {
						t.Fatal("Incorrect ingestion arguments")
					}

					if name == "cancelled after ingestion" {
						cancel()
					}

					return incomeevent.RecordResult{
						Event:    income,
						Replayed: replayed || ingestionCalls > 1,
					}, ingestionErr
				},

				func(
					workCtx context.Context,
					userID pgtype.UUID,
					incomeID pgtype.UUID,
					trigger string,
				) (salaryexecution.Result, error) {

					executionCalls++

					if workCtx != ctx ||
						userID != id(2) ||
						incomeID != id(1) ||
						trigger != "automatic" {

						t.Fatal("Incorrect salary execution arguments")
					}

					if name == "retry after income confirmation" &&
						executionCalls == 1 {

						return salaryexecution.Result{},
							temporaryFailure
					}

					return salaryexecution.Result{
						Execution: execution,
						Replayed:  replayed,
					}, executionErr
				},
			)

			if name == "retry after income confirmation" {

				err := process(ctx, event)

				if !errors.Is(err, temporaryFailure) {
					t.Fatalf("Expected temporary failure, got %v", err)
				}
			}

			err := process(ctx, event)

			if !errors.Is(err, expectedErr) {
				t.Fatalf(
					"Expected %v, got %v",
					expectedErr,
					err,
				)
			}

			if errors.Is(err, ErrPermanentProcessing) !=
				(expectedErr == ErrPermanentProcessing) {

				t.Fatal("Incorrect retry classification")
			}

			if ingestionCalls != expectedIngestionCalls {
				t.Fatalf(
					"Expected %d ingestion calls, got %d",
					expectedIngestionCalls,
					ingestionCalls,
				)
			}

			if executionCalls != expectedExecutionCalls {
				t.Fatalf(
					"Expected %d execution calls, got %d",
					expectedExecutionCalls,
					executionCalls,
				)
			}
		})
	}
}
