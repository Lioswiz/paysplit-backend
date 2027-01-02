package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/joho/godotenv"

	"paysplit/internal/database"
)

func main() {
	_ = godotenv.Load()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		120*time.Second,
	)
	defer cancel()

	pool, err := database.Connect(
		ctx,
		os.Getenv("DATABASE_URL"),
	)
	if err != nil {
		log.Fatal(database.DiagnosticError(err))
	}
	defer pool.Close()

	fmt.Println("PostgreSQL connected successfully")
	fmt.Println("Starting financial integrity tests")

	tests := []struct {
		name     string
		debit    int64
		credit   int64
		wantFail bool
	}{
		{"Balanced transaction", 10000, 10000, false},
		{"Unbalanced transaction", 10000, 9000, true},
		{"Transaction without entries", 0, 0, true},
	}

	failures := 0

	for _, test := range tests {
		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Fatal("Could not start test transaction")
		}

		err = checkLedger(
			ctx, tx, test.debit, test.credit,
		)

		_ = tx.Rollback(ctx)

		passed := err == nil && !test.wantFail

		if test.wantFail {
			var pgErr *pgconn.PgError
			passed = errors.As(err, &pgErr) &&
				pgErr.Code == "23514" &&
				pgErr.Message ==
					"Ledger transaction must have balanced debit and credit entries"
		}

		if passed {
			fmt.Printf("[PASS] %s\n", test.name)
		} else {
			fmt.Printf("[FAIL] %s\n", test.name)
			failures++
		}
	}

	fmt.Println("All temporary test records rolled back")

	if failures > 0 {
		log.Fatalf("%d integrity tests failed", failures)
	}

	fmt.Println("All ledger integrity tests passed")
}

func checkLedger(
	ctx context.Context,
	tx pgx.Tx,
	debit int64,
	credit int64,
) error {
	var transactionID string
	var assetID string
	var liabilityID string

	err := tx.QueryRow(ctx, `
		INSERT INTO public.ledger_accounts
			(account_code, name, account_type)
		VALUES (
			'test-asset-' || gen_random_uuid()::text,
			'Test Asset',
			'asset'
		)
		RETURNING id::text
	`).Scan(&assetID)
	if err != nil {
		return err
	}

	err = tx.QueryRow(ctx, `
		INSERT INTO public.ledger_accounts
			(account_code, name, account_type)
		VALUES (
			'test-liability-' || gen_random_uuid()::text,
			'Test Liability',
			'liability'
		)
		RETURNING id::text
	`).Scan(&liabilityID)
	if err != nil {
		return err
	}

	err = tx.QueryRow(ctx, `
		INSERT INTO public.ledger_transactions
			(reference, description, transaction_type)
		VALUES (
			'test-' || gen_random_uuid()::text,
			'Temporary ledger integrity test',
			'income'
		)
		RETURNING id::text
	`).Scan(&transactionID)
	if err != nil {
		return err
	}

	if debit > 0 {
		_, err = tx.Exec(ctx, `
			INSERT INTO public.ledger_entries
				(transaction_id, account_id,
				 entry_type, amount_kobo)
			VALUES ($1::uuid, $2::uuid, 'debit', $3)
		`, transactionID, assetID, debit)
		if err != nil {
			return err
		}
	}

	if credit > 0 {
		_, err = tx.Exec(ctx, `
			INSERT INTO public.ledger_entries
				(transaction_id, account_id,
				 entry_type, amount_kobo)
			VALUES ($1::uuid, $2::uuid, 'credit', $3)
		`, transactionID, liabilityID, credit)
		if err != nil {
			return err
		}
	}

	_, err = tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
	return err
}
