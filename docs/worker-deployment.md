# PaySplit Background Worker Deployment

## Overview

PaySplit uses two independent Go executables.

The API receives authenticated webhook notifications
and stores them in PostgreSQL.

The background worker claims stored webhook events,
verifies payment settlement and invokes automatic
salary processing.

Both services require access to the same designated
PostgreSQL database.

## Build commands

Run from the repository root.

### API

    mkdir -p bin
    go build -trimpath -o ./bin/paysplit-api ./cmd/api

### Background worker

    mkdir -p bin
    go build -trimpath -o ./bin/paysplit-worker ./cmd/worker

## Start commands

### API

    ./bin/paysplit-api

### Background worker

    ./bin/paysplit-worker

The worker runs independently of the HTTP server.

The worker does not require a public HTTP endpoint.

## Environment configuration

Keep automatic execution disabled during initial setup.

| Variable | Initial value |
|---|---|
| ENABLE_AUTOMATIC_SALARY_EXECUTION | 0 |
| ENABLE_SANDBOX_SALARY_EXECUTION | 0 |
| ENABLE_SQUAD_WEBHOOKS | 0 |
| SQUAD_MODE | sandbox |
| SQUAD_WEBHOOK_VERSION | v2 |
| WEBHOOK_WORKER_POLL_SECONDS | 5 |
| SQUAD_VIRTUAL_AMOUNT_UNIT | Leave empty until verified |

The worker requires the following configuration
before automatic processing can be enabled.

- DATABASE_URL
- SQUAD_MODE
- SQUAD_BASE_URL
- SQUAD_SECRET_KEY
- SQUAD_WEBHOOK_VERSION
- SQUAD_VIRTUAL_AMOUNT_UNIT
- ENABLE_SQUAD_WEBHOOKS
- ENABLE_AUTOMATIC_SALARY_EXECUTION

The approved sandbox base URL is:

    https://sandbox-api-d.squadco.com

Accepted virtual amount units are naira and kobo.

Confirm the correct amount unit against actual provider
sandbox evidence before enabling automatic processing.

Never guess the provider amount unit.

## Security requirements

- Store credentials in the hosting environment.
- Never commit real environment files.
- Never include provider secret keys in logs.
- Never expose database connection strings.
- Use a designated sandbox database.
- Keep live payment credentials outside sandbox services.
- Apply database migrations before enabling processing.
- Review application and database permissions.

## Worker configuration

| Setting | Value |
|---|---|
| Default polling interval | 5 seconds |
| Minimum polling interval | 1 second |
| Maximum polling interval | 60 seconds |
| Maximum infrastructure backoff | 60 seconds |
| Worker operation timeout | 90 seconds |
| Processing callback timeout | 60 seconds |
| Webhook processing lease | 5 minutes |
| Ordinary processing attempt limit | 12 |
| Settlement recovery window | 72 hours |

## Settlement retry schedule

| Deferral | Retry delay |
|---|---|
| First | 5 minutes |
| Second | 15 minutes |
| Third | 30 minutes |
| Fourth | 1 hour |
| Fifth | 2 hours |
| Subsequent | 4 hours |

Settlement deferrals do not consume the ordinary
processing retry budget.

The original settlement deadline must remain unchanged.

Expired settlement events require reconciliation.

## Financial processing lifecycle

### Webhook received

An authenticated notification is stored for processing.

### Settlement pending

The worker schedules another verification attempt.

No salary allocation should occur while settlement
remains pending.

### Settlement confirmed

Verified payment evidence permits income recording
and automatic salary execution.

### Salary allocated

Wallet allocations are posted to the ledger.

Beneficiary allocations are reserved and represented
by pending transfer records.

### Webhook processed

The webhook callback has completed successfully.

This status alone does not establish that a beneficiary
has received a bank transfer.

### Beneficiary payout pending

The beneficiary amount remains reserved while the
external transfer awaits processing and confirmation.

### Beneficiary payout confirmed

External payout confirmation requires a separate
provider verification and reconciliation workflow.

External beneficiary bank payout implementation
remains pending.

## Manual reconciliation

The following settlement conditions require review.

- Frozen payment
- Uncertain settlement evidence
- Invalid settlement evidence
- Settlement deadline exceeded

Review provider evidence and financial records before
taking corrective action.

Do not manually reset a financial event without
checking its associated income, ledger transaction,
salary execution and beneficiary transfers.

## Graceful shutdown

The worker handles process interruption and SIGTERM.

Cancellation stops further polling and propagates
to the active processing operation.

An interrupted claim remains eligible for recovery
after its processing lease expires, subject to the
applicable attempt and settlement limits.

A replacement worker must reuse existing financial
records during replay.

## Restart procedure

1. Stop the affected worker gracefully.
2. Inspect worker logs without exposing credentials.
3. Confirm PostgreSQL availability.
4. Verify application configuration.
5. Confirm the correct migration version.
6. Restart the worker when safe.
7. Monitor expired claims and reconciliation records.
8. Verify financial records before manual intervention.

Avoid manually deleting processing leases.

## Monitoring

Monitor the following operational conditions.

- Worker process availability
- Database connectivity
- Pending webhook volume
- Oldest pending webhook age
- Expired processing leases
- Processing failure frequency
- Settlement deferrals
- Reconciliation queue size
- Pending beneficiary transfers
- Unexpected worker restarts

The existing worker emits sanitized status messages.

Dedicated monitoring dashboards and alerting
remain deployment tasks.

## Disabled worker behavior

When automatic execution is disabled, the worker
prints its disabled status and exits successfully.

Keep the hosted worker service suspended or undeployed
while automatic execution is disabled to avoid
unnecessary restart loops.

## Automated validation

Run the following checks before deployment.

    go mod verify
    go test ./...
    go vet ./...
    go vet -tags=paysplit_integration ./...
    go build ./...

Database integration tests require an explicitly
configured test environment.

## Verified integration scenarios

- Authenticated webhook processing
- Unverified webhook rejection
- Processing lease recovery
- Stale worker rejection
- Concurrent webhook claims
- Settlement deferral and recovery
- Frozen payment classification
- Automatic salary allocation
- Beneficiary reservation
- Interrupted worker recovery
- Duplicate financial posting prevention
- Pending transfer identity preservation
- Rollback of synthetic salary fixtures

## Remaining verification

Before enabling hosted automatic salary processing,
complete the following checks.

- Confirm the actual Squad virtual transaction amount unit.
- Validate actual sandbox settlement evidence.
- Confirm frozen transaction field behavior.
- Verify provider payout balance availability.
- Test recovery across independently committed transactions.
- Verify worker operation in the target hosting environment.
- Configure monitoring and operational alerts.
- Review database connection capacity.

## Current deployment status

The API is deployed on Render free tier at:

    https://paysplit-backend-dup5.onrender.com

`/api/v1/health` and `/api/v1/ready` report healthy
with PostgreSQL connected.

Sandbox development and controlled integration testing.

Live financial processing is not supported by the
current worker configuration.
