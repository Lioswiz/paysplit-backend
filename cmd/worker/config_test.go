package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"paysplit/internal/integrations/squad"
)

func validWorkerEnvironment() map[string]string {

	return map[string]string{
		"ENABLE_AUTOMATIC_SALARY_EXECUTION": "1",
		"ENABLE_SQUAD_WEBHOOKS":             "1",
		"SQUAD_MODE":                        "sandbox",
		"SQUAD_WEBHOOK_VERSION":             "v2",
		"DATABASE_URL":                      "postgres://synthetic-test.invalid/test",
		"SQUAD_BASE_URL":                    squad.SandboxBaseURL,
		"SQUAD_SECRET_KEY":                  "sandbox_sk_synthetic_test",
		"SQUAD_VIRTUAL_AMOUNT_UNIT":         "naira",
		"WEBHOOK_WORKER_POLL_SECONDS":       "5",
	}
}

func TestWorkerConfiguration(t *testing.T) {

	tests := []struct {
		name     string
		key      string
		value    string
		expected error
		interval time.Duration
		unit     squad.VirtualAmountUnit
	}{
		{
			name:     "valid sandbox configuration",
			interval: 5 * time.Second,
			unit:     squad.AmountUnitNaira,
		},
		{
			name:     "valid kobo configuration",
			key:      "SQUAD_VIRTUAL_AMOUNT_UNIT",
			value:    "kobo",
			interval: 5 * time.Second,
			unit:     squad.AmountUnitKobo,
		},
		{
			name:     "automatic execution disabled",
			key:      "ENABLE_AUTOMATIC_SALARY_EXECUTION",
			value:    "0",
			expected: errWorkerDisabled,
		},
		{
			name:     "automatic execution flag missing",
			key:      "ENABLE_AUTOMATIC_SALARY_EXECUTION",
			value:    "",
			expected: errWorkerDisabled,
		},
		{
			name:     "invalid automatic execution flag",
			key:      "ENABLE_AUTOMATIC_SALARY_EXECUTION",
			value:    "true",
			expected: errWorkerConfiguration,
		},
		{
			name:     "invalid numeric activation flag",
			key:      "ENABLE_AUTOMATIC_SALARY_EXECUTION",
			value:    "2",
			expected: errWorkerConfiguration,
		},
		{
			name:     "webhook processing disabled",
			key:      "ENABLE_SQUAD_WEBHOOKS",
			value:    "0",
			expected: errWorkerConfiguration,
		},
		{
			name:     "webhook processing missing",
			key:      "ENABLE_SQUAD_WEBHOOKS",
			value:    "",
			expected: errWorkerConfiguration,
		},
		{
			name:     "live mode rejected",
			key:      "SQUAD_MODE",
			value:    "live",
			expected: errWorkerConfiguration,
		},
		{
			name:     "production mode rejected",
			key:      "SQUAD_MODE",
			value:    "production",
			expected: errWorkerConfiguration,
		},
		{
			name:     "missing provider mode",
			key:      "SQUAD_MODE",
			value:    "",
			expected: errWorkerConfiguration,
		},
		{
			name:     "unsupported webhook v1",
			key:      "SQUAD_WEBHOOK_VERSION",
			value:    "v1",
			expected: errWorkerConfiguration,
		},
		{
			name:     "unsupported webhook v3",
			key:      "SQUAD_WEBHOOK_VERSION",
			value:    "v3",
			expected: errWorkerConfiguration,
		},
		{
			name:     "missing webhook version",
			key:      "SQUAD_WEBHOOK_VERSION",
			value:    "",
			expected: errWorkerConfiguration,
		},
		{
			name:     "missing database URL",
			key:      "DATABASE_URL",
			value:    "",
			expected: errWorkerConfiguration,
		},
		{
			name:     "blank database URL",
			key:      "DATABASE_URL",
			value:    "   ",
			expected: errWorkerConfiguration,
		},
		{
			name:     "missing provider URL",
			key:      "SQUAD_BASE_URL",
			value:    "",
			expected: errWorkerConfiguration,
		},
		{
			name:     "unapproved provider URL",
			key:      "SQUAD_BASE_URL",
			value:    "https://example.invalid",
			expected: errWorkerConfiguration,
		},
		{
			name:     "insecure HTTP URL",
			key:      "SQUAD_BASE_URL",
			value:    "http://sandbox-api-d.squadco.com",
			expected: errWorkerConfiguration,
		},
		{
			name:     "provider URL with unexpected path",
			key:      "SQUAD_BASE_URL",
			value:    squad.SandboxBaseURL + "/unexpected",
			expected: errWorkerConfiguration,
		},
		{
			name:     "sandbox URL with trailing slash",
			key:      "SQUAD_BASE_URL",
			value:    squad.SandboxBaseURL + "/",
			interval: 5 * time.Second,
			unit:     squad.AmountUnitNaira,
		},
		{
			name:     "missing provider secret",
			key:      "SQUAD_SECRET_KEY",
			value:    "",
			expected: errWorkerConfiguration,
		},
		{
			name:     "live provider secret rejected",
			key:      "SQUAD_SECRET_KEY",
			value:    "live_sk_synthetic_test",
			expected: errWorkerConfiguration,
		},
		{
			name:     "empty sandbox secret rejected",
			key:      "SQUAD_SECRET_KEY",
			value:    "sandbox_sk_",
			expected: errWorkerConfiguration,
		},
		{
			name:     "leading secret whitespace rejected",
			key:      "SQUAD_SECRET_KEY",
			value:    " sandbox_sk_synthetic_test",
			expected: errWorkerConfiguration,
		},
		{
			name:     "trailing secret whitespace rejected",
			key:      "SQUAD_SECRET_KEY",
			value:    "sandbox_sk_synthetic_test ",
			expected: errWorkerConfiguration,
		},
		{
			name:     "missing amount unit",
			key:      "SQUAD_VIRTUAL_AMOUNT_UNIT",
			value:    "",
			expected: errWorkerConfiguration,
		},
		{
			name:     "unsupported amount unit",
			key:      "SQUAD_VIRTUAL_AMOUNT_UNIT",
			value:    "dollars",
			expected: errWorkerConfiguration,
		},
		{
			name:     "ambiguous amount unit",
			key:      "SQUAD_VIRTUAL_AMOUNT_UNIT",
			value:    "auto",
			expected: errWorkerConfiguration,
		},
		{
			name:     "default polling interval",
			key:      "WEBHOOK_WORKER_POLL_SECONDS",
			value:    "",
			interval: 5 * time.Second,
			unit:     squad.AmountUnitNaira,
		},
		{
			name:     "minimum polling interval",
			key:      "WEBHOOK_WORKER_POLL_SECONDS",
			value:    "1",
			interval: time.Second,
			unit:     squad.AmountUnitNaira,
		},
		{
			name:     "maximum polling interval",
			key:      "WEBHOOK_WORKER_POLL_SECONDS",
			value:    "60",
			interval: time.Minute,
			unit:     squad.AmountUnitNaira,
		},
		{
			name:     "zero polling interval",
			key:      "WEBHOOK_WORKER_POLL_SECONDS",
			value:    "0",
			expected: errWorkerConfiguration,
		},
		{
			name:     "negative polling interval",
			key:      "WEBHOOK_WORKER_POLL_SECONDS",
			value:    "-1",
			expected: errWorkerConfiguration,
		},
		{
			name:     "excessive polling interval",
			key:      "WEBHOOK_WORKER_POLL_SECONDS",
			value:    "61",
			expected: errWorkerConfiguration,
		},
		{
			name:     "invalid polling interval",
			key:      "WEBHOOK_WORKER_POLL_SECONDS",
			value:    "five",
			expected: errWorkerConfiguration,
		},
		{
			name:     "fractional polling interval",
			key:      "WEBHOOK_WORKER_POLL_SECONDS",
			value:    "1.5",
			expected: errWorkerConfiguration,
		},
		{
			name:     "overflow polling interval",
			key:      "WEBHOOK_WORKER_POLL_SECONDS",
			value:    "9999999999999999999999999",
			expected: errWorkerConfiguration,
		},
		{
			name:     "manual execution remains independent",
			key:      "ENABLE_SANDBOX_SALARY_EXECUTION",
			value:    "0",
			interval: 5 * time.Second,
			unit:     squad.AmountUnitNaira,
		},
	}

	for _, tt := range tests {

		t.Run(tt.name, func(t *testing.T) {

			env := validWorkerEnvironment()

			if tt.key != "" {
				env[tt.key] = tt.value
			}

			cfg, err := loadWorkerConfig(
				func(key string) string {
					return env[key]
				},
			)

			if !errors.Is(err, tt.expected) {
				t.Fatalf(
					"Expected error %v, got %v",
					tt.expected,
					err,
				)
			}

			if err != nil {

				if cfg != (workerConfig{}) {
					t.Fatal(
						"Rejected configuration returned sensitive data",
					)
				}

				if strings.Contains(
					err.Error(),
					"synthetic_test",
				) ||
					strings.Contains(
						err.Error(),
						"postgres://",
					) {

					t.Fatal(
						"Worker error disclosed sensitive information",
					)
				}

				return
			}

			if cfg.squadMode != "sandbox" ||
				cfg.squadBaseURL != squad.SandboxBaseURL ||
				cfg.amountUnit != tt.unit ||
				cfg.pollInterval != tt.interval ||
				cfg.databaseURL != env["DATABASE_URL"] ||
				cfg.squadSecretKey != env["SQUAD_SECRET_KEY"] {

				t.Fatal("Incorrect worker configuration")
			}
		})
	}
}

func TestWorkerNilConfigurationReader(t *testing.T) {

	cfg, err := loadWorkerConfig(nil)

	if !errors.Is(err, errWorkerConfiguration) ||
		cfg != (workerConfig{}) {

		t.Fatal("Nil configuration reader accepted")
	}
}

func TestWorkerDisabledWithoutCredentials(t *testing.T) {

	cfg, err := loadWorkerConfig(
		func(key string) string {
			if key == "ENABLE_AUTOMATIC_SALARY_EXECUTION" {
				return "0"
			}

			t.Fatalf(
				"Disabled worker unexpectedly accessed %s",
				key,
			)

			return ""
		},
	)

	if !errors.Is(err, errWorkerDisabled) ||
		cfg != (workerConfig{}) {

		t.Fatal("Disabled worker configuration failed")
	}
}

func TestWorkerDisabledStartup(t *testing.T) {

	t.Setenv("ENABLE_AUTOMATIC_SALARY_EXECUTION", "0")

	err := runWorker(context.Background())

	if !errors.Is(err, errWorkerDisabled) {
		t.Fatalf(
			"Expected disabled worker, got %v",
			err,
		)
	}
}

func TestWorkerCancelledStartup(t *testing.T) {

	for key, value := range validWorkerEnvironment() {
		t.Setenv(key, value)
	}

	ctx, cancel := context.WithCancel(
		context.Background(),
	)

	cancel()

	if err := runWorker(ctx); err != nil {
		t.Fatalf(
			"Cancelled worker startup failed: %v",
			err,
		)
	}
}

func TestWorkerUnsafeStartup(t *testing.T) {

	for key, value := range validWorkerEnvironment() {
		t.Setenv(key, value)
	}

	t.Setenv("SQUAD_MODE", "live")

	err := runWorker(context.Background())

	if !errors.Is(err, errWorkerConfiguration) {
		t.Fatalf(
			"Unsafe startup was not rejected: %v",
			err,
		)
	}
}
