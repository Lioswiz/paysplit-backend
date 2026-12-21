package webhook

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"paysplit/internal/integrations/squad"
	"paysplit/internal/services/incomeevent"
	"paysplit/internal/services/salaryexecution"
)

type squadSalaryIngest func(
	context.Context,
	string,
) (incomeevent.RecordResult, error)

type squadSalaryExecute func(
	context.Context,
	pgtype.UUID,
	pgtype.UUID,
	string,
) (salaryexecution.Result, error)

// NewSquadSalaryProcess creates a sandbox-only callback.
// Do not start a processor when automatic execution is disabled.
func NewSquadSalaryProcess(
	enabled bool,
	client *squad.Client,
	unit squad.VirtualAmountUnit,
	income *incomeevent.Service,
	salary *salaryexecution.Service,
) (ProcessFunc, error) {

	if !enabled ||
		client == nil ||
		income == nil ||
		salary == nil ||
		(unit != squad.AmountUnitNaira &&
			unit != squad.AmountUnitKobo) {

		return nil, ErrProcessingUnavailable
	}

	return squadSalaryProcess(
		func(
			ctx context.Context,
			reference string,
		) (incomeevent.RecordResult, error) {

			return income.IngestVerifiedSquadIncome(
				ctx,
				client,
				reference,
				unit,
			)
		},
		salary.Execute,
	), nil
}

func squadSalaryID(id pgtype.UUID) bool {
	return id.Valid && id.Bytes != ([16]byte{})
}

func squadSalaryProcess(
	ingest squadSalaryIngest,
	execute squadSalaryExecute,
) ProcessFunc {

	return func(
		ctx context.Context,
		event VerifiedEvent,
	) error {

		if err := ctx.Err(); err != nil {
			return err
		}

		if validateEvent(event) != nil ||
			event.Provider != "squad" ||
			event.EventType != SquadVirtualAccountNotification ||
			event.EventReference != event.TransactionReference {

			return ErrPermanentProcessing
		}

		recorded, err := ingest(
			ctx,
			event.TransactionReference,
		)

		if err != nil {
			switch {
			case errors.Is(err, incomeevent.ErrIdempotencyConflict),
				errors.Is(err, incomeevent.ErrAmbiguousCollectionOwnership),
				errors.Is(err, incomeevent.ErrInvalidRecord),
				errors.Is(err, squad.ErrAmountMismatch):

				return fmt.Errorf(
					"%w: %w",
					ErrPermanentProcessing,
					err,
				)

			default:
				return err
			}
		}

		income := recorded.Event

		if !squadSalaryID(income.ID) ||
			!squadSalaryID(income.UserID) ||
			!squadSalaryID(income.CollectionAccountID) ||
			income.Provider != "squad" ||
			income.ProviderReference != event.TransactionReference ||
			income.Environment != "sandbox" ||
			income.Currency != "NGN" ||
			income.Status != "confirmed" ||
			income.SettlementStatus != "settled" ||
			!income.ReceivedAt.Valid ||
			income.ReceivedAt.Time.IsZero() ||
			!income.SettledAt.Valid ||
			income.SettledAt.Time.Before(income.ReceivedAt.Time) ||
			income.SettledAt.Time.After(time.Now()) ||
			income.AmountKobo <= 0 ||
			income.FeeKobo < 0 ||
			income.FeeKobo >= income.AmountKobo ||
			income.NetAmountKobo != income.AmountKobo-income.FeeKobo {

			return fmt.Errorf(
				"%w: inconsistent verified income",
				ErrPermanentProcessing,
			)
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		// Income ingestion and execution commit separately.
		// A replayed income may still require its first execution.
		// Execute provides execution-level duplicate protection.

		result, err := execute(
			ctx,
			income.UserID,
			income.ID,
			"automatic",
		)

		if err != nil {
			if errors.Is(err, salaryexecution.ErrExecutionConflict) ||
				errors.Is(err, salaryexecution.ErrInvalidRequest) {

				return fmt.Errorf(
					"%w: %w",
					ErrPermanentProcessing,
					err,
				)
			}

			return err
		}

		execution := result.Execution

		b := income.ID.Bytes

		expectedKey := fmt.Sprintf(
			"salary:%x-%x-%x-%x-%x",
			b[:4],
			b[4:6],
			b[6:8],
			b[8:10],
			b[10:],
		)

		// A previous manual execution can satisfy this event.
		// Processing may mean beneficiary transfers remain pending.

		if !squadSalaryID(execution.ID) ||
			!squadSalaryID(execution.PayCycleID) ||
			execution.UserID != income.UserID ||
			execution.IncomeEventID != income.ID ||
			execution.IdempotencyKey != expectedKey ||
			execution.TotalAmountKobo != income.NetAmountKobo ||
			execution.AllocatedAmountKobo < 0 ||
			execution.AllocatedAmountKobo > income.NetAmountKobo ||
			(execution.TriggerType != "automatic" &&
				!(result.Replayed &&
					execution.TriggerType == "manual")) ||
			(execution.Status != "processing" &&
				execution.Status != "completed") {

			return fmt.Errorf(
				"%w: inconsistent salary execution",
				ErrPermanentProcessing,
			)
		}

		return nil
	}
}
