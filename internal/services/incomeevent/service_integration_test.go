package incomeevent

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestIncomeDatabaseIntegration(t *testing.T) {
	if os.Getenv("RUN_INCOME_INTEGRATION") != "1" {
		t.Skip("Income database integration disabled")
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("DATABASE_URL is missing")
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
			context.Background(),
			10*time.Second,
		)
		defer stop()
		_ = tx.Rollback(cleanup)
	}()

	queries := db.New(tx)

	var userID pgtype.UUID

	err = tx.QueryRow(ctx, `
        SELECT u.id
        FROM public.users u
        WHERE u.account_status = 'active'
        AND NOT EXISTS (
            SELECT 1
            FROM public.collection_accounts ca
            WHERE ca.user_id = u.id
        )
        ORDER BY u.id
        LIMIT 1
        FOR UPDATE OF u SKIP LOCKED
    `).Scan(&userID)

	if errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("No suitable test user without a collection account")
	}

	if err != nil {
		t.Fatal(err)
	}

	var reference string
	var accountNumber string

	err = tx.QueryRow(ctx, `
        SELECT
            gen_random_uuid()::text,
            lpad(
                floor(random()*10000000000)::bigint::text,
                10,
                '0'
            )
    `).Scan(&reference, &accountNumber)

	if err != nil {
		t.Fatal(err)
	}

	text := func(value string) pgtype.Text {
		return pgtype.Text{
			String: value,
			Valid:  true,
		}
	}

	account, err := queries.CreateCollectionAccount(
		ctx,
		db.CreateCollectionAccountParams{
			UserID:            userID,
			Provider:          "squad",
			ProviderReference: text(reference),
			BankName:          text("Integration Test Bank"),
			BankCode:          text("000"),
			AccountName:       text("TEST ONLY"),
			AccountNumber:     text(accountNumber),
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	account, err = queries.ActivateCollectionAccount(
		ctx,
		db.ActivateCollectionAccountParams{
			ID:     account.ID,
			UserID: userID,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	var receivedAt time.Time

	err = tx.QueryRow(
		ctx,
		"SELECT NOW() - INTERVAL '2 hours'",
	).Scan(&receivedAt)

	if err != nil {
		t.Fatal(err)
	}

	req := RecordRequest{
		UserID:              userID,
		CollectionAccountID: account.ID,
		Provider:            "squad",
		ProviderReference:   "INCOME-TEST-" + reference,
		AmountKobo:          60000000,
		FeeKobo:             10000,
		Currency:            "NGN",
		ReceivedAt:          receivedAt.UTC().Truncate(time.Microsecond),
	}

	first, err := recordPending(ctx, queries, req)

	if err != nil {
		t.Fatal(err)
	}

	if first.Replayed ||
		first.Event.Status != "pending" ||
		first.Event.SettlementStatus != "pending" {
		t.Fatal("Incorrect initial income state")
	}

	t.Log("PASS: Pending income persisted")

	if first.Event.NetAmountKobo != 59990000 {
		t.Fatal("Incorrect net income")
	}

	t.Log("PASS: Gross amount, fee and net reconciled")

	second, err := recordPending(ctx, queries, req)

	if err != nil {
		t.Fatal(err)
	}

	if !second.Replayed ||
		second.Event.ID != first.Event.ID {
		t.Fatal("Duplicate payment was not handled correctly")
	}

	t.Log("PASS: Identical payment replay")

	conflicting := req
	conflicting.AmountKobo += 100

	_, err = recordPending(ctx, queries, conflicting)

	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("Expected reference conflict, got %v", err)
	}

	t.Log("PASS: Conflicting payment rejected")

	wrongAccount := req
	wrongAccount.CollectionAccountID.Bytes[0] ^= 1

	_, err = recordPending(ctx, queries, wrongAccount)

	if !errors.Is(err, ErrAccountUnavailable) {
		t.Fatalf("Expected account rejection, got %v", err)
	}

	t.Log("PASS: Incorrect collection account rejected")

	wrongUser := userID
	wrongUser.Bytes[0] ^= 1

	_, err = queries.GetUserIncomeEvent(
		ctx,
		db.GetUserIncomeEventParams{
			ID:     first.Event.ID,
			UserID: wrongUser,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Another user could access the income record")
	}

	t.Log("PASS: Cross-user income access blocked")

	_, err = queries.CreatePendingIncomeEvent(
		ctx,
		db.CreatePendingIncomeEventParams{
			UserID:              req.UserID,
			CollectionAccountID: req.CollectionAccountID,
			Provider:            req.Provider,
			ProviderReference:   req.ProviderReference,
			AmountKobo:          req.AmountKobo,
			FeeKobo:             req.FeeKobo,
			ReceivedAt: pgtype.Timestamptz{
				Time:  req.ReceivedAt,
				Valid: true,
			},
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Database duplicate protection failed")
	}

	t.Log("PASS: Database-level duplicate protection")

	var count int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM public.income_events
        WHERE provider = $1
        AND provider_reference = $2
    `, req.Provider, req.ProviderReference).Scan(&count)

	if err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatalf("Expected one income record, found %d", count)
	}

	t.Log("PASS: Exactly one income record exists")

	testAtomicSquadIngestion(
		t,
		ctx,
		tx,
		account,
		req,
	)

	testIncomeSettlementIntegration(
		t,
		ctx,
		tx,
		account,
		req,
		first.Event.ID,
	)

	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	_, err = db.New(pool).GetIncomeEventByProviderReference(
		ctx,
		db.GetIncomeEventByProviderReferenceParams{
			Provider:          req.Provider,
			ProviderReference: req.ProviderReference,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Test income rollback verification failed")
	}

	_, err = db.New(pool).GetIncomeEventByProviderReference(
		ctx,
		db.GetIncomeEventByProviderReferenceParams{
			Provider:          "squad",
			ProviderReference: req.ProviderReference + "-ATOMIC",
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Atomic ingestion rollback verification failed")
	}

	t.Log("PASS: Atomic ingestion fixtures rolled back successfully")

	t.Log("PASS: Test data rolled back successfully")
}
