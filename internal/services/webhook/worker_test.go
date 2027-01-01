package webhook

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

type workerTestProcessor func(
	context.Context,
) (ProcessingResult, error)

func (f workerTestProcessor) ProcessNext(
	ctx context.Context,
) (ProcessingResult, error) {
	return f(ctx)
}

// Constructor tests do not perform database operations.
type workerTestStore struct {
	processingStore
}

func validWorkerTestProcessor() *Processor {
	return &Processor{
		store:    &workerTestStore{},
		provider: "squad",
		process: func(
			context.Context,
			VerifiedEvent,
		) error {
			return nil
		},
	}
}

func TestWebhookWorkerConfiguration(t *testing.T) {

	tests := []struct {
		name     string
		interval time.Duration
		change   func(*Processor)
		valid    bool
	}{
		{
			name:     "minimum polling interval",
			interval: time.Second,
			valid:    true,
		},
		{
			name:     "default polling interval",
			interval: 5 * time.Second,
			valid:    true,
		},
		{
			name:     "maximum polling interval",
			interval: time.Minute,
			valid:    true,
		},
		{
			name:     "zero polling interval",
			interval: 0,
		},
		{
			name:     "negative polling interval",
			interval: -time.Second,
		},
		{
			name:     "polling interval too short",
			interval: 999 * time.Millisecond,
		},
		{
			name:     "polling interval too long",
			interval: 61 * time.Second,
		},
		{
			name:     "missing database store",
			interval: 5 * time.Second,
			change: func(p *Processor) {
				p.store = nil
			},
		},
		{
			name:     "missing processing callback",
			interval: 5 * time.Second,
			change: func(p *Processor) {
				p.process = nil
			},
		},
		{
			name:     "missing provider",
			interval: 5 * time.Second,
			change: func(p *Processor) {
				p.provider = ""
			},
		},
		{
			name:     "invalid provider",
			interval: 5 * time.Second,
			change: func(p *Processor) {
				p.provider = "invalid provider!"
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			processor := validWorkerTestProcessor()

			if tt.change != nil {
				tt.change(processor)
			}

			worker, err := NewWorker(
				processor,
				tt.interval,
				nil,
			)

			if tt.valid {
				if err != nil || worker == nil {
					t.Fatalf(
						"Valid configuration rejected: %v",
						err,
					)
				}

				if worker.pollInterval != tt.interval {
					t.Fatal("Polling interval changed")
				}

				return
			}

			if worker != nil ||
				!errors.Is(
					err,
					ErrInvalidWorkerConfiguration,
				) {

				t.Fatal("Unsafe configuration accepted")
			}
		})
	}

	t.Run("nil processor", func(t *testing.T) {

		worker, err := NewWorker(
			nil,
			5*time.Second,
			nil,
		)

		if worker != nil ||
			!errors.Is(err, ErrInvalidWorkerConfiguration) {

			t.Fatal("Nil processor accepted")
		}
	})
}

func TestWebhookWorkerBackoff(t *testing.T) {

	tests := []struct {
		name     string
		poll     time.Duration
		failures int
		expected time.Duration
	}{
		{
			"first failure",
			5 * time.Second, 1, 5 * time.Second,
		},
		{
			"second failure",
			5 * time.Second, 2, 10 * time.Second,
		},
		{
			"third failure",
			5 * time.Second, 3, 20 * time.Second,
		},
		{
			"fourth failure",
			5 * time.Second, 4, 40 * time.Second,
		},
		{
			"fifth failure capped",
			5 * time.Second, 5, time.Minute,
		},
		{
			"continued failures capped",
			5 * time.Second, 100, time.Minute,
		},
		{
			"minimum interval",
			time.Second, 1, time.Second,
		},
		{
			"maximum interval",
			time.Minute, 1, time.Minute,
		},
		{
			"large interval safely capped",
			45 * time.Second, 2, time.Minute,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			actual := workerErrorDelay(
				tt.poll,
				tt.failures,
			)

			if actual != tt.expected {
				t.Fatalf(
					"Expected %v, got %v",
					tt.expected,
					actual,
				)
			}
		})
	}
}

func TestWebhookWorkerInvalidRun(t *testing.T) {

	tests := []struct {
		name   string
		worker *Worker
	}{
		{
			"nil worker",
			nil,
		},
		{
			"missing processor",
			&Worker{
				pollInterval: time.Second,
			},
		},
		{
			"invalid interval",
			&Worker{
				processor: workerTestProcessor(
					func(context.Context) (
						ProcessingResult, error,
					) {
						return ProcessingResult{}, nil
					},
				),
				pollInterval: time.Millisecond,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			ctx, cancel := context.WithTimeout(
				context.Background(),
				time.Second,
			)
			defer cancel()

			err := tt.worker.Run(ctx)

			if !errors.Is(
				err,
				ErrInvalidWorkerConfiguration,
			) {
				t.Fatalf("Unexpected worker result: %v", err)
			}
		})
	}
}

func TestWebhookWorkerEventReporting(t *testing.T) {

	tests := []struct {
		name     string
		status   string
		reason   string
		review   bool
		expected string
	}{
		{
			"successful webhook",
			"processed", "", false,
			"Webhook processing completed",
		},
		{
			"settlement pending",
			"pending", "settlement_pending", false,
			"Settlement verification deferred",
		},
		{
			"ordinary retry",
			"pending", "retryable_processing_failure", false,
			"Webhook retry scheduled",
		},
		{
			"manual reconciliation",
			"failed", "payment_review_required", true,
			"Payment reconciliation required",
		},
		{
			"permanent failure",
			"failed", "permanent_processing_failure", false,
			"Webhook processing failed",
		},
		{
			"unexpected processing status",
			"unexpected", "", false,
			"Unexpected webhook processing state",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			ctx, cancel := context.WithTimeout(
				context.Background(),
				3*time.Second,
			)
			defer cancel()

			calls := 0
			var messages []string

			worker := &Worker{
				pollInterval: time.Second,
			}

			worker.processor = workerTestProcessor(
				func(workCtx context.Context) (
					ProcessingResult, error,
				) {
					calls++

					if calls > 1 {
						t.Fatal("Unexpected additional processing")
					}

					return ProcessingResult{
						Found: true,
						Event: db.WebhookEvent{
							Status:                 tt.status,
							ReconciliationRequired: tt.review,
							ErrorMessage: pgtype.Text{
								String: tt.reason,
								Valid:  tt.reason != "",
							},
							EventReference: "PRIVATE-REFERENCE",
							Payload: []byte(
								"PRIVATE-PAYLOAD",
							),
						},
					}, nil
				},
			)

			worker.report = func(message string) {
				messages = append(messages, message)

				if message == tt.expected {
					cancel()
				}
			}

			if err := worker.Run(ctx); err != nil {
				t.Fatal(err)
			}

			if calls != 1 {
				t.Fatalf("Expected one call, got %d", calls)
			}

			if len(messages) != 3 ||
				messages[0] != "Webhook worker started" ||
				messages[1] != tt.expected ||
				messages[2] != "Webhook worker stopped" {

				t.Fatalf(
					"Unexpected worker messages: %v",
					messages,
				)
			}

			combined := strings.Join(messages, " ")

			if strings.Contains(combined, "PRIVATE-REFERENCE") ||
				strings.Contains(combined, "PRIVATE-PAYLOAD") {

				t.Fatal("Worker exposed payment information")
			}
		})
	}
}

func TestWebhookWorkerErrorReporting(t *testing.T) {

	tests := []struct {
		name            string
		processingError error
		expected        string
	}{
		{
			"lost processing claim",
			ErrClaimLost,
			"Webhook processing claim lost",
		},
		{
			"wrapped lost claim",
			fmt.Errorf("internal: %w", ErrClaimLost),
			"Webhook processing claim lost",
		},
		{
			"invalid stored record",
			ErrInvalidRecord,
			"Invalid webhook processing record",
		},
		{
			"processing timeout",
			context.DeadlineExceeded,
			"Webhook processing operation timed out",
		},
		{
			"sensitive infrastructure error",
			errors.New("PRIVATE-DATABASE-CONNECTION"),
			"Webhook processing temporarily unavailable",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			ctx, cancel := context.WithTimeout(
				context.Background(),
				3*time.Second,
			)
			defer cancel()

			calls := 0
			var messages []string

			worker := &Worker{
				pollInterval: time.Second,
				processor: workerTestProcessor(
					func(context.Context) (
						ProcessingResult, error,
					) {
						calls++

						return ProcessingResult{},
							tt.processingError
					},
				),
				report: func(message string) {
					messages = append(messages, message)

					if message == tt.expected {
						cancel()
					}
				},
			}

			if err := worker.Run(ctx); err != nil {
				t.Fatal(err)
			}

			if calls != 1 {
				t.Fatalf("Expected one call, got %d", calls)
			}

			if len(messages) != 3 ||
				messages[1] != tt.expected {

				t.Fatalf(
					"Unexpected worker messages: %v",
					messages,
				)
			}

			if strings.Contains(
				strings.Join(messages, " "),
				"PRIVATE-DATABASE-CONNECTION",
			) {
				t.Fatal("Sensitive infrastructure error exposed")
			}
		})
	}
}

func TestWebhookWorkerCancelledBeforeStartup(t *testing.T) {

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	cancel()

	calls := 0

	worker := &Worker{
		pollInterval: time.Second,
		processor: workerTestProcessor(
			func(context.Context) (
				ProcessingResult, error,
			) {
				calls++
				return ProcessingResult{}, nil
			},
		),
	}

	if err := worker.Run(ctx); err != nil {
		t.Fatal(err)
	}

	if calls != 0 {
		t.Fatal("Cancelled worker processed a payment")
	}
}

func TestWebhookWorkerIdleShutdown(t *testing.T) {

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	defer cancel()

	entered := make(chan struct{})
	finished := make(chan error, 1)

	calls := 0

	worker := &Worker{
		pollInterval: time.Minute,
	}

	worker.processor = workerTestProcessor(
		func(context.Context) (
			ProcessingResult, error,
		) {

			calls++

			if calls == 1 {
				close(entered)
			}

			return ProcessingResult{}, nil
		},
	)

	go func() {
		finished <- worker.Run(ctx)
	}()

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("Worker did not start")
	}

	select {
	case err := <-finished:
		t.Fatalf("Worker stopped unexpectedly: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	cancel()

	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("Idle worker failed to stop promptly")
	}

	if calls != 1 {
		t.Fatal("Empty queue caused excessive polling")
	}
}

func TestWebhookWorkerOperationDeadline(t *testing.T) {

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	defer cancel()

	worker := &Worker{
		pollInterval: time.Second,
	}

	calls := 0

	worker.processor = workerTestProcessor(
		func(workCtx context.Context) (
			ProcessingResult, error,
		) {

			calls++

			deadline, ok := workCtx.Deadline()

			if !ok {
				t.Fatal("Missing processing deadline")
			}

			remaining := time.Until(deadline)

			if remaining <= 0 ||
				remaining > workerOperationTimeout {

				t.Fatalf(
					"Invalid processing deadline: %v",
					remaining,
				)
			}

			cancel()

			return ProcessingResult{}, nil
		},
	)

	if err := worker.Run(ctx); err != nil {
		t.Fatal(err)
	}

	if calls != 1 {
		t.Fatal("Incorrect operation count")
	}
}

func TestWebhookWorkerSequentialProcessing(t *testing.T) {

	ctx, cancel := context.WithTimeout(
		context.Background(),
		3*time.Second,
	)
	defer cancel()

	calls := 0
	completed := 0

	worker := &Worker{
		pollInterval: time.Minute,
	}

	worker.processor = workerTestProcessor(
		func(context.Context) (
			ProcessingResult, error,
		) {

			calls++

			if calls > 5 {
				t.Fatal("Unexpected processing call")
			}

			return ProcessingResult{
				Found: true,
				Event: db.WebhookEvent{
					Status: "processed",
				},
			}, nil
		},
	)

	worker.report = func(message string) {

		if message == "Webhook processing completed" {
			completed++

			if completed == 5 {
				cancel()
			}
		}
	}

	if err := worker.Run(ctx); err != nil {
		t.Fatal(err)
	}

	if calls != 5 || completed != 5 {
		t.Fatalf(
			"Expected five completed events, got %d calls and %d completions",
			calls,
			completed,
		)
	}
}

func TestWebhookWorkerActiveShutdown(t *testing.T) {

	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	defer cancel()

	entered := make(chan struct{})
	finished := make(chan error, 1)

	worker := &Worker{
		pollInterval: time.Second,
	}

	worker.processor = workerTestProcessor(
		func(workCtx context.Context) (
			ProcessingResult, error,
		) {

			close(entered)

			<-workCtx.Done()

			return ProcessingResult{}, workCtx.Err()
		},
	)

	go func() {
		finished <- worker.Run(ctx)
	}()

	select {
	case <-entered:
		cancel()

	case <-time.After(3 * time.Second):
		t.Fatal("Processing operation did not start")
	}

	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("Active operation ignored worker cancellation")
	}
}

func TestWebhookWorkerInfrastructureRecovery(t *testing.T) {

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	calls := 0
	var failedAt time.Time
	var recoveredAt time.Time

	worker := &Worker{
		pollInterval: time.Second,
	}

	worker.processor = workerTestProcessor(
		func(context.Context) (
			ProcessingResult, error,
		) {

			calls++

			switch calls {

			case 1:
				failedAt = time.Now()

				return ProcessingResult{},
					errors.New("temporary infrastructure failure")

			case 2:
				recoveredAt = time.Now()

				return ProcessingResult{
					Found: true,
					Event: db.WebhookEvent{
						Status: "processed",
					},
				}, nil

			default:
				t.Fatal("Unexpected processing call")
				return ProcessingResult{}, nil
			}
		},
	)

	worker.report = func(message string) {

		if message == "Webhook processing completed" {
			cancel()
		}
	}

	if err := worker.Run(ctx); err != nil {
		t.Fatal(err)
	}

	if calls != 2 || recoveredAt.IsZero() {
		t.Fatal("Worker failed to recover")
	}

	if recoveredAt.Sub(failedAt) < time.Second {
		t.Fatal("Worker retried before its backoff elapsed")
	}
}
