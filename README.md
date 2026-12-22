# PaySplit Backend

PaySplit is a financial technology backend that
automatically distributes incoming salary into
savings wallets and beneficiary accounts based
on user-defined allocation rules.

## Technology Stack

- Golang
- Gin
- PostgreSQL
- pgx
- sqlc
- Goose
- Supabase Auth
- Prembly (IdentityPass) KYC
- Payment Sandbox

## Development Setup

Clone the repository and install dependencies:

    go mod download

Create your environment configuration:

    cp .env.example .env

Start the application:

    go run ./cmd/api

## API Health Check

    GET /api/v1/health

## Project Status

Under active development.

## Security

All payment operations will use sandbox
environments. No real money will be transferred.

## Backend Architecture

PaySplit operates through two independent Go services.

- API service for authenticated requests and webhook reception.
- Background worker for settlement verification and automatic salary processing.

Both services use PostgreSQL for persistent financial records.

## Implemented Features

- User authentication and profile management
- KYC verification
- Wallet management
- Beneficiary management
- Percentage and fixed salary allocation rules
- Double-entry financial ledger
- Automatic salary execution
- Squad sandbox integration
- Authenticated webhook processing
- Settlement recovery
- Beneficiary fund reservation
- Duplicate transaction prevention
- Concurrent worker claim protection
- Financial replay protection

## Background Worker

Build the worker:

    go build -o ./bin/paysplit-worker ./cmd/worker

Run the worker:

    go run ./cmd/worker

Automatic salary execution is disabled by default.

See the [Worker Deployment Guide](docs/worker-deployment.md).

## Financial Safety

The backend includes safeguards against duplicate
income recording, duplicate wallet credits, stale
processing claims and duplicate beneficiary reservations.

Unsettled payments are deferred for verification.

Frozen payments and uncertain settlement evidence
are routed for reconciliation.

Beneficiary reservations remain pending until
external bank payout is confirmed.

## Example Salary Allocation

| Description | Amount |
|---|---:|
| Gross salary | NGN 600,100 |
| Provider fee | NGN 100 |
| Net salary | NGN 600,000 |
| Savings allocation | NGN 120,000 |
| Available wallet | NGN 380,000 |
| Beneficiary reservation | NGN 100,000 |

This scenario has been validated using synthetic
PostgreSQL integration tests.

## Testing

Run unit tests:

    go test ./... -count=1

Run static analysis:

    go vet ./...
    go vet -tags=paysplit_integration ./...

Verify builds:

    go build ./...

Database integration tests require an explicitly
configured test environment.

## Continuous Integration

GitHub Actions is configured to perform automated
dependency verification, testing, static analysis,
integration test compilation and Linux builds.

## API Readiness

    GET /api/v1/ready

## Remaining Development

- Actual sandbox settlement verification
- External beneficiary bank payouts
- Transfer recovery and reconciliation
- Automatic scheduling verification
- Notification services
- Security hardening
- API documentation
- Hosted deployment and verification
- Final backend demonstration

## Project Scope

This repository contains the PaySplit backend API
and background processing services.

Live financial transactions are not enabled.
