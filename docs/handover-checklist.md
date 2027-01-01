# PaySplit Backend - Handover & Requirements Checklist

Date: 1 January 2027 | Scope: Talent Nation Assessment (17 Phases, FR-01-FR-33)

## Status Legend
- **DONE** - Implemented in codebase with automated unit/handler verification.
- **PARTIAL / CONDITIONAL** - Contract implemented and honestly disclosed where provider/environment capability is unavailable or disabled by default.
- **MANUAL / CLOUD** - Artifacts ready; requires live credentials/hosting account to execute.

## Roadmap Phases (1-17)
| Phase | Area | Status | Notes |
|---|---|---|---|
| 01 | Planning & Environment | DONE | Go 1.25, Gin, pgx, sqlc, Goose, `.env.example`, CI |
| 02 | System Architecture | DONE | Clean handler / service / integration / worker separation |
| 03 | Database Design & Migrations | DONE | 17 Goose migrations including `20261226080000_complete_prd_schema.sql` |
| 04 | Auth & Authorization | DONE | Customer Supabase Auth + isolated Admin PBKDF2/session RBAC |
| 05 | KYC & Collection Accounts | DONE | Prembly BVN/NIN/liveness/face match, normalized statuses, collection account |
| 06 | Wallet Management | DONE / CONDITIONAL | Categories, target/progress, activity; FR-11 explicitly returns `501 WALLET_RETURN_UNAVAILABLE` |
| 07 | Beneficiary Management | DONE | Categories, narration, masked bank details, Squad verification, revalidation reset |
| 08 | Split Rule Management | DONE | Priority 1-10, one rule per destination, draft/active/paused/deleted, history |
| 09 | Ledger & Split Engine | DONE | Double-entry immutable ledger, skip-on-insufficient-funds, dashboard/receipts/CSV/PDF |
| 10 | Payments & Webhooks | DONE / SANDBOX-GATED | Squad v2 webhook verification, worker lease/retry, payout settle/release/reverse port |
| 11 | Scheduling & Execution | DONE | Expected salary day (short-month clamping), manual Run Now review/execute |
| 12 | Notification Service | DONE | In-app + email sender port, preferences, mandatory notices, deduplication |
| 13 | Security Implementation | DONE | Rate limiting, security headers, request ID, structured logs, audit logs, export/closure |
| 14 | Comprehensive Testing | DONE | Unit & integration test suites across all domains |
| 15 | API Documentation | DONE | `docs/openapi.yaml`, `docs/PaySplit.postman_collection.json`, `docs/tool-choice-writeup.md`, README |
| 16 | Deployment | DONE | Live on Render free tier at `https://paysplit-backend-kklu.onrender.com` via `Dockerfile` + `render.yaml`; `/api/v1/health` and `/api/v1/ready` verified |
| 17 | Final Submission & Handover | DONE | `docs/demo-script.md`, checklist, and [demo video (4:44)](https://github.com/Lioswiz/paysplit-backend/releases/download/v1.0.0-demo/paysplit-backend-demo-video.mp4) on the `v1.0.0-demo` Release with live sandbox verification |

## Functional Requirements (FR-01-FR-33)
- **FR-01** Register & verify email, resend, sign-in, sessions, reset - DONE (`/auth/register-full`, `/resend-verification`, `/login`, `/refresh`, `/logout`, `/forgot-password`, `/reset-password`)
- **FR-02** Dashboard & onboarding continuation - DONE (`/users/me/onboarding`, `/dashboard`)
- **FR-03** Profile & country-validated phone - DONE (`/users/me`, `/users/me/country`, `/meta/countries`)
- **FR-04** Regional identity verification & liveness - DONE (`/kyc/verify`, Prembly sandbox)
- **FR-05** Normalized verification status & next action - DONE (`validation.NormalizeKYCStatus`)
- **FR-06** Enforce verification & eligibility gates - DONE (`kyc.GetEligibility`, tier limits, blocked reasons)
- **FR-07** Dedicated salary collection account - DONE (`/collection-accounts`, Squad sandbox)
- **FR-08** Expected monthly salary day (1-31, short months, estimate only) - DONE (`/settings/salary-schedule`)
- **FR-09** Create & manage Wallets with categories/target/description - DONE (`/wallets/detailed`, `/wallets/:id/details`)
- **FR-10** Wallet details, progress, totals, linked rule, activity - DONE (`GET /wallets/:id/details`)
- **FR-11** Wallet return (Should-have / provider-conditional) - CONDITIONAL (returns explicit `501 WALLET_RETURN_UNAVAILABLE` for Squad sandbox; not simulated)
- **FR-12** Add/manage Beneficiaries, categories, narration, revalidation reset - DONE (`/beneficiaries/detailed`, `/beneficiaries/:id/details`, `/verify`)
- **FR-13** Beneficiary details, masked account, linked rule, transfer history - DONE (`GET /beneficiaries/:id/details`)
- **FR-14** Create split rule, one per destination - DONE (DB unique partial indexes + `/split-rules/draft`)
- **FR-15** Allocation & priority 1-10, original salary base, tie-break - DONE (`splitengine.CalculateWithSkipPolicy`)
- **FR-16** Review & activate split rule (explicit confirmation + KYC gate) - DONE (`/split-rules/:id/activate`)
- **FR-17** List/filter/pause/resume/delete rules with history preserved - DONE (`/split-rules/filter`, `/pause`, `/resume`, `/history`)
- **FR-18** Automatic & manual Run Now execution - DONE (`/executions/run-now/review`, `/executions/run-now`, worker)
- **FR-19** Insufficient funds skip (no partial fill), remainder kept - DONE (`splitengine.CalculateWithSkipPolicy`)
- **FR-20** Execution history & per-rule breakdown - DONE (`/executions`, `/executions/:id`)
- **FR-21** Dashboard read model - DONE (`/dashboard`)
- **FR-22** Central paginated, filterable, searchable transactions - DONE (`/transactions`)
- **FR-23** Receipts (successful only) + CSV & PDF statements - DONE (`/transactions/:id/receipt`, `/statements?format=csv|pdf`)
- **FR-24** In-app + email notifications, preferences, mandatory notices, dedup - DONE (`/notifications`, `/notifications/preferences`)
- **FR-25** Profile, salary account, settings & closure preserving records - DONE (`/users/me`, `/users/me/close`)
- **FR-26** Access controls, masking, rate limits, audit, data export - DONE (middleware, masking, `/users/me/export`, `audit_logs`)
- **FR-27** Balanced immutable double-entry ledger - DONE (DB triggers + `ledger.PostInTransaction`)
- **FR-28** Prevent duplicate execution, safe transfer settle/release/reverse/requery - DONE (`internal/services/payout`, `/transfers/:id/requery`)
- **FR-29** Separate Admin auth, sessions, forgot/reset password, RBAC - DONE (`/admin/auth/*`, `RequireAdmin` rejects customer JWTs)
- **FR-30** Admin platform overview, user search, eligibility & detail - DONE (`/admin/overview`, `/admin/users`, `/admin/users/:id`)
- **FR-31** Admin salary transactions & user config inspection - DONE (`/admin/salary-transactions`, `/admin/users/:id`)
- **FR-32** Admin eligible sandbox test pay-ins through same pipeline - DONE (`/admin/test-payins`)
- **FR-33** Admin profile, password change & audit - DONE (`/admin/me`, `/admin/me/change-password`, `/admin/audit-logs`)

## Remaining External / Manual Steps (Requires User Credentials)
1. Apply migration `20261226080000_complete_prd_schema.sql` against your PostgreSQL / Supabase database (`goose up`).
2. Seed your first admin account in `public.admin_users` using a PBKDF2-SHA256 hash generated by `adminauth.HashPassword`.
3. Live Render deployment is running at `https://paysplit-backend-kklu.onrender.com`; configure provider secrets in Render (see `render.yaml` and `.env.example`) and verify `/api/v1/ready`.
4. Point Squad sandbox webhook URL to `https://paysplit-backend-kklu.onrender.com/api/v1/webhooks/squad`.
5. Demo video: [paysplit-backend-demo-video.mp4](https://github.com/Lioswiz/paysplit-backend/releases/download/v1.0.0-demo/paysplit-backend-demo-video.mp4) (4:44 walkthrough following `docs/demo-script.md`) is published on the `v1.0.0-demo` Release; attach/upload it alongside your submission if required.
