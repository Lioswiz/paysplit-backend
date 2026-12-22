package main

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"paysplit/internal/integrations/squad"
)

var (
	errWorkerDisabled = errors.New(
		"automatic salary worker disabled",
	)

	errWorkerConfiguration = errors.New(
		"invalid automatic salary worker configuration",
	)
)

type workerConfig struct {
	databaseURL    string
	squadMode      string
	squadBaseURL   string
	squadSecretKey string
	amountUnit     squad.VirtualAmountUnit
	pollInterval   time.Duration
}

func loadWorkerConfig(
	getenv func(string) string,
) (workerConfig, error) {

	var empty workerConfig

	if getenv == nil {
		return empty, errWorkerConfiguration
	}

	enabled := getenv(
		"ENABLE_AUTOMATIC_SALARY_EXECUTION",
	)

	switch enabled {
	case "", "0":
		return empty, errWorkerDisabled
	case "1":
		// Explicit activation required.
	default:
		return empty, errWorkerConfiguration
	}

	if getenv("ENABLE_SQUAD_WEBHOOKS") != "1" ||
		getenv("SQUAD_MODE") != "sandbox" ||
		getenv("SQUAD_WEBHOOK_VERSION") != "v2" {

		return empty, errWorkerConfiguration
	}

	databaseURL := getenv("DATABASE_URL")

	if strings.TrimSpace(databaseURL) == "" {
		return empty, errWorkerConfiguration
	}

	baseURL := strings.TrimRight(
		strings.TrimSpace(
			getenv("SQUAD_BASE_URL"),
		),
		"/",
	)

	if baseURL != squad.SandboxBaseURL {
		return empty, errWorkerConfiguration
	}

	secretKey := getenv("SQUAD_SECRET_KEY")

	if secretKey != strings.TrimSpace(secretKey) ||
		!strings.HasPrefix(secretKey, "sandbox_sk_") ||
		len(secretKey) <= len("sandbox_sk_") {

		return empty, errWorkerConfiguration
	}

	unit := squad.VirtualAmountUnit(
		getenv("SQUAD_VIRTUAL_AMOUNT_UNIT"),
	)

	if unit != squad.AmountUnitNaira &&
		unit != squad.AmountUnitKobo {

		return empty, errWorkerConfiguration
	}

	pollValue := getenv(
		"WEBHOOK_WORKER_POLL_SECONDS",
	)

	if pollValue == "" {
		pollValue = "5"
	}

	seconds, err := strconv.Atoi(pollValue)

	if err != nil ||
		seconds < 1 ||
		seconds > 60 {

		return empty, errWorkerConfiguration
	}

	return workerConfig{
		databaseURL:    databaseURL,
		squadMode:      "sandbox",
		squadBaseURL:   baseURL,
		squadSecretKey: secretKey,
		amountUnit:     unit,
		pollInterval:   time.Duration(seconds) * time.Second,
	}, nil
}
