package webhook

import (
	"context"
	"errors"
	"time"
)

var ErrInvalidWorkerConfiguration = errors.New(
	"invalid webhook worker configuration",
)

const (
	minWorkerPollInterval  = time.Second
	maxWorkerPollInterval  = time.Minute
	maxWorkerErrorDelay    = time.Minute
	workerOperationTimeout = 90 * time.Second
)

type workerProcessor interface {
	ProcessNext(
		context.Context,
	) (ProcessingResult, error)
}

type Worker struct {
	processor    workerProcessor
	pollInterval time.Duration
	report       func(string)
}

func NewWorker(
	processor *Processor,
	pollInterval time.Duration,
	report func(string),
) (*Worker, error) {

	if processor == nil ||
		processor.store == nil ||
		processor.process == nil ||
		!providerPattern.MatchString(processor.provider) ||
		pollInterval < minWorkerPollInterval ||
		pollInterval > maxWorkerPollInterval {

		return nil, ErrInvalidWorkerConfiguration
	}

	return &Worker{
		processor:    processor,
		pollInterval: pollInterval,
		report:       report,
	}, nil
}

func (w *Worker) log(message string) {
	if w.report != nil {
		w.report(message)
	}
}

func workerErrorDelay(
	pollInterval time.Duration,
	failures int,
) time.Duration {

	delay := pollInterval

	for i := 1; i < failures; i++ {

		if delay >= maxWorkerErrorDelay/2 {
			return maxWorkerErrorDelay
		}

		delay *= 2
	}

	if delay > maxWorkerErrorDelay {
		return maxWorkerErrorDelay
	}

	return delay
}

func waitForWorker(
	ctx context.Context,
	delay time.Duration,
) bool {

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false

	case <-timer.C:
		return ctx.Err() == nil
	}
}

// Run processes authenticated webhook events sequentially.
// The underlying processor owns claims, retries and recovery.
func (w *Worker) Run(ctx context.Context) error {

	if w == nil ||
		w.processor == nil ||
		w.pollInterval < minWorkerPollInterval ||
		w.pollInterval > maxWorkerPollInterval {

		return ErrInvalidWorkerConfiguration
	}

	w.log("Webhook worker started")

	defer w.log("Webhook worker stopped")

	failures := 0

	for {

		if ctx.Err() != nil {
			return nil
		}

		operationCtx, cancel := context.WithTimeout(
			ctx,
			workerOperationTimeout,
		)

		result, err := w.processor.ProcessNext(
			operationCtx,
		)

		cancel()

		if ctx.Err() != nil {
			return nil
		}

		if err != nil {

			if failures < 10 {
				failures++
			}

			switch {

			case errors.Is(err, ErrClaimLost):
				w.log("Webhook processing claim lost")

			case errors.Is(err, ErrInvalidRecord):
				w.log("Invalid webhook processing record")

			case errors.Is(err, context.DeadlineExceeded):
				w.log("Webhook processing operation timed out")

			default:
				w.log("Webhook processing temporarily unavailable")
			}

			delay := workerErrorDelay(
				w.pollInterval,
				failures,
			)

			if !waitForWorker(ctx, delay) {
				return nil
			}

			continue
		}

		failures = 0

		if !result.Found {

			if !waitForWorker(
				ctx,
				w.pollInterval,
			) {
				return nil
			}

			continue
		}

		switch result.Event.Status {

		case "processed":
			w.log("Webhook processing completed")

		case "pending":

			if result.Event.ErrorMessage.Valid &&
				result.Event.ErrorMessage.String ==
					"settlement_pending" {

				w.log("Settlement verification deferred")

			} else {
				w.log("Webhook retry scheduled")
			}

		case "failed":

			if result.Event.ReconciliationRequired {
				w.log("Payment reconciliation required")
			} else {
				w.log("Webhook processing failed")
			}

		default:

			w.log("Unexpected webhook processing state")

			if !waitForWorker(
				ctx,
				w.pollInterval,
			) {
				return nil
			}
		}
	}
}
