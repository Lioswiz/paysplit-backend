//go:build paysplit_integration

package beneficiary

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"paysplit/internal/database"
	db "paysplit/internal/database/sqlc"
	"paysplit/internal/integrations/squad"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type verificationTestTx struct {
	pgx.Tx
}

func verificationTestSQL(query string) string {

	// Permit only the exact read-only database clock query.
	if strings.TrimSpace(query) == "-- name: GetBeneficiaryVerificationClock :one\nSELECT statement_timestamp()::timestamptz AS current_time" {
		return query
	}

	query = strings.ReplaceAll(
		query,
		"public.beneficiary_verifications",
		"pg_temp.beneficiary_verifications",
	)

	query = strings.ReplaceAll(
		query,
		"public.beneficiaries",
		"pg_temp.beneficiaries",
	)

	if strings.Contains(
		strings.ToLower(query),
		"public.",
	) {
		panic("Unexpected public schema access in verification test")
	}

	if !strings.Contains(query, "pg_temp.") {
		panic("Verification test query is not isolated")
	}

	return query
}

func (v verificationTestTx) Begin(
	ctx context.Context,
) (pgx.Tx, error) {

	nested, err := v.Tx.Begin(ctx)

	if err != nil {
		return nil, err
	}

	return verificationTestTx{Tx: nested}, nil
}

func (v verificationTestTx) Exec(
	ctx context.Context,
	query string,
	args ...any,
) (pgconn.CommandTag, error) {

	return v.Tx.Exec(
		ctx,
		verificationTestSQL(query),
		args...,
	)
}

func (v verificationTestTx) Query(
	ctx context.Context,
	query string,
	args ...any,
) (pgx.Rows, error) {

	return v.Tx.Query(
		ctx,
		verificationTestSQL(query),
		args...,
	)
}

func (v verificationTestTx) QueryRow(
	ctx context.Context,
	query string,
	args ...any,
) pgx.Row {

	return v.Tx.QueryRow(
		ctx,
		verificationTestSQL(query),
		args...,
	)
}

type verificationMockProvider struct {
	calls        int
	account      squad.BankAccountLookup
	err          error
	beforeReturn func()
}

func (p *verificationMockProvider) LookupBankAccount(
	ctx context.Context,
	bankCode string,
	accountNumber string,
) (squad.BankAccountLookup, error) {

	p.calls++

	if bankCode != "100004" ||
		accountNumber != "0123456789" {
		return squad.BankAccountLookup{},
			squad.ErrInvalidBankDetails
	}

	if p.beforeReturn != nil {
		callback := p.beforeReturn
		p.beforeReturn = nil
		callback()
	}

	return p.account, p.err
}

func TestBeneficiaryVerificationIntegration(t *testing.T) {

	if os.Getenv("RUN_BENEFICIARY_VERIFICATION_INTEGRATION") != "1" {
		t.Skip("Beneficiary verification integration disabled")
	}

	databaseURL := os.Getenv("DATABASE_URL")

	if databaseURL == "" {
		t.Fatal("DATABASE_URL missing")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Minute,
	)
	defer cancel()

	pool, err := database.Connect(ctx, databaseURL)

	if err != nil {
		t.Fatal(database.DiagnosticError(err))
	}

	defer pool.Close()

	tx, err := pool.Begin(ctx)

	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		cleanup, stop := context.WithTimeout(
			context.Background(),
			15*time.Second,
		)
		defer stop()

		_ = tx.Rollback(cleanup)
	}()

	execute := func(query string) {
		t.Helper()

		if _, err := tx.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}

	execute("SET LOCAL lock_timeout = '5s'")
	execute("SET LOCAL statement_timeout = '30s'")

	execute(`
        CREATE TEMP TABLE beneficiaries (
            LIKE public.beneficiaries
            INCLUDING DEFAULTS
            INCLUDING CONSTRAINTS
            INCLUDING INDEXES
        ) ON COMMIT DROP
    `)

	execute(`
        CREATE TEMP TABLE beneficiary_verifications (
            LIKE public.beneficiary_verifications
            INCLUDING DEFAULTS
            INCLUDING CONSTRAINTS
            INCLUDING INDEXES
        ) ON COMMIT DROP
    `)

	execute(`
        ALTER TABLE pg_temp.beneficiary_verifications
        ADD CONSTRAINT test_verification_owner
        FOREIGN KEY (user_id, beneficiary_id)
        REFERENCES pg_temp.beneficiaries(user_id, id)
        ON DELETE RESTRICT
    `)

	t.Log("PASS: Isolated PostgreSQL tables created")

	const user = "00000000-0000-4000-8000-000000000001"
	const beneficiary = "00000000-0000-4000-8000-000000000002"
	const otherUser = "00000000-0000-4000-8000-000000000003"

	execute(`
        INSERT INTO pg_temp.beneficiaries (
            id,
            user_id,
            name,
            bank_name,
            bank_code,
            account_name,
            account_number
        )
        VALUES (
            '00000000-0000-4000-8000-000000000002',
            '00000000-0000-4000-8000-000000000001',
            'Synthetic Beneficiary',
            'Synthetic Bank',
            '100004',
            'TEST BENEFICIARY',
            '0123456789'
        )
    `)

	t.Log("PASS: Synthetic beneficiary created")

	validAccount := squad.BankAccountLookup{
		BankCode:      "100004",
		AccountNumber: "0123456789",
		AccountName:   "TEST BENEFICIARY",
	}

	provider := &verificationMockProvider{
		account: validAccount,
	}

	service, err := NewVerificationService(
		pool,
		provider,
	)

	if err != nil {
		t.Fatal(err)
	}

	// Redirect all service database queries to test tables.
	service.pool = verificationTestTx{Tx: tx}

	requestID := func(number int) string {
		return fmt.Sprintf(
			"10000000-0000-4000-8000-%012d",
			number,
		)
	}

	verify := func(
		number int,
		expectedStatus string,
		expectedReason string,
	) VerificationResult {

		t.Helper()

		result, err := service.Verify(
			ctx,
			user,
			beneficiary,
			requestID(number),
		)

		if err != nil {
			t.Fatalf("Verification %d failed: %v", number, err)
		}

		record := result.Verification

		if result.Replayed {
			t.Fatal("Unexpected verification replay")
		}

		if !record.ID.Valid ||
			record.Status != expectedStatus ||
			record.FailureReason.String != expectedReason ||
			record.Provider != "squad" ||
			record.Environment != "sandbox" {
			t.Fatalf(
				"Unexpected result for request %d: %s/%s",
				number,
				record.Status,
				record.FailureReason.String,
			)
		}

		if expectedStatus == "verified" {
			if !record.NameMatched.Valid ||
				!record.NameMatched.Bool ||
				!record.VerifiedAt.Valid ||
				record.FailureReason.Valid {
				t.Fatal("Incomplete successful verification")
			}
		}

		if expectedStatus != "verified" &&
			record.VerifiedAt.Valid {
			t.Fatal("Rejected verification received a timestamp")
		}

		if expectedStatus == "verified" {
			q := db.New(verificationTestTx{Tx: tx})

			destination, err := q.GetUserBeneficiary(
				ctx,
				db.GetUserBeneficiaryParams{
					ID:     record.BeneficiaryID,
					UserID: record.UserID,
				},
			)

			if err != nil {
				t.Fatal(err)
			}

			expected, err := DetailsFingerprint(
				destination,
				record.Provider,
				record.Environment,
			)

			if err != nil {
				t.Fatal(err)
			}

			if len(record.DetailsFingerprint) != 32 ||
				!bytes.Equal(expected, record.DetailsFingerprint) {
				t.Fatal("Incorrect verification fingerprint")
			}

			var storedFingerprint []byte

			err = tx.QueryRow(ctx, `
        SELECT details_fingerprint
        FROM pg_temp.beneficiary_verifications
        WHERE id = $1 AND user_id = $2
    `, record.ID, record.UserID).Scan(&storedFingerprint)

			if err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(expected, storedFingerprint) {
				t.Fatal("Verification evidence was not persisted correctly")
			}

			t.Log("PASS: Successful verification evidence validated")
		} else {
			if len(record.DetailsFingerprint) != 0 {
				t.Fatal("Unsuccessful verification received evidence")
			}

			var evidenceMissing bool

			err := tx.QueryRow(ctx, `
        SELECT details_fingerprint IS NULL
        FROM pg_temp.beneficiary_verifications
        WHERE id = $1 AND user_id = $2
    `, record.ID, record.UserID).Scan(&evidenceMissing)

			if err != nil || !evidenceMissing {
				t.Fatal("Unsuccessful verification stored evidence")
			}

			t.Log("PASS: Unsuccessful verification stored no evidence")
		}

		return result
	}

	// Successful verification.

	first := verify(1, "verified", "")

	if provider.calls != 1 {
		t.Fatal("Unexpected provider call count")
	}

	t.Log("PASS: Successful bank verification recorded")

	// Replay protection.

	replay, err := service.Verify(
		ctx,
		user,
		beneficiary,
		requestID(1),
	)

	if err != nil ||
		!replay.Replayed ||
		replay.Verification.ID != first.Verification.ID ||
		provider.calls != 1 {
		t.Fatal("Duplicate verification was not safely replayed")
	}

	t.Log("PASS: Duplicate provider enquiry prevented")

	// Cross-user protection.

	_, err = service.Verify(
		ctx,
		otherUser,
		beneficiary,
		requestID(2),
	)

	if !errors.Is(err, ErrBeneficiaryNotFound) ||
		provider.calls != 1 {
		t.Fatal("Cross-user verification was not rejected")
	}

	t.Log("PASS: Cross-user verification rejected")

	// Account name mismatch.

	provider.account.AccountName = "DIFFERENT PERSON"

	mismatch := verify(3, "mismatch", "name_mismatch")

	if !mismatch.Verification.NameMatched.Valid ||
		mismatch.Verification.NameMatched.Bool {
		t.Fatal("Incorrect mismatch state")
	}

	t.Log("PASS: Account name mismatch recorded")

	// Incorrect account number.

	provider.account = validAccount
	provider.account.AccountNumber = "9876543210"

	verify(4, "failed", "account_mismatch")

	t.Log("PASS: Incorrect account number rejected")

	// Incorrect bank code.

	provider.account = validAccount
	provider.account.BankCode = "000013"

	verify(5, "failed", "account_mismatch")

	t.Log("PASS: Incorrect bank code rejected")

	provider.account = validAccount

	// Provider failures.

	provider.err = &squad.APIError{StatusCode: 400}

	verify(6, "failed", "provider_rejected")

	t.Log("PASS: HTTP 400 recorded securely")

	provider.err = &squad.APIError{StatusCode: 500}

	verify(7, "failed", "provider_unavailable")

	t.Log("PASS: Provider outage recorded")

	provider.err = context.DeadlineExceeded

	verify(8, "failed", "request_timeout")

	t.Log("PASS: Provider timeout recorded")

	provider.err = errors.New("PRIVATE_PROVIDER_INFORMATION")

	verify(9, "failed", "provider_unavailable")

	t.Log("PASS: Sensitive provider error sanitized")

	provider.err = nil

	// Archived beneficiary rejection.

	execute(`
        UPDATE pg_temp.beneficiaries
        SET status = 'archived'
    `)

	before := provider.calls

	_, err = service.Verify(
		ctx,
		user,
		beneficiary,
		requestID(10),
	)

	if !errors.Is(err, ErrVerificationNotAllowed) ||
		provider.calls != before {
		t.Fatal("Archived beneficiary verification was allowed")
	}

	execute(`
        UPDATE pg_temp.beneficiaries
        SET status = 'active'
    `)

	t.Log("PASS: Archived beneficiary rejected")

	// Simulate an outstanding provider enquiry.

	before = provider.calls

	provider.beforeReturn = func() {

		_, concurrentErr := service.Verify(
			ctx,
			user,
			beneficiary,
			requestID(12),
		)

		if !errors.Is(
			concurrentErr,
			ErrVerificationInProgress,
		) {
			t.Fatalf(
				"Expected pending request rejection, got %v",
				concurrentErr,
			)
		}
	}

	verify(11, "verified", "")

	if provider.calls != before+1 {
		t.Fatal("Duplicate provider call detected")
	}

	t.Log("PASS: Overlapping verification request blocked")

	// Simulate beneficiary details changing during lookup.

	provider.beforeReturn = func() {

		execute(`
            UPDATE pg_temp.beneficiaries
            SET account_name = 'CHANGED BENEFICIARY'
        `)
	}

	verify(13, "failed", "account_mismatch")

	execute(`
        UPDATE pg_temp.beneficiaries
        SET account_name = 'TEST BENEFICIARY'
    `)

	t.Log("PASS: Changed beneficiary details rejected")

	// Simulate an abandoned verification.

	execute(`
        INSERT INTO pg_temp.beneficiary_verifications (
            user_id,
            beneficiary_id,
            provider,
            environment,
            bank_code,
            request_id,
            status,
            created_at,
            updated_at
        )
        VALUES (
            '00000000-0000-4000-8000-000000000001',
            '00000000-0000-4000-8000-000000000002',
            'squad',
            'sandbox',
            '100004',
            '10000000-0000-4000-8000-000000000014',
            'pending',
            NOW() - INTERVAL '10 minutes',
            NOW() - INTERVAL '10 minutes'
        )
    `)

	verify(15, "verified", "")

	var expired int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM pg_temp.beneficiary_verifications
        WHERE status = 'failed'
        AND failure_reason = 'verification_expired'
        AND request_id =
            '10000000-0000-4000-8000-000000000014'
    `).Scan(&expired)

	if err != nil || expired != 1 {
		t.Fatal("Abandoned verification was not recovered")
	}

	t.Log("PASS: Expired verification recovered")
	t.Log("PASS: Replacement verification successful")

	// Verification history.

	history, err := service.History(
		ctx,
		user,
		beneficiary,
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(history) != 12 {
		t.Fatalf(
			"Expected 12 verification records, got %d",
			len(history),
		)
	}

	successful := 0
	mismatched := 0
	failed := 0

	for _, record := range history {

		if record.UserID != first.Verification.UserID ||
			record.BeneficiaryID != first.Verification.BeneficiaryID {
			t.Fatal("Incorrect verification history ownership")
		}

		switch record.Status {
		case "verified":
			successful++
		case "mismatch":
			mismatched++
		case "failed":
			failed++
		default:
			t.Fatal("Unexpected pending verification")
		}
	}

	if successful != 3 ||
		mismatched != 1 ||
		failed != 8 {
		t.Fatalf(
			"Incorrect history totals: verified=%d mismatch=%d failed=%d",
			successful,
			mismatched,
			failed,
		)
	}

	t.Log("PASS: Verification history retrieved")
	t.Log("PASS: Exactly 12 verification records preserved")

	_, err = service.History(
		ctx,
		otherUser,
		beneficiary,
	)

	if !errors.Is(err, ErrBeneficiaryNotFound) {
		t.Fatal("Cross-user history access was allowed")
	}

	t.Log("PASS: Verification history ownership protected")

	// Verification history must not authorize financial execution.

	var verified bool
	var recipientMissing bool

	err = tx.QueryRow(ctx, `
        SELECT
            is_verified,
            recipient_code IS NULL
        FROM pg_temp.beneficiaries
        WHERE id =
            '00000000-0000-4000-8000-000000000002'
    `).Scan(&verified, &recipientMissing)

	if err != nil || verified || !recipientMissing {
		t.Fatal("Unexpected financial authorization")
	}

	t.Log("PASS: Financial eligibility remains unchanged")
	t.Log("PASS: No recipient code fabricated")

	// Test renewal using synthetic beneficiary authorization.
	execute(`
        UPDATE pg_temp.beneficiaries
        SET is_verified = TRUE,
            provider = 'squad',
            recipient_code = 'synthetic-renewal-recipient'
    `)

	renewalQueries := db.New(verificationTestTx{Tx: tx})

	renewalDestination, err := renewalQueries.GetUserBeneficiary(
		ctx,
		db.GetUserBeneficiaryParams{
			ID:     first.Verification.BeneficiaryID,
			UserID: first.Verification.UserID,
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	checkEvidence := func() error {
		return ValidatePaymentEvidence(
			ctx,
			renewalQueries,
			renewalDestination,
			"squad",
			"sandbox",
		)
	}

	if err := checkEvidence(); err != nil {
		t.Fatalf("Expected valid initial evidence: %v", err)
	}

	execute(`
        UPDATE pg_temp.beneficiary_verifications
        SET created_at = statement_timestamp() - INTERVAL '31 days',
            verified_at = statement_timestamp() - INTERVAL '31 days',
            updated_at = statement_timestamp() - INTERVAL '31 days'
        WHERE status = 'verified'
    `)

	if err := checkEvidence(); !errors.Is(err, ErrBeneficiaryEvidence) {
		t.Fatalf("Expired evidence was not rejected: %v", err)
	}

	t.Log("PASS: Expired verification evidence rejected")

	before = provider.calls

	replayedRenewal, err := service.Verify(
		ctx, user, beneficiary, requestID(15),
	)

	if err != nil || !replayedRenewal.Replayed ||
		provider.calls != before {
		t.Fatal("Old verification request replay failed")
	}

	if err := checkEvidence(); !errors.Is(err, ErrBeneficiaryEvidence) {
		t.Fatal("Replaying expired verification restored evidence")
	}

	t.Log("PASS: Old request replay cannot renew evidence")

	previousAttempt, err := renewalQueries.GetLatestBeneficiaryVerification(
		ctx,
		db.GetLatestBeneficiaryVerificationParams{
			UserID:        renewalDestination.UserID,
			BeneficiaryID: renewalDestination.ID,
		},
	)

	if err != nil || !previousAttempt.AttemptOrder.Valid {
		t.Fatal("Previous verification ordering missing")
	}

	verify(16, "verified", "")

	renewedAttempt, err := renewalQueries.GetLatestBeneficiaryVerification(
		ctx,
		db.GetLatestBeneficiaryVerificationParams{
			UserID:        renewalDestination.UserID,
			BeneficiaryID: renewalDestination.ID,
		},
	)

	if err != nil || !renewedAttempt.AttemptOrder.Valid ||
		renewedAttempt.AttemptOrder.Int64 <= previousAttempt.AttemptOrder.Int64 {
		t.Fatal("Renewed verification attempt ordering invalid")
	}

	if err := checkEvidence(); err != nil {
		t.Fatalf("Fresh verification evidence rejected: %v", err)
	}

	t.Log("PASS: Already verified beneficiary renewed successfully")
	t.Log("PASS: Renewal received a higher attempt order")
	t.Log("PASS: Fresh verification restored evidence")

	validatedEvidence, err := GetValidatedPaymentEvidence(
		ctx,
		renewalQueries,
		renewalDestination,
		"squad",
		"sandbox",
	)

	if err != nil {
		t.Fatalf("Evidence retrieval failed: %v", err)
	}

	if validatedEvidence.ID != renewedAttempt.ID ||
		validatedEvidence.UserID != renewalDestination.UserID ||
		validatedEvidence.BeneficiaryID != renewalDestination.ID ||
		validatedEvidence.AttemptOrder != renewedAttempt.AttemptOrder ||
		validatedEvidence.Provider != "squad" ||
		validatedEvidence.Environment != "sandbox" ||
		validatedEvidence.Status != "verified" ||
		len(validatedEvidence.DetailsFingerprint) != 32 {
		t.Fatal("Incorrect verification evidence returned")
	}

	if validatedEvidence.ID == previousAttempt.ID {
		t.Fatal("Older verification evidence returned")
	}

	t.Log("PASS: Exact verification evidence retrieved")
	t.Log("PASS: Latest verification identity confirmed")
	t.Log("PASS: Older verification evidence excluded")

	// A newer unsuccessful attempt must invalidate older evidence.
	provider.err = context.DeadlineExceeded

	verify(17, "failed", "request_timeout")

	provider.err = nil

	if err := checkEvidence(); !errors.Is(err, ErrBeneficiaryEvidence) {
		t.Fatal("Newer failed verification did not block evidence")
	}

	t.Log("PASS: Newer failed verification blocked older evidence")

	rejectedEvidence, err := GetValidatedPaymentEvidence(
		ctx,
		renewalQueries,
		renewalDestination,
		"squad",
		"sandbox",
	)

	if !errors.Is(err, ErrBeneficiaryEvidence) {
		t.Fatalf("Expected evidence rejection: %v", err)
	}

	if rejectedEvidence.ID.Valid ||
		rejectedEvidence.AttemptOrder.Valid ||
		len(rejectedEvidence.DetailsFingerprint) != 0 {
		t.Fatal("Rejected verification returned usable evidence")
	}

	t.Log("PASS: Failed verification returned no usable evidence")

	verify(18, "verified", "")

	if err := checkEvidence(); err != nil {
		t.Fatalf("Verification recovery failed: %v", err)
	}

	var renewalVerified bool
	var renewalRecipient string

	err = tx.QueryRow(ctx, `
        SELECT is_verified, recipient_code
        FROM pg_temp.beneficiaries
    `).Scan(&renewalVerified, &renewalRecipient)

	if err != nil || !renewalVerified ||
		renewalRecipient != "synthetic-renewal-recipient" {
		t.Fatal("Renewal changed financial authorization")
	}

	t.Log("PASS: Verification recovered after failed attempt")
	t.Log("PASS: Existing recipient authorization preserved")

	// Test malformed pending timestamps using isolated savepoints.
	timestampCases := []struct {
		name         string
		created      string
		updated      string
		shouldExpire bool
	}{
		{
			"Future creation timestamp",
			"statement_timestamp() + INTERVAL '1 hour'",
			"statement_timestamp() + INTERVAL '1 hour'",
			false,
		},
		{
			"Future update timestamp",
			"statement_timestamp() - INTERVAL '1 minute'",
			"statement_timestamp() + INTERVAL '1 hour'",
			false,
		},
		{
			"Expired claim with future update",
			"statement_timestamp() - INTERVAL '10 minutes'",
			"statement_timestamp() + INTERVAL '1 hour'",
			false,
		},
		{
			"Positive infinite timestamp",
			"'infinity'::timestamptz",
			"'infinity'::timestamptz",
			false,
		},
		{
			"Negative infinite timestamp",
			"'-infinity'::timestamptz",
			"'-infinity'::timestamptz",
			false,
		},
		{
			"Normally expired claim",
			"statement_timestamp() - INTERVAL '10 minutes'",
			"statement_timestamp() - INTERVAL '10 minutes'",
			true,
		},
	}

	for _, tc := range timestampCases {
		t.Run(tc.name, func(t *testing.T) {
			nested, err := tx.Begin(ctx)

			if err != nil {
				t.Fatal(err)
			}

			defer nested.Rollback(ctx)

			statement := `
                INSERT INTO pg_temp.beneficiary_verifications (
                    user_id,
                    beneficiary_id,
                    provider,
                    environment,
                    bank_code,
                    request_id,
                    status,
                    created_at,
                    updated_at
                )
                VALUES (
                    $1, $2, 'squad', 'sandbox',
                    '100004', gen_random_uuid(),
                    'pending', ` + tc.created + `, ` +
				tc.updated + `
                )
            `

			_, err = nested.Exec(
				ctx,
				statement,
				renewalDestination.UserID,
				renewalDestination.ID,
			)

			if err != nil {
				t.Fatal(err)
			}

			queries := db.New(
				verificationTestTx{Tx: nested},
			)

			pending, err := queries.GetPendingBeneficiaryVerification(
				ctx,
				db.GetPendingBeneficiaryVerificationParams{
					UserID:        renewalDestination.UserID,
					BeneficiaryID: renewalDestination.ID,
				},
			)

			if err != nil {
				t.Fatal(err)
			}

			timestampFingerprint, err := DetailsFingerprint(
				renewalDestination,
				"squad",
				"sandbox",
			)

			if err != nil {
				t.Fatal(err)
			}

			_, err = queries.CompleteBeneficiaryVerification(
				ctx,
				db.CompleteBeneficiaryVerificationParams{
					ID:                    pending.ID,
					UserID:                pending.UserID,
					BeneficiaryID:         pending.BeneficiaryID,
					RequestID:             pending.RequestID,
					ExpectedBankCode:      renewalDestination.BankCode,
					ExpectedAccountNumber: renewalDestination.AccountNumber,
					ExpectedAccountName:   renewalDestination.AccountName,
					DetailsFingerprint:    timestampFingerprint,
				},
			)

			if !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("Invalid timestamp accepted during completion: %v", err)
			}

			_, err = queries.RecordBeneficiaryVerificationMismatch(
				ctx,
				db.RecordBeneficiaryVerificationMismatchParams{
					ID:            pending.ID,
					UserID:        pending.UserID,
					BeneficiaryID: pending.BeneficiaryID,
					RequestID:     pending.RequestID,
				},
			)

			if !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("Invalid timestamp accepted during mismatch: %v", err)
			}

			_, err = queries.FailBeneficiaryVerification(
				ctx,
				db.FailBeneficiaryVerificationParams{
					ID:            pending.ID,
					UserID:        pending.UserID,
					BeneficiaryID: pending.BeneficiaryID,
					RequestID:     pending.RequestID,
					FailureReason: "provider_unavailable",
				},
			)

			if !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("Invalid timestamp accepted during failure: %v", err)
			}

			t.Log("PASS: All terminal timestamp guards validated")

			_, err = queries.ExpirePendingBeneficiaryVerification(
				ctx,
				db.ExpirePendingBeneficiaryVerificationParams{
					UserID:        renewalDestination.UserID,
					BeneficiaryID: renewalDestination.ID,
				},
			)

			if tc.shouldExpire {
				if err != nil {
					t.Fatalf("Valid expired claim not recovered: %v", err)
				}
			} else {
				if !errors.Is(err, pgx.ErrNoRows) {
					t.Fatalf("Malformed claim unexpectedly expired: %v", err)
				}
			}

			var status string

			err = nested.QueryRow(ctx, `
                SELECT status
                FROM pg_temp.beneficiary_verifications
                WHERE id = $1
            `, pending.ID).Scan(&status)

			if err != nil {
				t.Fatal(err)
			}

			expectedStatus := "pending"

			if tc.shouldExpire {
				expectedStatus = "failed"
			}

			if status != expectedStatus {
				t.Fatalf("Unexpected claim status: %s", status)
			}

			// Neither pending nor expired failed attempts may
			// authorize financial execution using older evidence.
			err = ValidatePaymentEvidence(
				ctx,
				queries,
				renewalDestination,
				"squad",
				"sandbox",
			)

			if !errors.Is(err, ErrBeneficiaryEvidence) {
				t.Fatalf("Invalid attempt authorized evidence: %v", err)
			}

			t.Logf("PASS: %s safely handled", tc.name)
		})
	}

	if err := checkEvidence(); err != nil {
		t.Fatalf("Timestamp test rollback changed valid evidence: %v", err)
	}

	t.Log("PASS: Pending timestamp guards validated")

	if err := tx.Rollback(ctx); err != nil {
		t.Fatal("Test transaction rollback failed")
	}

	t.Log("PASS: All synthetic verification records rolled back")
	t.Log("PASS: No external Squad requests initiated")
	t.Log("PASS: Verification service integration completed")
}
