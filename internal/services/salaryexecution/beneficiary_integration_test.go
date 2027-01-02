package salaryexecution

import (
	"context"
	"errors"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/beneficiary"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func testBeneficiaryReservation(
	t *testing.T,
	ctx context.Context,
	tx pgx.Tx,
	userID pgtype.UUID,
	collectionID pgtype.UUID,
	available pgtype.UUID,
	savings pgtype.UUID,
) {

	t.Helper()

	q := db.New(tx)

	var beneficiaryID pgtype.UUID

	// Create an isolated synthetic beneficiary.
	// It will never be committed to the database.
	err := tx.QueryRow(ctx, `
        INSERT INTO public.beneficiaries (
            user_id,
            name,
            bank_name,
            bank_code,
            account_name,
            account_number,
            provider,
            is_verified,
            status
        )
        VALUES (
            $1,
            'Integration Test Beneficiary',
            'Integration Test Bank',
            '100004',
            'TEST ONLY',
            lpad(
                floor(random()*10000000000)::bigint::text,
                10, '0'
            ),
            'squad',
            FALSE,
            'active'
        )
        RETURNING id
    `, userID).Scan(&beneficiaryID)

	if err != nil {
		t.Fatal(err)
	}

	_, err = tx.Exec(ctx, `
        INSERT INTO public.split_rules (
            user_id,
            name,
            destination_type,
            beneficiary_id,
            allocation_type,
            fixed_amount_kobo,
            priority,
            is_active
        )
        VALUES (
            $1,
            'Integration Test Family Support',
            'beneficiary',
            $2,
            'fixed',
            10000000,
            2,
            TRUE
        )
    `, userID, beneficiaryID)

	if err != nil {
		t.Fatal(err)
	}

	// Use a different month from the wallet-only test.
	received := time.Date(
		2000, 2, 15, 10, 0, 0, 0, time.UTC,
	)

	start, _ := monthPeriod(received)

	_, err = q.GetUserPayCycleByPeriod(
		ctx,
		db.GetUserPayCycleByPeriodParams{
			UserID:      userID,
			PeriodStart: start,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("Test cycle unavailable: %v", err)
	}

	var incomeID pgtype.UUID

	err = tx.QueryRow(ctx, `
        INSERT INTO public.income_events (
            user_id,
            collection_account_id,
            provider,
            provider_reference,
            amount_kobo,
            fee_kobo,
            net_amount_kobo,
            currency,
            status,
            environment,
            settlement_status,
            received_at,
            settled_at
        )
        VALUES (
            $1,
            $2,
            'squad',
            gen_random_uuid()::text,
            60010000,
            10000,
            60000000,
            'NGN',
            'confirmed',
            'sandbox',
            'settled',
            $3,
            $4
        )
        RETURNING id
    `, userID, collectionID,
		received, received.Add(time.Hour),
	).Scan(&incomeID)

	if err != nil {
		t.Fatal(err)
	}

	balance := func(id pgtype.UUID) int64 {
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
        `, id).Scan(&amount)

		if err != nil {
			t.Fatal(err)
		}

		return amount
	}

	reserveBalance := func() int64 {
		t.Helper()

		var amount int64

		err := tx.QueryRow(ctx, `
            SELECT COALESCE(SUM(
                CASE WHEN le.entry_type = 'credit'
                    THEN le.amount_kobo
                    ELSE -le.amount_kobo
                END
            ), 0)::bigint
            FROM public.ledger_accounts la
            LEFT JOIN public.ledger_entries le
                ON le.account_id = la.id
            WHERE la.user_id = $1
            AND la.account_code = $2
        `, userID,
			"salary-reserve:"+uuidString(userID),
		).Scan(&amount)

		if err != nil {
			t.Fatal(err)
		}

		return amount
	}

	availableBefore := balance(available)
	savingsBefore := balance(savings)
	reserveBefore := reserveBalance()

	// Verify that an unverified beneficiary blocks execution.
	savepoint, err := tx.Begin(ctx)

	if err != nil {
		t.Fatal(err)
	}

	_, executionErr := executeInTx(
		ctx,
		savepoint,
		userID,
		incomeID,
		"manual",
	)

	if err := savepoint.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	if !errors.Is(
		executionErr,
		ErrDestinationUnavailable,
	) {
		t.Fatalf(
			"Expected beneficiary rejection, got %v",
			executionErr,
		)
	}

	t.Log("PASS: Unverified beneficiary rejected")

	if balance(available) != availableBefore ||
		balance(savings) != savingsBefore ||
		reserveBalance() != reserveBefore {
		t.Fatal("Rejected execution changed balances")
	}

	_, err = q.GetSplitExecutionByIncome(
		ctx,
		db.GetSplitExecutionByIncomeParams{
			UserID:        userID,
			IncomeEventID: incomeID,
		},
	)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("Rejected execution created a record")
	}

	t.Log("PASS: Rejected execution left no financial changes")

	// Synthetic verification for this temporary fixture only.
	// This does not verify an actual bank account.
	_, err = tx.Exec(ctx, `
        UPDATE public.beneficiaries
        SET is_verified = TRUE,
            recipient_code = gen_random_uuid()::text
        WHERE id = $1
        AND user_id = $2
        AND provider = 'squad'
    `, beneficiaryID, userID)

	if err != nil {
		t.Fatal(err)
	}

	verifiedBeneficiary, err := db.New(tx).GetUserBeneficiary(
		ctx,
		db.GetUserBeneficiaryParams{
			ID:     beneficiaryID,
			UserID: userID,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	fingerprint, err := beneficiary.DetailsFingerprint(
		verifiedBeneficiary,
		"squad",
		"sandbox",
	)

	if err != nil {
		t.Fatal(err)
	}

	_, err = tx.Exec(ctx, `
    INSERT INTO public.beneficiary_verifications (
        user_id,
        beneficiary_id,
        provider,
        environment,
        bank_code,
        request_id,
        status,
        name_matched,
        verified_at,
        details_fingerprint
    )
    VALUES (
        $1, $2, 'squad', 'sandbox', $3,
        gen_random_uuid(), 'verified',
        TRUE, NOW(), $4
    )
`, userID, beneficiaryID,
		verifiedBeneficiary.BankCode,
		fingerprint,
	)

	if err != nil {
		t.Fatal(err)
	}

	t.Log("PASS: Synthetic verification evidence recorded")

	// Confirm that invalid stored financial prerequisites
	// prevent beneficiary fund reservation.
	rejectInvalidDestination := func(
		label string,
		statement string,
	) {
		t.Helper()

		nested, err := tx.Begin(ctx)

		if err != nil {
			t.Fatal(err)
		}

		defer func() {
			_ = nested.Rollback(ctx)
		}()

		tag, err := nested.Exec(
			ctx,
			statement,
			beneficiaryID,
			userID,
		)

		if err != nil {
			t.Fatal(err)
		}

		if tag.RowsAffected() != 1 {
			t.Fatal("Synthetic beneficiary update failed")
		}

		_, executionErr := executeInTx(
			ctx,
			nested,
			userID,
			incomeID,
			"manual",
		)

		if !errors.Is(
			executionErr,
			ErrDestinationUnavailable,
		) {
			t.Fatalf(
				"%s: unexpected execution result: %v",
				label,
				executionErr,
			)
		}

		var executionCount int

		err = nested.QueryRow(ctx, `
            SELECT COUNT(*)
            FROM public.split_executions
            WHERE user_id = $1
            AND income_event_id = $2
        `, userID, incomeID).Scan(&executionCount)

		if err != nil || executionCount != 0 {
			t.Fatal("Rejected destination created an execution")
		}

		var transferCount int

		err = nested.QueryRow(ctx, `
            SELECT COUNT(*)
            FROM public.transfers
            WHERE user_id = $1
            AND beneficiary_id = $2
        `, userID, beneficiaryID).Scan(&transferCount)

		if err != nil || transferCount != 0 {
			t.Fatal("Rejected destination created a transfer")
		}

		var ledgerCount int

		err = nested.QueryRow(ctx, `
            SELECT COUNT(*)
            FROM public.ledger_transactions
            WHERE reference = $1
        `, "salary:"+uuidString(incomeID)).Scan(&ledgerCount)

		if err != nil || ledgerCount != 0 {
			t.Fatal("Rejected destination created a ledger posting")
		}

		if err := nested.Rollback(ctx); err != nil {
			t.Fatal(err)
		}

		if balance(available) != availableBefore ||
			balance(savings) != savingsBefore ||
			reserveBalance() != reserveBefore {
			t.Fatal("Rejected destination changed balances")
		}

		t.Logf("PASS: %s", label)
	}

	rejectInvalidDestination(
		"Three-digit beneficiary bank code rejected",
		`
        UPDATE public.beneficiaries
        SET bank_code = '057'
        WHERE id = $1 AND user_id = $2
        `,
	)

	rejectInvalidDestination(
		"Invalid beneficiary account name rejected",
		`
        UPDATE public.beneficiaries
        SET account_name = '123456'
        WHERE id = $1 AND user_id = $2
        `,
	)

	rejectInvalidDestination(
		"Malformed recipient code rejected",
		`
        UPDATE public.beneficiaries
        SET recipient_code = 'invalid recipient'
        WHERE id = $1 AND user_id = $2
        `,
	)

	rejectInvalidDestination(
		"Unsupported beneficiary provider rejected",
		`
        UPDATE public.beneficiaries
        SET provider = 'unsupported'
        WHERE id = $1 AND user_id = $2
        `,
	)

	rejectInvalidDestination(
		"Changed bank code rejected",
		`
    UPDATE public.beneficiaries
    SET bank_code = CASE
        WHEN bank_code = '100005' THEN '100006'
        ELSE '100005'
    END
    WHERE id = $1 AND user_id = $2
    `,
	)

	rejectInvalidDestination(
		"Changed account number rejected",
		`
    UPDATE public.beneficiaries
    SET account_number = CASE
        WHEN account_number = '1234567890'
        THEN '0987654321'
        ELSE '1234567890'
    END
    WHERE id = $1 AND user_id = $2
    `,
	)

	rejectInvalidDestination(
		"Changed account name rejected",
		`
    UPDATE public.beneficiaries
    SET account_name = 'DIFFERENT TEST NAME'
    WHERE id = $1 AND user_id = $2
    `,
	)

	rejectInvalidDestination(
		"Missing verification evidence rejected",
		`
    UPDATE public.beneficiary_verifications
    SET details_fingerprint = NULL
    WHERE beneficiary_id = $1 AND user_id = $2
    `,
	)

	rejectInvalidDestination(
		"Incorrect verification fingerprint rejected",
		`
    UPDATE public.beneficiary_verifications
    SET details_fingerprint = decode(repeat('00', 32), 'hex')
    WHERE beneficiary_id = $1 AND user_id = $2
    `,
	)

	rejectInvalidDestination(
		"Missing verification history rejected",
		`
    DELETE FROM public.beneficiary_verifications
    WHERE beneficiary_id = $1 AND user_id = $2
    `,
	)

	rejectInvalidDestination(
		"Expired verification evidence rejected",
		`
        UPDATE public.beneficiary_verifications
        SET created_at = NOW() - INTERVAL '31 days',
            verified_at = NOW() - INTERVAL '31 days',
            updated_at = NOW() - INTERVAL '31 days'
        WHERE beneficiary_id = $1 AND user_id = $2
        `,
	)

	rejectInvalidDestination(
		"Future verification evidence rejected",
		`
        UPDATE public.beneficiary_verifications
        SET verified_at = NOW() + INTERVAL '1 hour',
            updated_at = NOW() + INTERVAL '1 hour'
        WHERE beneficiary_id = $1 AND user_id = $2
        `,
	)

	rejectInvalidDestination(
		"Newer pending verification blocks older evidence",
		`
        INSERT INTO public.beneficiary_verifications (
            beneficiary_id,
            user_id,
            provider,
            environment,
            bank_code,
            request_id,
            status,
            created_at,
            updated_at
        )
        SELECT
            beneficiary_id,
            user_id,
            provider,
            environment,
            bank_code,
            gen_random_uuid(),
            'pending',
            created_at + INTERVAL '1 microsecond',
            created_at + INTERVAL '1 microsecond'
        FROM public.beneficiary_verifications
        WHERE beneficiary_id = $1 AND user_id = $2
        `,
	)

	rejectInvalidDestination(
		"Newer failed verification blocks older evidence",
		`
        INSERT INTO public.beneficiary_verifications (
            beneficiary_id,
            user_id,
            provider,
            environment,
            bank_code,
            request_id,
            status,
            failure_reason,
            created_at,
            updated_at
        )
        SELECT
            beneficiary_id,
            user_id,
            provider,
            environment,
            bank_code,
            gen_random_uuid(),
            'failed',
            'provider_unavailable',
            created_at + INTERVAL '1 microsecond',
            created_at + INTERVAL '1 microsecond'
        FROM public.beneficiary_verifications
        WHERE beneficiary_id = $1 AND user_id = $2
        `,
	)

	rejectInvalidDestination(
		"Newer mismatched verification blocks older evidence",
		`
        INSERT INTO public.beneficiary_verifications (
            beneficiary_id,
            user_id,
            provider,
            environment,
            bank_code,
            request_id,
            status,
            name_matched,
            failure_reason,
            created_at,
            updated_at
        )
        SELECT
            beneficiary_id,
            user_id,
            provider,
            environment,
            bank_code,
            gen_random_uuid(),
            'mismatch',
            FALSE,
            'name_mismatch',
            created_at + INTERVAL '1 microsecond',
            created_at + INTERVAL '1 microsecond'
        FROM public.beneficiary_verifications
        WHERE beneficiary_id = $1 AND user_id = $2
        `,
	)

	rejectInvalidDestination(
		"Latest failed attempt with identical timestamps rejected",
		`
    INSERT INTO public.beneficiary_verifications (
        beneficiary_id,
        user_id,
        provider,
        environment,
        bank_code,
        request_id,
        status,
        failure_reason,
        created_at,
        updated_at
    )
    SELECT
        beneficiary_id,
        user_id,
        provider,
        environment,
        bank_code,
        gen_random_uuid(),
        'failed',
        'provider_unavailable',
        created_at,
        created_at
    FROM public.beneficiary_verifications
    WHERE beneficiary_id = $1 AND user_id = $2
    `,
	)

	rejectInvalidDestination(
		"Latest failed attempt with older timestamps rejected",
		`
    INSERT INTO public.beneficiary_verifications (
        beneficiary_id,
        user_id,
        provider,
        environment,
        bank_code,
        request_id,
        status,
        failure_reason,
        created_at,
        updated_at
    )
    SELECT
        beneficiary_id,
        user_id,
        provider,
        environment,
        bank_code,
        gen_random_uuid(),
        'failed',
        'provider_unavailable',
        created_at - INTERVAL '1 minute',
        created_at - INTERVAL '1 minute'
    FROM public.beneficiary_verifications
    WHERE beneficiary_id = $1 AND user_id = $2
    `,
	)

	rejectInvalidDestination(
		"Legacy verification without attempt ordering rejected",
		`
    UPDATE public.beneficiary_verifications
    SET attempt_order = NULL
    WHERE beneficiary_id = $1 AND user_id = $2
    `,
	)

	t.Log("PASS: Invalid destinations produced no transfers or ledger postings")

	tag, renameErr := tx.Exec(ctx, `
    UPDATE public.beneficiaries
    SET name = 'Renamed Synthetic Beneficiary'
    WHERE id = $1 AND user_id = $2
`, beneficiaryID, userID)

	if renameErr != nil || tag.RowsAffected() != 1 {
		t.Fatal("Synthetic beneficiary rename failed")
	}

	result, err := executeInTx(
		ctx,
		tx,
		userID,
		incomeID,
		"manual",
	)

	if err != nil {
		t.Fatal(err)
	}

	if result.Replayed ||
		result.Execution.Status != "processing" ||
		result.Execution.TotalAmountKobo != 60000000 ||
		result.Execution.AllocatedAmountKobo != 22000000 {
		t.Fatal("Incorrect beneficiary execution result")
	}

	t.Log("PASS: Execution remains processing")

	if balance(savings)-savingsBefore != 12000000 {
		t.Fatal("Incorrect savings allocation")
	}

	t.Log("PASS: Savings wallet credited 12000000 kobo")

	if balance(available)-availableBefore != 38000000 {
		t.Fatal("Incorrect available allocation")
	}

	t.Log("PASS: Available wallet credited 38000000 kobo")

	if reserveBalance()-reserveBefore != 10000000 {
		t.Fatal("Incorrect beneficiary reserve")
	}

	t.Log("PASS: Beneficiary funds reserved 10000000 kobo")

	checkTransfer := func() {
		t.Helper()

		var count int

		err := tx.QueryRow(ctx, `
            SELECT COUNT(*)
            FROM public.transfers
            WHERE split_execution_id = $1
        `, result.Execution.ID).Scan(&count)

		if err != nil || count != 1 {
			t.Fatalf(
				"Expected one transfer, count=%d, err=%v",
				count, err,
			)
		}

		var amount int64
		var status string
		var provider string
		var environment string
		var recipient pgtype.UUID
		var providerReference pgtype.Text

		err = tx.QueryRow(ctx, `
            SELECT amount_kobo,
                   status,
                   provider,
                   environment,
                   beneficiary_id,
                   provider_reference
            FROM public.transfers
            WHERE split_execution_id = $1
            AND user_id = $2
        `, result.Execution.ID, userID).Scan(
			&amount,
			&status,
			&provider,
			&environment,
			&recipient,
			&providerReference,
		)

		if err != nil {
			t.Fatal(err)
		}

		if amount != 10000000 ||
			status != "pending" ||
			provider != "squad" ||
			environment != "sandbox" ||
			recipient != beneficiaryID ||
			providerReference.Valid {
			t.Fatal("Incorrect pending transfer")
		}
	}

	checkTransfer()

	t.Log("PASS: Exactly one pending sandbox transfer")

	replay, err := executeInTx(
		ctx,
		tx,
		userID,
		incomeID,
		"automatic",
	)

	if err != nil ||
		!replay.Replayed ||
		replay.Execution.ID != result.Execution.ID {
		t.Fatal("Beneficiary execution replay failed")
	}

	checkTransfer()

	if balance(savings)-savingsBefore != 12000000 ||
		balance(available)-availableBefore != 38000000 ||
		reserveBalance()-reserveBefore != 10000000 {
		t.Fatal("Replay changed financial balances")
	}

	t.Log("PASS: Duplicate transfer and wallet credits prevented")

	var cycleStatus string

	err = tx.QueryRow(ctx, `
        SELECT status FROM public.pay_cycles
        WHERE id = $1 AND user_id = $2
    `, result.Execution.PayCycleID,
		userID,
	).Scan(&cycleStatus)

	if err != nil || cycleStatus != "processing" {
		t.Fatal("Pay cycle completed before payout")
	}

	t.Log("PASS: Pay cycle awaits beneficiary payout")
}
