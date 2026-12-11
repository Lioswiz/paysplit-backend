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
)

func check(ctx context.Context, conn *pgx.Conn) error {
	var triggerCount int

	err := conn.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM pg_trigger
		WHERE NOT tgisinternal
		AND tgenabled IN ('O', 'A')
		AND (
			(
				tgname = 'stamp_ledger_posting_xid'
				AND tgrelid =
					'public.ledger_transactions'::regclass
			)
			OR
			(
				tgname = 'prevent_finalized_ledger_append'
				AND tgrelid =
					'public.ledger_entries'::regclass
			)
		)
	`).Scan(&triggerCount)

	if err != nil || triggerCount != 2 {
		return errors.New("ledger protection triggers not installed")
	}

	fmt.Println("PASS: Both production ledger triggers installed")

	_, err = conn.Exec(ctx, `
		CREATE TEMP TABLE ledger_transactions (
			id UUID PRIMARY KEY,
			posting_xid TEXT NOT NULL DEFAULT 'legacy'
		);

		CREATE TEMP TABLE ledger_entries (
			transaction_id UUID NOT NULL
		);

		CREATE TRIGGER test_stamp_posting_xid
		BEFORE INSERT ON pg_temp.ledger_transactions
		FOR EACH ROW
		EXECUTE FUNCTION public.stamp_ledger_posting_xid();

		CREATE TRIGGER test_prevent_append
		BEFORE INSERT ON pg_temp.ledger_entries
		FOR EACH ROW
		EXECUTE FUNCTION
			public.prevent_finalized_ledger_append();
	`)

	if err != nil {
		return errors.New("temporary ledger setup failed")
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}

	defer tx.Rollback(context.Background())

	const transactionID = "11111111-1111-4111-8111-111111111111"

	var stampedXID string
	var currentXID string

	err = tx.QueryRow(ctx, `
		INSERT INTO pg_temp.ledger_transactions (
			id,
			posting_xid
		)
		VALUES ($1, 'forged')
		RETURNING
			posting_xid,
			pg_current_xact_id()::TEXT
	`, transactionID).Scan(
		&stampedXID,
		&currentXID,
	)

	if err != nil {
		return err
	}

	if stampedXID != currentXID ||
		stampedXID == "forged" {
		return errors.New("transaction ID stamping failed")
	}

	fmt.Println("PASS: Forged posting ID replaced")

	_, err = tx.Exec(ctx, `
		INSERT INTO pg_temp.ledger_entries (
			transaction_id
		)
		VALUES ($1)
	`, transactionID)

	if err != nil {
		return err
	}

	fmt.Println("PASS: Same-transaction entry accepted")

	if err := tx.Commit(ctx); err != nil {
		return err
	}

	fmt.Println("PASS: Ledger transaction committed")

	secondTx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}

	defer secondTx.Rollback(context.Background())

	_, err = secondTx.Exec(ctx, `
		INSERT INTO pg_temp.ledger_entries (
			transaction_id
		)
		VALUES ($1)
	`, transactionID)

	var pgErr *pgconn.PgError

	if !errors.As(err, &pgErr) ||
		pgErr.Code != "23514" ||
		pgErr.Message !=
			"Cannot append entries to a finalized ledger transaction" {
		return errors.New("finalized transaction append was not correctly rejected")
	}

	fmt.Println("PASS: Finalized transaction append rejected")

	if err := secondTx.Rollback(ctx); err != nil {
		return err
	}

	var count int

	err = conn.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM pg_temp.ledger_entries
	`).Scan(&count)

	if err != nil || count != 1 {
		return errors.New("ledger entry count changed unexpectedly")
	}

	fmt.Println("PASS: Original entry count preserved")

	return nil
}

func main() {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		90*time.Second,
	)
	defer cancel()

	databaseURL := os.Getenv("DATABASE_URL")

	if databaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}

	conn, err := pgx.Connect(ctx, databaseURL)

	if err != nil {
		log.Fatal("Database connection failed")
	}

	defer conn.Close(context.Background())

	if err := check(ctx, conn); err != nil {
		log.Fatalf("Ledger seal test failed (%T)", err)
	}

	fmt.Println("ALL LEDGER FINALIZATION CHECKS PASSED")
}
