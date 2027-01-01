package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"paysplit/internal/database"
	"paysplit/internal/integrations/squad"
	"paysplit/internal/services/incomeevent"
	"paysplit/internal/services/salaryexecution"
	"paysplit/internal/services/webhook"

	"github.com/joho/godotenv"
)

func main() {

	_ = godotenv.Load()

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)

	err := runWorker(ctx)

	stop()

	if err != nil {

		if errors.Is(err, errWorkerDisabled) {
			log.Println(
				"Automatic salary worker disabled",
			)
			return
		}

		log.Println(
			"Automatic salary worker startup or execution failed",
		)

		os.Exit(1)
	}
}

func runWorker(ctx context.Context) error {

	cfg, err := loadWorkerConfig(os.Getenv)

	if err != nil {
		return err
	}

	if ctx.Err() != nil {
		return nil
	}

	client, err := squad.NewClient(
		cfg.squadMode,
		cfg.squadBaseURL,
		cfg.squadSecretKey,
	)

	if err != nil {
		return errWorkerConfiguration
	}

	startupCtx, cancel := context.WithTimeout(
		ctx,
		15*time.Second,
	)

	pool, err := database.Connect(
		startupCtx,
		cfg.databaseURL,
	)

	cancel()

	if err != nil {

		if ctx.Err() != nil {
			return nil
		}

		return errors.New(
			"worker database connection failed",
		)
	}

	defer pool.Close()

	log.Println("Worker database connected")

	incomeService := incomeevent.NewService(pool)

	salaryService := salaryexecution.NewService(pool)

	process, err := webhook.NewSquadSalaryProcess(
		true,
		client,
		cfg.amountUnit,
		incomeService,
		salaryService,
	)

	if err != nil {
		return err
	}

	processor, err := webhook.NewProcessor(
		pool,
		"squad",
		process,
	)

	if err != nil {
		return err
	}

	worker, err := webhook.NewWorker(
		processor,
		cfg.pollInterval,
		func(message string) {
			log.Println(message)
		},
	)

	if err != nil {
		return err
	}

	log.Println(
		"Sandbox automatic salary processing initialized",
	)

	return worker.Run(ctx)
}
