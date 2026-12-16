package salaryexecution

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/kyc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSalaryExecutionIntegration(t *testing.T) {
	if os.Getenv("RUN_SALARY_INTEGRATION") != "1" {
		t.Skip("Salary integration testing disabled")
	}

	databaseURL := os.Getenv("DATABASE_URL")

	if databaseURL == "" {
		t.Fatal("DATABASE_URL is missing")
	}

	var userID pgtype.UUID

	if err := userID.Scan(
		os.Getenv("SALARY_TEST_USER_ID"),
	); err != nil || !validID(userID) {
		t.Fatal("Valid sandbox test user required")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		240*time.Second,
	)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		cleanup, stop := context.WithTimeout(
			context.Background(), 10*time.Second,
		)
		defer stop()
		_ = tx.Rollback(cleanup)
	}()

	q := db.New(tx)

	var owner pgtype.UUID

	err = tx.QueryRow(ctx, `
        SELECT id FROM public.users
        WHERE id = $1
        AND account_status = 'active'
        FOR UPDATE
    `, userID).Scan(&owner)

	if err != nil {
		t.Fatal(err)
	}

	eligibility, err := kyc.GetEligibility(ctx, q, userID)

	if err != nil {
		t.Fatal(err)
	}

	if !eligibility.CanDisburse(60000000, 0) {
		t.Fatal("Sandbox test user is not eligible")
	}

	t.Log("PASS: Sandbox KYC eligibility confirmed")

	var existingAccount bool

	err = tx.QueryRow(ctx, `
        SELECT EXISTS (
            SELECT 1
            FROM public.collection_accounts
            WHERE user_id = $1
        )
    `, userID).Scan(&existingAccount)

	if err != nil {
		t.Fatal(err)
	}

	if existingAccount {
		t.Fatal("Test requires a user without a collection account")
	}

	var collectionID pgtype.UUID

	err = tx.QueryRow(ctx, `
        INSERT INTO public.collection_accounts (
            user_id, provider, provider_reference,
            bank_name, bank_code, account_name,
            account_number, currency, status, environment
        )
        VALUES (
            $1,
            'integration-test',
            gen_random_uuid()::text,
            'Integration Test Bank',
            '000',
            'TEST ONLY',
            lpad(
                floor(random()*10000000000)::bigint::text,
                10, '0'
            ),
            'NGN', 'active', 'sandbox'
        )
        RETURNING id
    `, userID).Scan(&collectionID)

	if err != nil {
		t.Fatal(err)
	}

	var savingsWallet pgtype.UUID

	err = tx.QueryRow(ctx, `
        SELECT w.id
        FROM public.wallets w
        JOIN public.ledger_accounts la
          ON la.wallet_id = w.id
         AND la.user_id = w.user_id
        WHERE w.user_id = $1
        AND w.wallet_type = 'savings'
        AND w.status = 'active'
        AND w.currency = 'NGN'
        AND la.account_type = 'liability'
        AND la.currency = 'NGN'
        ORDER BY w.id
        LIMIT 1
    `, userID).Scan(&savingsWallet)

	if err != nil {
		t.Fatal("Active savings wallet required")
	}

	available, err := walletLedger(
		ctx, tx, userID, pgtype.UUID{}, "available",
	)
	if err != nil {
		t.Fatal(err)
	}

	savings, err := walletLedger(
		ctx, tx, userID, savingsWallet, "savings",
	)
	if err != nil {
		t.Fatal(err)
	}

	balance := func(accountID pgtype.UUID) int64 {
		t.Helper()

		var amount int64

		err := tx.QueryRow(ctx, `
            SELECT COALESCE(SUM(
                CASE WHEN entry_type = 'credit'
                THEN amount_kobo
                ELSE -amount_kobo
                END
            ), 0)::bigint
            FROM public.ledger_entries
            WHERE account_id = $1
        `, accountID).Scan(&amount)

		if err != nil {
			t.Fatal(err)
		}

		return amount
	}

	availableBefore := balance(available)
	savingsBefore := balance(savings)

	// Temporarily replace active rules inside this transaction.
	// The final rollback restores all original rules.
	_, err = tx.Exec(ctx, `
        UPDATE public.split_rules
        SET is_active = FALSE
        WHERE user_id = $1
        AND is_active = TRUE
    `, userID)

	if err != nil {
		t.Fatal(err)
	}

	_, err = tx.Exec(ctx, `
        INSERT INTO public.split_rules (
            user_id, name, destination_type,
            wallet_id, allocation_type,
            percentage_bps, priority, is_active
        )
        VALUES (
            $1, 'Integration Test Savings',
            'wallet', $2, 'percentage',
            2000, 1, TRUE
        )
    `, userID, savingsWallet)

	if err != nil {
		t.Fatal(err)
	}

	received := time.Date(
		2000, 1, 15, 10, 0, 0, 0, time.UTC,
	)

	start, _ := monthPeriod(received)

	_, err = q.GetUserPayCycleByPeriod(
		ctx, db.GetUserPayCycleByPeriodParams{
			UserID:      userID,
			PeriodStart: start,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Test pay cycle must not already exist")
	}

	createIncome := func(
		net int64,
		settled bool,
	) pgtype.UUID {

		t.Helper()

		status := "pending"
		settlement := "pending"
		var settledAt pgtype.Timestamptz

		if settled {
			status = "confirmed"
			settlement = "settled"
			settledAt = pgtype.Timestamptz{
				Time:  received.Add(time.Hour),
				Valid: true,
			}
		}

		var id pgtype.UUID

		err := tx.QueryRow(ctx, `
            INSERT INTO public.income_events (
                user_id, collection_account_id,
                provider, provider_reference,
                amount_kobo, fee_kobo,
                net_amount_kobo, currency,
                status, environment,
                settlement_status,
                received_at, settled_at
            )
            VALUES (
                $1, $2, 'integration-test',
                gen_random_uuid()::text,
                $3::bigint + 10000, 10000,
                $3, 'NGN', $4, 'sandbox',
                $5, $6, $7
            )
            RETURNING id
        `, userID, collectionID, net,
			status, settlement,
			received, settledAt).Scan(&id)

		if err != nil {
			t.Fatal(err)
		}

		return id
	}

	pendingID := createIncome(60000000, false)

	_, err = executeInTx(
		ctx, tx, userID, pendingID, "manual",
	)

	if !errors.Is(err, ErrIncomeUnavailable) {
		t.Fatalf("Pending income rejection failed: %v", err)
	}

	t.Log("PASS: Unsettled salary rejected")

	overLimitID := createIncome(100000001, true)

	_, err = executeInTx(
		ctx, tx, userID, overLimitID, "manual",
	)

	if !errors.Is(err, ErrNotEligible) {
		t.Fatalf("KYC limit rejection failed: %v", err)
	}

	t.Log("PASS: KYC pay cycle limit enforced")

	// Synthetic settled fixture, never committed.
	incomeID := createIncome(60000000, true)

	savepoint, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}

	_, err = executeInTx(
		ctx, savepoint, userID, incomeID, "manual",
	)

	if err != nil {
		_ = savepoint.Rollback(ctx)
		t.Fatal(err)
	}

	if err := savepoint.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	if balance(available) != availableBefore ||
		balance(savings) != savingsBefore {
		t.Fatal("Wallet changes survived rollback")
	}

	_, err = q.GetSplitExecutionByIncome(
		ctx, db.GetSplitExecutionByIncomeParams{
			UserID:        userID,
			IncomeEventID: incomeID,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Execution survived rollback")
	}

	var postingCount int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.ledger_transactions
        WHERE reference = $1
    `, "salary:"+uuidString(incomeID)).Scan(&postingCount)

	if err != nil || postingCount != 0 {
		t.Fatal("Ledger posting survived rollback")
	}

	t.Log("PASS: Atomic rollback removed financial changes")

	result, err := executeInTx(
		ctx, tx, userID, incomeID, "manual",
	)

	if err != nil {
		t.Fatal(err)
	}

	if result.Replayed ||
		result.Execution.Status != "completed" ||
		result.Execution.TotalAmountKobo != 60000000 ||
		result.Execution.AllocatedAmountKobo != 12000000 {
		t.Fatal("Incorrect salary execution result")
	}

	t.Log("PASS: Salary execution completed")

	if balance(savings)-savingsBefore != 12000000 {
		t.Fatal("Incorrect savings wallet credit")
	}

	t.Log("PASS: Savings wallet credited 12000000 kobo")

	if balance(available)-availableBefore != 48000000 {
		t.Fatal("Incorrect available wallet credit")
	}

	t.Log("PASS: Available wallet credited 48000000 kobo")

	replay, err := executeInTx(
		ctx, tx, userID, incomeID, "automatic",
	)

	if err != nil ||
		!replay.Replayed ||
		replay.Execution.ID != result.Execution.ID {
		t.Fatal("Execution replay failed")
	}

	if balance(savings)-savingsBefore != 12000000 ||
		balance(available)-availableBefore != 48000000 {
		t.Fatal("Duplicate execution changed balances")
	}

	t.Log("PASS: Duplicate salary execution prevented")

	secondIncome := createIncome(60000000, true)

	_, err = executeInTx(
		ctx, tx, userID, secondIncome, "manual",
	)

	if !errors.Is(err, ErrCycleUnavailable) {
		t.Fatalf("Duplicate cycle rejection failed: %v", err)
	}

	t.Log("PASS: Second execution in same cycle rejected")

	testBeneficiaryReservation(
		t, ctx, tx, userID,
		collectionID, available, savings,
	)

	if _, err := tx.Exec(ctx,
		"SET CONSTRAINTS ALL IMMEDIATE",
	); err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Deferred database constraints validated")

	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	var remaining int

	err = pool.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.income_events
        WHERE collection_account_id = $1
    `, collectionID).Scan(&remaining)

	if err != nil || remaining != 0 {
		t.Fatal("Test income was not removed")
	}

	t.Log("PASS: All test income fixtures rolled back")
}
