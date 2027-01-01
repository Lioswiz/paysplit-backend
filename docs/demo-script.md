# PaySplit Backend - 3-5 Minute End-to-End Demo Script

**Target Duration:** ~4 minutes | **Environment:** Sandbox only (no real money)

> A recorded walkthrough ([paysplit-backend-demo-video.mp4](https://github.com/Lioswiz/paysplit-backend/releases/download/v1.0.0-demo/paysplit-backend-demo-video.mp4), 4:44) was produced from this script using live sandbox API, PostgreSQL, Squad, and Prembly outputs.

## 1. Architecture & Safety Overview (0:00-0:40)
- Show repo layout: `cmd/api`, `cmd/worker`, `db/migrations`, `internal/services`, `internal/integrations`, `docs/openapi.yaml`.
- Highlight health & readiness checks: `GET /api/v1/health` and `GET /api/v1/ready`.
- Mention key invariants: confirmed available salary only, integer kobo, balanced immutable double-entry ledger, vendor-independent core, feature flags disabled by default.

## 2. Onboarding, KYC & Collection Account (0:40-1:30)
- Register (`POST /api/v1/auth/register-full`), resend verification (`POST /api/v1/auth/resend-verification`), login (`POST /api/v1/auth/login`).
- Set country & validated phone (`PUT /api/v1/users/me/country`), expected monthly salary day (`PUT /api/v1/settings/salary-schedule` - point out short-month clamping and `is_estimate: true`).
- Check onboarding progression (`GET /api/v1/users/me/onboarding`).
- Show KYC status/sessions (`GET /api/v1/kyc/status`) and dedicated sandbox collection account (`GET /api/v1/collection-accounts`).

## 3. Wallets, Beneficiaries & Split Rules (1:30-2:20)
- Create categorized savings wallet with optional informational target (`POST /api/v1/wallets/detailed`) and inspect details (`GET /api/v1/wallets/:id/details`).
- Note `FR-11` wallet return endpoint (`POST /api/v1/wallets/:id/returns/review`) explicitly discloses `WALLET_RETURN_UNAVAILABLE` rather than simulating unsupported provider capability.
- Create & verify beneficiary (`POST /api/v1/beneficiaries/detailed`, `POST /api/v1/beneficiaries/:id/verify`), showing masked account number.
- Create draft split rules (`POST /api/v1/split-rules/draft`), preview allocation (`POST /api/v1/split-rules/preview` with NGN 600,000 example → NGN 120,000 Savings, NGN 100,000 Beneficiary, NGN 380,000 Remaining), activate/pause/resume rules (`POST /api/v1/split-rules/:id/activate`).

## 4. Salary Pay-in, Execution, Dashboard & Statements (2:20-3:20)
- Admin signs in (`POST /api/v1/admin/auth/login` - show a customer token is rejected with `401`).
- Show admin overview & user search (`GET /api/v1/admin/overview`, `GET /api/v1/admin/users`).
- Initiate audited sandbox test pay-in (`POST /api/v1/admin/test-payins` - starts `pending`, never bypasses confirmation).
- Trigger manual Run Now review & execution (`POST /api/v1/executions/run-now/review`, `POST /api/v1/executions/run-now`).
- Show dashboard (`GET /api/v1/dashboard`), execution breakdown (`GET /api/v1/executions/:id`), transaction history (`GET /api/v1/transactions`), receipt (`GET /api/v1/transactions/:id/receipt`), and both statement downloads (`GET /api/v1/statements?format=csv` and `format=pdf`).

## 5. Notifications, Audit & Closing (3:20-4:00)
- Show in-app notifications & preferences (`GET /api/v1/notifications`, `GET /api/v1/notifications/preferences`).
- Show admin audit trail (`GET /api/v1/admin/audit-logs`) and privacy export (`GET /api/v1/users/me/export`).
- Confirm all unit tests pass (`go test ./...`), static analysis (`go vet ./...`), and CI green status.
