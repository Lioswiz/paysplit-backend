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
