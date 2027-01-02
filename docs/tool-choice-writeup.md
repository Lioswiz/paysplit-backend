# PaySplit Backend — Tool-Choice Writeup

Prepared for the Talent Nation Go Backend Assessment (December 2026).

## Language & Runtime: Go 1.25
- **Rationale:** Strong static typing, predictable memory usage, fast single-binary deployments, first-class concurrency primitives for background webhook/settlement workers, and strict explicit error handling — ideal for financial software.
- **Trade-off:** More verbose DTO/SQL mapping than dynamically typed frameworks, mitigated by `sqlc` and structured service layers.

## HTTP Framework: Gin (`github.com/gin-gonic/gin`)
- **Rationale:** Minimal overhead, clean route grouping and middleware chaining (auth, profile provisioning, rate limiting, security headers, request ID, structured logging), wide ecosystem adoption.
- **Trade-off:** Less built-in scaffolding than opinionated frameworks; validation and strict JSON decoding (`DisallowUnknownFields`, `MaxBytesReader`) are implemented explicitly for security.

## Database & Access Layer: PostgreSQL + `pgx/v5` + `sqlc` + Goose
- **PostgreSQL:** Strong ACID transactions, `FOR UPDATE` row-level locking, partial unique indexes (e.g. one rule per destination, one active KYC session, one available wallet), deferred constraint triggers enforcing balanced double-entry ledgers at commit time, and immutability triggers preventing mutation/deletion of ledger and transfer authorization history.
- **`pgx/v5`:** High-performance native PostgreSQL driver with exact `pgtype.UUID`, `pgtype.Int8`, and `pgtype.Timestamptz` support.
- **`sqlc`:** Type-safe Go queries generated from plain SQL without ORM reflection overhead or hidden N+1 queries.
- **Goose:** Versioned, reversible SQL migrations with explicit `Up`/`Down` scripts.
- **Trade-off:** `sqlc` requires WASM memory headroom on Windows (`sqlc v1.27+`), so schema extensions are documented in `db/queries/*.sql` alongside compatible typed queries in `internal/database/sqlc/prd_extensions.go`.

## Authentication: Supabase Auth + Isolated Admin Sessions
- **Customer Auth:** Managed email verification, sign-in, session refresh, logout, and password reset via Supabase Auth (free tier), keeping credentials out of PaySplit's database.
- **Admin Auth:** Completely isolated `admin_users` / `admin_sessions` tables using salted PBKDF2-HMAC-SHA256 (210,000 iterations, RFC 2898) and opaque SHA-256-hashed bearer tokens prefixed `adm_`. Customer Supabase JWTs cannot authenticate against `/api/v1/admin/*`.

## KYC & Payment Sandboxes: Prembly & Squad
- **Prembly (IdentityPass):** Real Nigerian BVN, NIN, liveness, and face-match sandbox verification behind `internal/integrations/prembly`.
- **Squad:** Real Nigerian virtual-account, v2 HMAC-SHA512 webhook authentication, transaction verification, and bank account-name lookup sandbox behind `internal/integrations/squad`.
- **Port/Adapter Isolation:** The split engine, double-entry ledger, and scheduler never import vendor SDKs directly. Feature flags default to disabled (`0`) so accidental live/unverified financial execution is impossible.

## Statements: Pure-Go CSV & PDF 1.4 Generator
- **Rationale:** Zero external runtime or CGo dependencies; formula-injection escaping (`csvSafe`) on CSV exports; standards-compliant multi-page PDF 1.4 output with reconciled confirmed-only totals.
- **Trade-off:** Minimalist monospaced PDF layout rather than richly styled HTML-to-PDF rendering, prioritizing reliability, auditability, and tiny container size.

## Security, Observability & Hosting
- **Security:** Rate limiting (`Retry-After`), security headers (`nosniff`, `DENY`, `no-referrer`), `no-store` on sensitive responses, account-number masking, PII-redacting audit logs, RLS + `REVOKE ALL` from `anon`/`authenticated` on every table.
- **Observability:** `X-Request-ID` correlation, structured `log/slog` logs, `/api/v1/health` and `/api/v1/ready` probes, graceful `SIGTERM` shutdown.
- **Hosting:** Multi-stage Alpine `Dockerfile` + `render.yaml` Blueprint for free-tier API + worker deployment, with CI validation in `.github/workflows/ci.yml`.
