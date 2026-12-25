//go:build paysplit_integration

package beneficiary

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"paysplit/internal/database"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestBeneficiaryVerificationSchemaIntegration(t *testing.T) {

	if os.Getenv("RUN_BENEFICIARY_SCHEMA_INTEGRATION") != "1" {
		t.Skip("Beneficiary verification schema test disabled")
	}

	databaseURL := os.Getenv("DATABASE_URL")

	if databaseURL == "" {
		t.Fatal("DATABASE_URL is missing")
	}

	migration, err := os.ReadFile(
		"../../../db/migrations/20261222223000_create_beneficiary_verifications.sql",
	)

	if err != nil {
		t.Fatal("Unable to read verification migration")
	}

	source := strings.ReplaceAll(
		string(migration),
		"\r\n",
		"\n",
	)

	sections := strings.Split(source, "-- +goose Down")

	if len(sections) != 2 ||
		!strings.Contains(sections[0], "-- +goose Up") {
		t.Fatal("Unexpected migration structure")
	}

	var randomBytes [12]byte

	if _, err := rand.Read(randomBytes[:]); err != nil {
		t.Fatal("Unable to generate test schema identifier")
	}

	schema := "bvtest_" + hex.EncodeToString(randomBytes[:])

	quotedSchema := pgx.Identifier{schema}.Sanitize()

	up := strings.ReplaceAll(
		sections[0],
		"public.",
		quotedSchema+".",
	)

	down := strings.ReplaceAll(
		sections[1],
		"public.",
		quotedSchema+".",
	)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		3*time.Minute,
	)
	defer cancel()

	pool, err := database.Connect(ctx, databaseURL)

	if err != nil {
		t.Fatal("Database connection failed")
	}

	defer pool.Close()

	t.Log("PASS: PostgreSQL connection established")

	tx, err := pool.Begin(ctx)

	if err != nil {
		t.Fatal("Unable to begin test transaction")
	}

	defer func() {
		cleanup, stop := context.WithTimeout(
			context.Background(),
			15*time.Second,
		)
		defer stop()

		_ = tx.Rollback(cleanup)
	}()

	exec := func(statement string) {
		t.Helper()

		if _, err := tx.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}

	exec("SET LOCAL lock_timeout = '5s'")
	exec("SET LOCAL statement_timeout = '30s'")

	exec("CREATE SCHEMA " + quotedSchema)

	exec(
		"SET LOCAL search_path TO " +
			quotedSchema + ", pg_catalog",
	)

	t.Log("PASS: Isolated test schema created")

	// Copy the beneficiary table structure without customer data.
	exec(`
        CREATE TABLE beneficiaries (
            LIKE public.beneficiaries
            INCLUDING DEFAULTS
            INCLUDING CONSTRAINTS
            INCLUDING INDEXES
        )
    `)

	t.Log("PASS: Beneficiary structure copied without records")

	exec(up)

	t.Log("PASS: Verification migration applied in isolation")

	exec(`
        INSERT INTO beneficiaries (
            id,
            user_id,
            name,
            bank_name,
            bank_code,
            account_name,
            account_number
        )
        VALUES (
            '00000000-0000-4000-8000-000000000001',
            '00000000-0000-4000-8000-000000000002',
            'Synthetic Beneficiary',
            'Integration Test Bank',
            '100004',
            'TEST BENEFICIARY',
            '0123456789'
        )
    `)

	t.Log("PASS: Synthetic beneficiary created")

	expectError := func(
		label string,
		statement string,
		expectedCode string,
		expectedConstraint string,
	) {
		t.Helper()

		savepoint, err := tx.Begin(ctx)

		if err != nil {
			t.Fatal(err)
		}

		_, requestErr := savepoint.Exec(ctx, statement)

		if err := savepoint.Rollback(ctx); err != nil {
			t.Fatal(err)
		}

		if requestErr == nil {
			t.Fatalf("%s unexpectedly succeeded", label)
		}

		var pgErr *pgconn.PgError

		if !errors.As(requestErr, &pgErr) {
			t.Fatalf("%s returned unexpected error", label)
		}

		if pgErr.Code != expectedCode {
			t.Fatalf(
				"%s expected SQLSTATE %s, got %s: %s",
				label,
				expectedCode,
				pgErr.Code,
				pgErr.Message,
			)
		}

		if expectedConstraint != "" &&
			pgErr.ConstraintName != expectedConstraint {
			t.Fatalf(
				"%s unexpected constraint: %s",
				label,
				pgErr.ConstraintName,
			)
		}

		if expectedCode == "P0001" &&
			pgErr.Message !=
				"Cannot remove non-empty beneficiary verification history" {
			t.Fatal("Unexpected rollback rejection")
		}

		t.Logf("PASS: %s", label)
	}

	pending := `
        INSERT INTO beneficiary_verifications (
            user_id,
            beneficiary_id,
            provider,
            environment,
            bank_code,
            request_id,
            status
        )
        VALUES (
            '00000000-0000-4000-8000-000000000002',
            '00000000-0000-4000-8000-000000000001',
            'squad',
            'sandbox',
            '100004',
            '00000000-0000-4000-8000-000000000003',
            'pending'
        )
    `

	expectError(
		"Cross-user verification rejected",
		strings.Replace(
			pending,
			"00000000-0000-4000-8000-000000000002",
			"00000000-0000-4000-8000-000000000099",
			1,
		),
		"23503",
		"fk_beneficiary_verification_owner",
	)

	expectError(
		"Live environment rejected",
		strings.Replace(
			pending,
			"'sandbox'",
			"'live'",
			1,
		),
		"23514",
		"",
	)

	expectError(
		"Unsupported provider rejected",
		strings.Replace(
			pending,
			"'squad'",
			"'unknown'",
			1,
		),
		"23514",
		"",
	)

	expectError(
		"Invalid bank code rejected",
		strings.Replace(
			pending,
			"'100004'",
			"'ABC123'",
			1,
		),
		"23514",
		"",
	)

	expectError(
		"Invalid verification status rejected",
		strings.Replace(
			pending,
			"'pending'",
			"'approved'",
			1,
		),
		"23514",
		"",
	)

	exec(pending)

	t.Log("PASS: Pending verification accepted")

	secondRequest := strings.Replace(
		pending,
		"00000000-0000-4000-8000-000000000003",
		"00000000-0000-4000-8000-000000000004",
		1,
	)

	expectError(
		"Duplicate pending verification rejected",
		secondRequest,
		"23505",
		"uq_beneficiary_verifications_pending",
	)

	expectError(
		"Verification without name matching rejected",
		`
        UPDATE beneficiary_verifications
        SET status = 'verified',
            verified_at = NOW(),
            updated_at = NOW()
        WHERE status = 'pending'
        `,
		"23514",
		"chk_beneficiary_verification_state",
	)

	expectError(
		"Verification without timestamp rejected",
		`
        UPDATE beneficiary_verifications
        SET status = 'verified',
            name_matched = TRUE
        WHERE status = 'pending'
        `,
		"23514",
		"chk_beneficiary_verification_state",
	)

	expectError(
		"Unapproved failure reason rejected",
		`
        UPDATE beneficiary_verifications
        SET status = 'failed',
            failure_reason = 'unapproved_error'
        WHERE status = 'pending'
        `,
		"23514",
		"chk_beneficiary_verification_failure",
	)

	expectError(
		"Invalid verification timestamp rejected",
		`
        UPDATE beneficiary_verifications
        SET status = 'verified',
            name_matched = TRUE,
            verified_at = NOW() - INTERVAL '1 day',
            updated_at = NOW()
        WHERE status = 'pending'
        `,
		"23514",
		"chk_beneficiary_verification_dates",
	)

	exec(`
        UPDATE beneficiary_verifications
        SET status = 'verified',
            name_matched = TRUE,
            verified_at = NOW(),
            updated_at = NOW()
        WHERE status = 'pending'
    `)

	var verified int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM beneficiary_verifications
        WHERE status = 'verified'
        AND name_matched IS TRUE
        AND verified_at IS NOT NULL
        AND failure_reason IS NULL
    `).Scan(&verified)

	if err != nil || verified != 1 {
		t.Fatal("Valid verification was not preserved")
	}

	t.Log("PASS: Successful verification recorded")

	expectError(
		"Duplicate request identifier rejected",
		pending,
		"23505",
		"uq_beneficiary_verification_request",
	)

	exec(secondRequest)

	t.Log("PASS: New request allowed after completion")

	exec(`
        UPDATE beneficiary_verifications
        SET status = 'mismatch',
            name_matched = FALSE,
            failure_reason = 'name_mismatch',
            updated_at = NOW()
        WHERE status = 'pending'
    `)

	t.Log("PASS: Name mismatch recorded")

	thirdRequest := strings.Replace(
		pending,
		"00000000-0000-4000-8000-000000000003",
		"00000000-0000-4000-8000-000000000005",
		1,
	)

	exec(thirdRequest)

	exec(`
        UPDATE beneficiary_verifications
        SET status = 'failed',
            failure_reason = 'provider_unavailable',
            updated_at = NOW()
        WHERE status = 'pending'
    `)

	t.Log("PASS: Provider failure recorded")

	var total int
	var successful int
	var mismatched int
	var failed int

	err = tx.QueryRow(ctx, `
        SELECT
            COUNT(*),
            COUNT(*) FILTER (WHERE status = 'verified'),
            COUNT(*) FILTER (WHERE status = 'mismatch'),
            COUNT(*) FILTER (WHERE status = 'failed')
        FROM beneficiary_verifications
    `).Scan(
		&total,
		&successful,
		&mismatched,
		&failed,
	)

	if err != nil ||
		total != 3 ||
		successful != 1 ||
		mismatched != 1 ||
		failed != 1 {
		t.Fatal("Incorrect verification history")
	}

	t.Log("PASS: Verification history preserved")

	var beneficiaryVerified bool

	err = tx.QueryRow(ctx, `
        SELECT is_verified
        FROM beneficiaries
        WHERE id =
            '00000000-0000-4000-8000-000000000001'
    `).Scan(&beneficiaryVerified)

	if err != nil || beneficiaryVerified {
		t.Fatal("Verification history authorized a beneficiary")
	}

	t.Log("PASS: Financial eligibility remains unchanged")

	var rlsEnabled bool
	var anonymousAccess bool
	var authenticatedAccess bool

	err = tx.QueryRow(ctx, `
        SELECT
            c.relrowsecurity,
            has_table_privilege(
                'anon',
                c.oid,
                'SELECT, INSERT, UPDATE, DELETE'
            ),
            has_table_privilege(
                'authenticated',
                c.oid,
                'SELECT, INSERT, UPDATE, DELETE'
            )
        FROM pg_catalog.pg_class c
        JOIN pg_catalog.pg_namespace n
            ON n.oid = c.relnamespace
        WHERE n.nspname = $1
        AND c.relname = 'beneficiary_verifications'
    `, schema).Scan(
		&rlsEnabled,
		&anonymousAccess,
		&authenticatedAccess,
	)

	if err != nil {
		t.Fatal(err)
	}

	if !rlsEnabled {
		t.Fatal("Row-level security is disabled")
	}

	if anonymousAccess || authenticatedAccess {
		t.Fatal("Unexpected direct client database permissions")
	}

	t.Log("PASS: Row-level security enabled")
	t.Log("PASS: Anonymous database access restricted")
	t.Log("PASS: Authenticated direct access restricted")

	expectError(
		"Deletion of beneficiary with history rejected",
		`DELETE FROM beneficiaries`,
		"23503",
		"fk_beneficiary_verification_owner",
	)

	expectError(
		"Non-empty verification history protected from rollback",
		down,
		"P0001",
		"",
	)

	evidenceMigration, err := os.ReadFile(
		"../../../db/migrations/20261225062627_bind_beneficiary_verification_evidence.sql",
	)

	if err != nil {
		t.Fatal(err)
	}

	evidenceUp, evidenceDown, ok := strings.Cut(
		strings.ReplaceAll(string(evidenceMigration), "\r\n", "\n"),
		"-- +goose Down",
	)

	if !ok || !strings.Contains(evidenceUp, "-- +goose Up") {
		t.Fatal("Invalid evidence migration structure")
	}

	evidenceUp = strings.ReplaceAll(
		evidenceUp, "public.", quotedSchema+".",
	)

	evidenceDown = strings.ReplaceAll(
		evidenceDown, "public.", quotedSchema+".",
	)

	exec(evidenceUp)

	t.Log("PASS: Evidence migration applied in isolation")

	var legacyCount int

	err = tx.QueryRow(ctx, `
    SELECT COUNT(*)
    FROM beneficiary_verifications
    WHERE status = 'verified'
    AND details_fingerprint IS NULL
`).Scan(&legacyCount)

	if err != nil || legacyCount != 1 {
		t.Fatal("Legacy verification was not preserved")
	}

	t.Log("PASS: Legacy verification preserved without fabricated evidence")

	expectError(
		"Short fingerprint rejected",
		`
    UPDATE beneficiary_verifications
    SET details_fingerprint = decode(repeat('ab', 31), 'hex')
    WHERE status = 'verified'
    `,
		"23514",
		"chk_beneficiary_evidence_fingerprint",
	)

	expectError(
		"Oversized fingerprint rejected",
		`
    UPDATE beneficiary_verifications
    SET details_fingerprint = decode(repeat('ab', 33), 'hex')
    WHERE status = 'verified'
    `,
		"23514",
		"chk_beneficiary_evidence_fingerprint",
	)

	expectError(
		"Mismatch cannot store successful evidence",
		`
    UPDATE beneficiary_verifications
    SET details_fingerprint = decode(repeat('ab', 32), 'hex')
    WHERE status = 'mismatch'
    `,
		"23514",
		"chk_beneficiary_evidence_fingerprint",
	)

	expectError(
		"Failed verification cannot store successful evidence",
		`
    UPDATE beneficiary_verifications
    SET details_fingerprint = decode(repeat('ab', 32), 'hex')
    WHERE status = 'failed'
    `,
		"23514",
		"chk_beneficiary_evidence_fingerprint",
	)

	exec(pending[:0] + strings.Replace(
		pending,
		"00000000-0000-4000-8000-000000000003",
		"00000000-0000-4000-8000-000000000006",
		1,
	))

	expectError(
		"Pending verification cannot store successful evidence",
		`
    UPDATE beneficiary_verifications
    SET details_fingerprint = decode(repeat('ab', 32), 'hex')
    WHERE status = 'pending'
    `,
		"23514",
		"chk_beneficiary_evidence_fingerprint",
	)

	exec(`
    UPDATE beneficiary_verifications
    SET details_fingerprint = decode(repeat('ab', 32), 'hex')
    WHERE status = 'verified'
`)

	var evidenceCount int

	err = tx.QueryRow(ctx, `
    SELECT COUNT(*)
    FROM beneficiary_verifications
    WHERE status = 'verified'
    AND octet_length(details_fingerprint) = 32
`).Scan(&evidenceCount)

	if err != nil || evidenceCount != 1 {
		t.Fatal("Valid fingerprint was not stored")
	}

	t.Log("PASS: Valid 32-byte fingerprint accepted")

	evidenceSavepoint, err := tx.Begin(ctx)

	if err != nil {
		t.Fatal(err)
	}

	_, rollbackErr := evidenceSavepoint.Exec(ctx, evidenceDown)

	if err := evidenceSavepoint.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	var evidencePgErr *pgconn.PgError

	if !errors.As(rollbackErr, &evidencePgErr) ||
		evidencePgErr.Code != "P0001" ||
		evidencePgErr.Message != "Cannot remove stored beneficiary verification evidence" {
		t.Fatal("Stored evidence was not protected from rollback")
	}

	t.Log("PASS: Stored verification evidence protected from rollback")

	// Validate the attempt ordering migration in isolation.
	orderingMigration, err := os.ReadFile(
		"../../../db/migrations/20261225083908_add_verification_attempt_order.sql",
	)

	if err != nil {
		t.Fatal(err)
	}

	orderingUp, orderingDown, orderingOK := strings.Cut(
		strings.ReplaceAll(string(orderingMigration), "\r\n", "\n"),
		"-- +goose Down",
	)

	if !orderingOK ||
		!strings.Contains(orderingUp, "-- +goose Up") {
		t.Fatal("Invalid attempt ordering migration structure")
	}

	orderingUp = strings.ReplaceAll(
		orderingUp, "public.", quotedSchema+".",
	)

	orderingDown = strings.ReplaceAll(
		orderingDown, "public.", quotedSchema+".",
	)

	exec(orderingUp)

	t.Log("PASS: Attempt ordering migration applied")

	var legacyOrderingCount int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM beneficiary_verifications
        WHERE attempt_order IS NULL
    `).Scan(&legacyOrderingCount)

	if err != nil || legacyOrderingCount != 4 {
		t.Fatal("Legacy verification ordering was fabricated")
	}

	t.Log("PASS: Legacy records preserved without fabricated ordering")

	// Finish the existing synthetic pending request.
	exec(`
        UPDATE beneficiary_verifications
        SET status = 'failed',
            failure_reason = 'provider_unavailable',
            updated_at = NOW()
        WHERE status = 'pending'
    `)

	orderedRequestOne := strings.Replace(
		pending,
		"00000000-0000-4000-8000-000000000003",
		"00000000-0000-4000-8000-000000000007",
		1,
	)

	exec(orderedRequestOne)

	var firstOrder int64

	err = tx.QueryRow(ctx, `
        SELECT attempt_order
        FROM beneficiary_verifications
        WHERE request_id =
            '00000000-0000-4000-8000-000000000007'
    `).Scan(&firstOrder)

	if err != nil || firstOrder <= 0 {
		t.Fatal("Automatic attempt ordering failed")
	}

	t.Log("PASS: Automatic positive attempt order generated")

	exec(`
        UPDATE beneficiary_verifications
        SET status = 'failed',
            failure_reason = 'provider_unavailable',
            updated_at = NOW()
        WHERE status = 'pending'
    `)

	orderedRequestTwo := strings.Replace(
		pending,
		"00000000-0000-4000-8000-000000000003",
		"00000000-0000-4000-8000-000000000008",
		1,
	)

	exec(orderedRequestTwo)

	var secondOrder int64

	err = tx.QueryRow(ctx, `
        SELECT attempt_order
        FROM beneficiary_verifications
        WHERE request_id =
            '00000000-0000-4000-8000-000000000008'
    `).Scan(&secondOrder)

	if err != nil || secondOrder <= firstOrder {
		t.Fatal("Attempt ordering did not increase")
	}

	t.Log("PASS: New verification received higher attempt order")

	expectError(
		"Zero attempt order rejected",
		`
        UPDATE beneficiary_verifications
        SET attempt_order = 0
        WHERE status = 'pending'
        `,
		"23514",
		"chk_verification_attempt_order",
	)

	expectError(
		"Negative attempt order rejected",
		`
        UPDATE beneficiary_verifications
        SET attempt_order = -1
        WHERE status = 'pending'
        `,
		"23514",
		"chk_verification_attempt_order",
	)

	expectError(
		"Duplicate attempt order rejected",
		`
        UPDATE beneficiary_verifications
        SET attempt_order = (
            SELECT attempt_order
            FROM beneficiary_verifications
            WHERE request_id =
                '00000000-0000-4000-8000-000000000007'
        )
        WHERE request_id =
            '00000000-0000-4000-8000-000000000008'
        `,
		"23505",
		"uq_verification_attempt_order",
	)

	// Ensure ordering remains reliable when timestamps are identical.
	var latestRequest string

	err = tx.QueryRow(ctx, `
        SELECT request_id::text
        FROM beneficiary_verifications
        WHERE attempt_order IS NOT NULL
        ORDER BY attempt_order DESC
        LIMIT 1
    `).Scan(&latestRequest)

	if err != nil ||
		latestRequest != "00000000-0000-4000-8000-000000000008" {
		t.Fatal("Latest verification attempt selection failed")
	}

	var identicalTimestamps bool

	err = tx.QueryRow(ctx, `
        SELECT COUNT(DISTINCT created_at) = 1
        FROM beneficiary_verifications
        WHERE attempt_order IS NOT NULL
    `).Scan(&identicalTimestamps)

	if err != nil || !identicalTimestamps {
		t.Fatal("Expected identical synthetic creation timestamps")
	}

	t.Log("PASS: Latest attempt selected despite identical timestamps")

	// Direct client roles must not control the sequence.
	var anonymousSequenceAccess bool
	var authenticatedSequenceAccess bool

	err = tx.QueryRow(ctx, `
        SELECT
            has_sequence_privilege(
                'anon', c.oid, 'USAGE, SELECT, UPDATE'
            ),
            has_sequence_privilege(
                'authenticated', c.oid, 'USAGE, SELECT, UPDATE'
            )
        FROM pg_catalog.pg_class c
        JOIN pg_catalog.pg_namespace n
            ON n.oid = c.relnamespace
        WHERE n.nspname = $1
        AND c.relname = 'beneficiary_verification_attempt_seq'
        AND c.relkind = 'S'
    `, schema).Scan(
		&anonymousSequenceAccess,
		&authenticatedSequenceAccess,
	)

	if err != nil ||
		anonymousSequenceAccess ||
		authenticatedSequenceAccess {
		t.Fatal("Unexpected client sequence permissions")
	}

	t.Log("PASS: Direct client sequence access restricted")

	// Rollback must refuse to remove recorded attempt ordering.
	orderingSavepoint, err := tx.Begin(ctx)

	if err != nil {
		t.Fatal(err)
	}

	_, orderingRollbackErr := orderingSavepoint.Exec(
		ctx, orderingDown,
	)

	if err := orderingSavepoint.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	var orderingPgErr *pgconn.PgError

	if !errors.As(orderingRollbackErr, &orderingPgErr) ||
		orderingPgErr.Code != "P0001" ||
		orderingPgErr.Message != "Cannot remove recorded verification attempt ordering" {
		t.Fatal("Recorded attempt ordering was not protected")
	}

	t.Log("PASS: Recorded attempt ordering protected from rollback")

	// Remove only the new synthetic records in the isolated schema.
	exec(`
        DELETE FROM beneficiary_verifications
        WHERE request_id IN (
            '00000000-0000-4000-8000-000000000007',
            '00000000-0000-4000-8000-000000000008'
        )
    `)

	exec(orderingDown)

	var orderingColumnRemoved bool
	var orderingSequenceRemoved bool

	err = tx.QueryRow(ctx, `
        SELECT
            NOT EXISTS (
                SELECT 1
                FROM information_schema.columns
                WHERE table_schema = $1
                AND table_name = 'beneficiary_verifications'
                AND column_name = 'attempt_order'
            ),
            NOT EXISTS (
                SELECT 1
                FROM pg_catalog.pg_class c
                JOIN pg_catalog.pg_namespace n
                    ON n.oid = c.relnamespace
                WHERE n.nspname = $1
                AND c.relname = 'beneficiary_verification_attempt_seq'
            )
    `, schema).Scan(
		&orderingColumnRemoved,
		&orderingSequenceRemoved,
	)

	if err != nil ||
		!orderingColumnRemoved ||
		!orderingSequenceRemoved {
		t.Fatal("Attempt ordering migration rollback failed")
	}

	var preservedLegacyRecords int

	err = tx.QueryRow(ctx, `
        SELECT COUNT(*)
        FROM beneficiary_verifications
    `).Scan(&preservedLegacyRecords)

	if err != nil || preservedLegacyRecords != 4 {
		t.Fatal("Attempt ordering rollback damaged legacy history")
	}

	t.Log("PASS: Attempt ordering column removed safely")
	t.Log("PASS: Owned sequence removed safely")
	t.Log("PASS: Legacy verification history preserved")
	t.Log("PASS: Attempt ordering migration rollback successful")

	// Clear synthetic evidence only inside the isolated test schema.
	exec(`
    UPDATE beneficiary_verifications
    SET details_fingerprint = NULL
    WHERE status = 'verified'
`)

	exec(evidenceDown)

	var evidenceColumnRemoved bool

	err = tx.QueryRow(ctx, `
    SELECT NOT EXISTS (
        SELECT 1
        FROM information_schema.columns
        WHERE table_schema = $1
        AND table_name = 'beneficiary_verifications'
        AND column_name = 'details_fingerprint'
    )
`, schema).Scan(&evidenceColumnRemoved)

	if err != nil || !evidenceColumnRemoved {
		t.Fatal("Evidence migration rollback failed")
	}

	t.Log("PASS: Evidence migration rollback successful")

	// Remove synthetic rows only from the isolated schema.
	exec("DELETE FROM beneficiary_verifications")

	exec(down)

	var tableRemoved bool

	err = tx.QueryRow(ctx, `
        SELECT NOT EXISTS (
            SELECT 1
            FROM pg_catalog.pg_class c
            JOIN pg_catalog.pg_namespace n
                ON n.oid = c.relnamespace
            WHERE n.nspname = $1
            AND c.relname = 'beneficiary_verifications'
        )
    `, schema).Scan(&tableRemoved)

	if err != nil || !tableRemoved {
		t.Fatal("Empty verification migration rollback failed")
	}

	t.Log("PASS: Empty verification table rollback successful")

	if err := tx.Rollback(ctx); err != nil {
		t.Fatal("Test transaction rollback failed")
	}

	var remaining bool

	err = pool.QueryRow(ctx, `
        SELECT EXISTS (
            SELECT 1
            FROM pg_catalog.pg_namespace
            WHERE nspname = $1
        )
    `, schema).Scan(&remaining)

	if err != nil || remaining {
		t.Fatal("Test schema cleanup failed")
	}

	t.Log("PASS: Temporary schema removed")
	t.Log("PASS: All synthetic fixtures rolled back")
	t.Log("PASS: Beneficiary verification schema validated")
}
