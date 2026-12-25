//go:build paysplit_integration

package beneficiary

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"paysplit/internal/integrations/squad"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Run with Test-PaySplitClaims.ps1 against a fresh, disposable local cluster.
type claimProbe struct {
	entered chan struct{}
	release chan struct{}
	first   atomic.Int32
	other   atomic.Int32
}

func (p *claimProbe) LookupBankAccount(ctx context.Context, bank, number string) (squad.BankAccountLookup, error) {
	switch number {
	case "0123456789":
		if p.first.Add(1) == 1 {
			close(p.entered)
			select {
			case <-p.release:
			case <-ctx.Done():
				return squad.BankAccountLookup{}, ctx.Err()
			}
		}
	case "0123456788":
		p.other.Add(1)
	default:
		return squad.BankAccountLookup{}, squad.ErrInvalidBankDetails
	}
	return squad.BankAccountLookup{
		BankCode: bank, AccountNumber: number, AccountName: "TEST BENEFICIARY",
	}, nil
}

func TestBeneficiaryConcurrentClaims(t *testing.T) {
	if os.Getenv("PAYSPLIT_RUN_LOCAL_CLAIMS") != "1" {
		t.Skip("requires a disposable local PostgreSQL cluster")
	}
	port, err := strconv.ParseUint(os.Getenv("PAYSPLIT_TEST_PORT"), 10, 16)
	password := os.Getenv("PAYSPLIT_TEST_PASSWORD")
	if err != nil || port < 1024 || len(password) != 32 {
		t.Fatal("missing disposable database settings")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	check := func(stage string, err error) {
		t.Helper()
		if err == nil {
			return
		}
		var pe *pgconn.PgError
		if errors.As(err, &pe) {
			t.Fatalf("%s: SQLSTATE %s, constraint %s", stage, pe.Code, pe.ConstraintName)
		}
		t.Fatalf("%s failed (%T)", stage, err)
	}

	// Never load .env or accept an application database URL.
	cfg, err := pgxpool.ParseConfig(fmt.Sprintf(
		"postgres://paysplit_probe@127.0.0.1:%d/postgres?sslmode=disable", port))
	check("parse local connection", err)
	cfg.ConnConfig.Password = password
	cfg.ConnConfig.Fallbacks = nil
	cfg.ConnConfig.ConnectTimeout = 4 * time.Second
	cfg.MaxConns = 5
	cfg.MinConns = 0
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	check("create pool", err)
	defer pool.Close()

	var fresh bool
	check("verify test cluster", pool.QueryRow(ctx, `
        SELECT current_user='paysplit_probe' AND current_database()='postgres'
        AND NOT EXISTS (SELECT FROM pg_class WHERE relnamespace='public'::regnamespace)
    `).Scan(&fresh))
	if !fresh {
		t.Fatal("refusing to use a non-empty or unexpected database")
	}

	exec := func(stage, sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		check(stage, err)
	}
	read := func(file string) string {
		t.Helper()
		b, e := os.ReadFile("../../../db/migrations/" + file)
		check("read migration", e)
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	tables := read("20261209100535_create_wallets_beneficiaries.sql")
	start := strings.Index(tables, "CREATE TABLE public.beneficiaries (")
	if start < 0 {
		t.Fatal("beneficiary DDL missing")
	}
	table, _, ok := strings.Cut(tables[start:], "\n);")
	if !ok {
		t.Fatal("beneficiary DDL boundary missing")
	}
	up, _, ok := strings.Cut(read("20261222223000_create_beneficiary_verifications.sql"), "-- +goose Down")
	if !ok || !strings.Contains(up, "-- +goose Up") {
		t.Fatal("verification migration boundary missing")
	}
	exec("test dependencies", `
        CREATE ROLE anon NOLOGIN;
        CREATE ROLE authenticated NOLOGIN;
        CREATE TABLE public.users(id uuid PRIMARY KEY);
    `)
	exec("beneficiaries", table+"\n);")
	exec("verification migration", up)

	evidenceUp, _, ok := strings.Cut(
		read("20261225062627_bind_beneficiary_verification_evidence.sql"),
		"-- +goose Down",
	)

	if !ok || !strings.Contains(evidenceUp, "-- +goose Up") {
		t.Fatal("Evidence migration boundary missing")
	}

	exec("verification evidence migration", evidenceUp)

	orderingUp, _, orderingOK := strings.Cut(
		read("20261225083908_add_verification_attempt_order.sql"),
		"-- +goose Down",
	)

	if !orderingOK || !strings.Contains(orderingUp, "-- +goose Up") {
		t.Fatal("Attempt ordering migration boundary missing")
	}

	exec("verification attempt ordering migration", orderingUp)

	const owner = "00000000-0000-4000-8000-000000000001"
	const a = "00000000-0000-4000-8000-000000000002"
	const b = "00000000-0000-4000-8000-000000000003"
	const r1 = "10000000-0000-4000-8000-000000000001"
	const r2 = "10000000-0000-4000-8000-000000000002"
	const r3 = "10000000-0000-4000-8000-000000000003"
	const r4 = "10000000-0000-4000-8000-000000000004"
	exec("owner", "INSERT INTO public.users(id) VALUES ($1)", owner)
	exec("synthetic beneficiaries", `
        INSERT INTO public.beneficiaries
            (user_id,id,name,bank_name,bank_code,account_name,account_number)
        VALUES ($1,$2,'First','Test Bank','100004','TEST BENEFICIARY','0123456789'),
               ($1,$3,'Second','Test Bank','100004','TEST BENEFICIARY','0123456788')
    `, owner, a, b)

	probe := &claimProbe{entered: make(chan struct{}), release: make(chan struct{})}
	service, err := NewVerificationService(pool, probe)
	check("service", err)

	// A deliberate test-only insert failure must leave no claim or provider call.
	exec("inject insert failure", `ALTER TABLE public.beneficiary_verifications
        ADD CONSTRAINT probe_reject CHECK (request_id <> '10000000-0000-4000-8000-000000000004')`)
	_, err = service.Verify(ctx, owner, a, r4)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23514" || pe.ConstraintName != "probe_reject" {
		t.Fatal("expected the injected check constraint failure")
	}
	var count int
	check("rollback count", pool.QueryRow(ctx, "SELECT count(*) FROM public.beneficiary_verifications").Scan(&count))
	if count != 0 || probe.first.Load() != 0 {
		t.Fatal("failed claim reached provider or persisted")
	}
	exec("remove failure", "ALTER TABLE public.beneficiary_verifications DROP CONSTRAINT probe_reject")
	t.Log("PASS: insert failure left no claim or provider enquiry")

	gate, err := pool.Begin(ctx)
	check("begin lock gate", err)
	var wg sync.WaitGroup
	run, stop := context.WithCancel(ctx)
	defer func() {
		stop()
		cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_ = gate.Rollback(cleanup)
		wg.Wait()
	}()
	var gatePID int32
	check("lock first beneficiary", gate.QueryRow(ctx,
		"SELECT pg_backend_pid() FROM public.beneficiaries WHERE id=$1 FOR UPDATE", a).Scan(&gatePID))

	type outcome struct {
		id     string
		result VerificationResult
		err    error
	}
	results := make(chan outcome, 2)
	for _, id := range []string{r1, r2} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			result, e := service.Verify(run, owner, a, id)
			results <- outcome{id, result, e}
		}(id)
	}
	// A row-lock queue can have a direct waiter and an indirect waiter.
	wait, end := context.WithTimeout(ctx, 10*time.Second)
	defer end()
	for {
		var blocked int
		err = pool.QueryRow(wait, `
            WITH RECURSIVE queue(pid) AS (
                SELECT $1::integer
                UNION
                SELECT s.pid FROM pg_stat_activity s JOIN queue q
                  ON q.pid = ANY(pg_blocking_pids(s.pid))
                WHERE s.datname=current_database() AND s.usename=current_user
                  AND s.query LIKE '%LockUserBeneficiary%'
            )
            SELECT count(*) FROM queue WHERE pid <> $1
        `, gatePID).Scan(&blocked)
		check("observe PostgreSQL waiters", err)
		if blocked == 2 {
			break
		}
		select {
		case result := <-results:
			check("premature completion", result.err)
			t.Fatal("request bypassed the row lock")
		case <-wait.Done():
			t.Fatal("did not observe two separate blocked database sessions")
		case <-time.After(25 * time.Millisecond):
		}
	}
	t.Log("PASS: two PostgreSQL sessions queued on the same row")
	check("release lock gate", gate.Commit(ctx))
	select {
	case <-probe.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("no provider enquiry after releasing lock")
	}
	next := func() outcome {
		t.Helper()
		select {
		case result := <-results:
			return result
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for verification")
		}
		return outcome{}
	}
	loser := next()
	if !errors.Is(loser.err, ErrVerificationInProgress) || probe.first.Load() != 1 {
		t.Fatal("competing request did not stop at the pending claim")
	}
	winner := r1
	if loser.id == r1 {
		winner = r2
	}
	_, err = service.Verify(ctx, owner, a, winner)
	if !errors.Is(err, ErrVerificationInProgress) || probe.first.Load() != 1 {
		t.Fatal("same-key retry bypassed pending protection")
	}
	t.Log("PASS: both same-key and different-key retries blocked during lookup")

	other, err := service.Verify(ctx, owner, b, r3)
	check("independent verification", err)
	if other.Replayed || other.Verification.Status != "verified" || probe.other.Load() != 1 {
		t.Fatal("independent beneficiary did not complete")
	}
	close(probe.release)
	won := next()
	check("winning request", won.err)
	if won.id != winner || won.result.Replayed || won.result.Verification.Status != "verified" {
		t.Fatal("wrong winner or final status")
	}
	replay, err := service.Verify(ctx, owner, a, winner)
	check("replay", err)
	if !replay.Replayed || replay.Verification.ID != won.result.Verification.ID || probe.first.Load() != 1 {
		t.Fatal("completed claim was not replayed safely")
	}
	t.Log("PASS: independent beneficiary completed and winning request replayed")

	// The mock changes the account name during this lookup.
	var changed bool
	stale := &verificationMockProvider{
		account: squad.BankAccountLookup{BankCode: "100004", AccountNumber: "0123456789", AccountName: "TEST BENEFICIARY"},
		beforeReturn: func() {
			tag, e := pool.Exec(ctx, "UPDATE public.beneficiaries SET account_name='CHANGED BENEFICIARY' WHERE id=$1", a)
			check("change beneficiary", e)
			changed = tag.RowsAffected() == 1
		},
	}
	second, err := NewVerificationService(pool, stale)
	check("stale service", err)
	result, err := second.Verify(ctx, owner, a, r4)
	check("stale verification", err)
	if !changed || stale.calls != 1 || result.Verification.Status != "failed" ||
		result.Verification.FailureReason.String != "account_mismatch" {
		t.Fatal("stale result was not rejected")
	}
	var valid bool
	check("final state", pool.QueryRow(ctx, `
        SELECT count(*)=3
          AND count(*) FILTER (WHERE beneficiary_id=$1 AND status='verified')=1
          AND count(*) FILTER (WHERE beneficiary_id=$2 AND status='verified')=1
          AND count(*) FILTER (WHERE beneficiary_id=$1 AND status='failed')=1
          AND (SELECT count(*)=2 AND bool_and(NOT is_verified AND recipient_code IS NULL)
               FROM public.beneficiaries)
        FROM public.beneficiary_verifications
    `, a, b).Scan(&valid))
	if !valid {
		t.Fatal("unexpected history or financial authorization")
	}
	t.Log("PASS: stale result rejected, no pending claims or payout authorization")
}
