# PaySplit Backend

PaySplit is a sandbox-only Go fintech backend that automatically distributes confirmed incoming salary into savings wallets and verified beneficiary accounts using user-defined allocation rules and an immutable double-entry ledger.

## Technology Stack

- **Language / HTTP:** Go 1.25, Gin
- **Database / Access:** PostgreSQL, `pgx/v5`, `sqlc`, Goose (17 migrations)
- **Authentication:** Supabase Auth (customers) + isolated PBKDF2-SHA256 session RBAC (admins)
- **Providers (Sandbox Only):** Prembly (BVN/NIN/liveness/face match) & Squad (virtual accounts, v2 webhooks, bank account lookup)
- **Statements:** Pure-Go CSV (formula-injection safe) and PDF 1.4 generator

## Quick Start

```bash
cp .env.example .env
# Fill in DATABASE_URL, SUPABASE_URL, SUPABASE_PUBLISHABLE_KEY, PREMBLY_SECRET_KEY, SQUAD_SECRET_KEY
goose -dir db/migrations postgres "$DATABASE_URL" up
go mod download
go run ./cmd/api
```

Run the background webhook/settlement worker (disabled by default):

```bash
go run ./cmd/worker
```

## Live Deployment

Hosted on Render's free tier via [`render.yaml`](render.yaml):

- **Base URL:** https://paysplit-backend-kklu.onrender.com
- **API base:** https://paysplit-backend-kklu.onrender.com/api/v1
- **Health:** https://paysplit-backend-kklu.onrender.com/api/v1/health
- **Readiness:** https://paysplit-backend-kklu.onrender.com/api/v1/ready

Quick curl check:

```bash
curl https://paysplit-backend-kklu.onrender.com/api/v1/health
curl https://paysplit-backend-kklu.onrender.com/api/v1/ready
curl https://paysplit-backend-kklu.onrender.com/api/v1/meta/countries
```

Health & readiness endpoints (local or hosted):
- `GET /api/v1/health`
- `GET /api/v1/ready`

## Implemented Capabilities (FR-01-FR-33)

- **Onboarding & Auth (`FR-01`-`FR-03`):** Register (full profile & confirm password), email verification resend, login, refresh, logout, forgot/reset password, country-validated phone numbers, onboarding status tracker.
- **KYC & Salary Accounts (`FR-04`-`FR-08`):** Prembly Nigerian BVN/NIN/liveness/face match, normalized KYC statuses & next actions, tier limits, dedicated sandbox collection account, expected monthly salary day (1-31 with short-month clamping; estimate only).
- **Wallets (`FR-09`-`FR-11`):** Categories, optional informational targets, progress calculation, totals, linked rule, activity; `FR-11` wallet return explicitly returns `501 WALLET_RETURN_UNAVAILABLE` for unsupported providers (never simulated).
- **Beneficiaries (`FR-12`-`FR-13`):** Categories, optional narration, masked account numbers, Squad bank verification, automatic revalidation reset when critical bank details change, linked rule and transfer history.
- **Split Rules (`FR-14`-`FR-17`):** Fixed & percentage rules (percentage always uses original confirmed salary), priority `1`-`10`, tie-break by earlier creation, one rule per destination, draft/active/paused/deleted lifecycle, explicit activation review, per-rule history.
- **Financial Engine & Reporting (`FR-18`-`FR-23`, `FR-27`-`FR-28`):** Balanced immutable double-entry ledger, skip-on-insufficient-funds evaluator (no partial fills, remainder stays in salary account), manual Run Now review/execute, dashboard read model, execution breakdown, paginated/filterable/searchable central transactions, authoritative receipts (successful only), reconciled CSV & PDF statements, payout settle/release/reverse/requery lifecycle.
- **Notifications, Security & Admin (`FR-24`-`FR-26`, `FR-29`-`FR-33`):** In-app + email sender port with preferences, mandatory notices & deduplication; rate limiting, security headers, request IDs, structured `slog` logs, PII-redacting audit logs, privacy data export, account closure preserving records; isolated admin auth, RBAC, platform overview, user inspection, salary transactions, and eligible sandbox test pay-ins.

## Documentation & Submission Artifacts

- [OpenAPI 3.1 Specification](docs/openapi.yaml)
- [Postman Collection](docs/PaySplit.postman_collection.json)
- [Tool-Choice Writeup](docs/tool-choice-writeup.md)
- [3-5 Minute Demo Script](docs/demo-script.md)
- [Handover & Requirements Checklist](docs/handover-checklist.md)
- [Worker Deployment Guide](docs/worker-deployment.md)
- [Dockerfile](Dockerfile) & [Render Blueprint](render.yaml)

## Demo Video

Watch or download the end-to-end walkthrough (4:44, 1340x720, spoken narration): [paysplit-backend-demo-video.mp4](https://github.com/Lioswiz/paysplit-backend/releases/download/v1.0.0-demo/paysplit-backend-demo-video.mp4) — attached to the [v1.0.0-demo Release](https://github.com/Lioswiz/paysplit-backend/releases/tag/v1.0.0-demo).

Produced from `docs/demo-script.md` using live sandbox outputs: `/api/v1/health`, `/api/v1/ready`, PostgreSQL `cmd/dbcheck`, Squad `cmd/squadcheck`, and Prembly `cmd/kyccheck`, `cmd/livenesscheck`, and `cmd/facematchcheck`.

## Repository

 https://github.com/Lioswiz/paysplit-backend

## Testing & Verification

```bash
go build ./...
go vet ./...
go vet -tags=paysplit_integration ./...
go test ./... -count=1
```

Live sandbox connection checks:

```bash
go run ./cmd/dbcheck
go run ./cmd/squadcheck       # requires SQUAD_* variables in environment
go run ./cmd/kyccheck
go run ./cmd/livenesscheck
go run ./cmd/facematchcheck
```

Database integration tests require an explicitly configured isolated PostgreSQL test environment.
All financial execution flags default to disabled (`0`) for safety; no real money is moved.
