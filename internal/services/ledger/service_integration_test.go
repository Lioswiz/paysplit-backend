package ledger

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"

	"paysplit/internal/database"
)

func TestLedgerPostingIntegration(t *testing.T) {
	if os.Getenv("RUN_LEDGER_INTEGRATION") != "1" {
		t.Skip("Integration testing is disabled")
	}

	_ = godotenv.Load("../../../.env")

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
		t.Fatal(database.DiagnosticError(err))
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal("Could not begin transaction")
	}
	defer tx.Rollback(context.Background())

	var userID string

	err = tx.QueryRow(ctx, `
		SELECT id::text
		FROM public.users
		WHERE account_status = 'active'
		LIMIT 1
	`).Scan(&userID)

	if err != nil {
		t.Fatal("An existing active test user is required")
	}

	createAccount := func(kind string) string {
		t.Helper()

		var id string

		err := tx.QueryRow(ctx, `
			INSERT INTO public.ledger_accounts (
				user_id,
				account_code,
				name,
				account_type
			)
			VALUES (
				$1::uuid,
				'test-' || gen_random_uuid()::text,
				'Temporary integration test account',
				$2
			)
			RETURNING id::text
		`, userID, kind).Scan(&id)

		if err != nil {
			t.Fatal("Could not create test account")
		}

		return id
	}

	asset := createAccount("asset")
	available := createAccount("liability")
	savings := createAccount("liability")

	var reference string

	err = tx.QueryRow(ctx, `
		SELECT 'test-' || gen_random_uuid()::text
	`).Scan(&reference)

	if err != nil {
		t.Fatal("Could not generate reference")
	}

	income := PostRequest{
		UserID:          userID,
		Reference:       reference,
		Description:     "Integration test income",
		TransactionType: "income",
		Entries: []Entry{
			{asset, Debit, 100000},
			{available, Credit, 100000},
		},
	}

	runPost := func(
		req PostRequest,
	) (PostResult, error) {
		nested, err := tx.Begin(ctx)
		if err != nil {
			return PostResult{}, err
		}

		defer nested.Rollback(ctx)

		result, err := postInTx(ctx, nested, req)
		if err != nil {
			return PostResult{}, err
		}

		if err := nested.Commit(ctx); err != nil {
			return PostResult{}, err
		}

		return result, nil
	}

	var first PostResult

	t.Run("post_income", func(t *testing.T) {
		result, err := runPost(income)
		if err != nil {
			t.Fatal(err)
		}
		if result.Replayed {
			t.Fatal("New transaction marked as replay")
		}
		first = result
	})

	if !first.Transaction.ID.Valid {
		t.Fatal("Initial posting failed")
	}

	t.Run("idempotent_replay", func(t *testing.T) {
		result, err := runPost(income)

		if err != nil {
			t.Fatal(err)
		}

		if !result.Replayed ||
			result.Transaction.ID != first.Transaction.ID {
			t.Fatal("Duplicate transaction was not prevented")
		}
	})

	t.Run("idempotency_conflict", func(t *testing.T) {
		changed := income
		changed.Entries = []Entry{
			{asset, Debit, 200000},
			{available, Credit, 200000},
		}

		_, err := runPost(changed)

		if !errors.Is(err, ErrIdempotencyConflict) {
			t.Fatalf("Expected reference conflict, got %v", err)
		}
	})

	t.Run("move_to_savings", func(t *testing.T) {
		_, err := runPost(PostRequest{
			UserID:          userID,
			Reference:       reference + "-savings",
			Description:     "Savings allocation",
			TransactionType: "savings",
			Entries: []Entry{
				{available, Debit, 30000},
				{savings, Credit, 30000},
			},
		})

		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("reject_insufficient_balance", func(t *testing.T) {
		_, err := runPost(PostRequest{
			UserID:          userID,
			Reference:       reference + "-overspend",
			Description:     "Overspending test",
			TransactionType: "savings",
			Entries: []Entry{
				{available, Debit, 80000},
				{savings, Credit, 80000},
			},
		})

		if !errors.Is(err, ErrInsufficientBalance) {
			t.Fatalf("Expected insufficient balance, got %v", err)
		}
	})

	t.Run("reject_wrong_owner", func(t *testing.T) {
		var otherID string

		err := tx.QueryRow(ctx, `
			SELECT gen_random_uuid()::text
		`).Scan(&otherID)

		if err != nil {
			t.Fatal(err)
		}

		_, err = runPost(PostRequest{
			UserID:          otherID,
			Reference:       reference + "-wrong-owner",
			Description:     "Ownership test",
			TransactionType: "savings",
			Entries: []Entry{
				{available, Debit, 100},
				{savings, Credit, 100},
			},
		})

		if !errors.Is(err, ErrAccountOwnership) {
			t.Fatalf("Expected ownership rejection, got %v", err)
		}
	})

	t.Run("verify_final_balances", func(t *testing.T) {
		checkBalance := func(
			id string,
			expected int64,
		) {
			t.Helper()

			var balance int64

			err := tx.QueryRow(ctx, `
				SELECT COALESCE(SUM(
					CASE
						WHEN entry_type = 'credit'
						THEN amount_kobo
						ELSE -amount_kobo
					END
				), 0)::BIGINT
				FROM public.ledger_entries
				WHERE account_id = $1::uuid
			`, id).Scan(&balance)

			if err != nil {
				t.Fatal(err)
			}

			if balance != expected {
				t.Fatalf(
					"Expected balance %d, got %d",
					expected, balance,
				)
			}
		}

		checkBalance(available, 70000)
		checkBalance(savings, 30000)
	})

	if _, err := tx.Exec(
		ctx,
		"SET CONSTRAINTS ALL IMMEDIATE",
	); err != nil {
		t.Fatal("Final ledger constraint validation failed")
	}

	if err := tx.Rollback(ctx); err != nil &&
		!errors.Is(err, pgx.ErrTxClosed) {
		t.Fatal("Could not roll back test records")
	}

	t.Log("All temporary financial records rolled back")
}
