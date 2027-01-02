-- name: CreateAuditLog :one
INSERT INTO public.audit_logs (
    user_id,
    admin_id,
    actor_type,
    action,
    resource_type,
    resource_id,
    metadata,
    ip_address
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: ListUserAuditLogs :many
SELECT *
FROM public.audit_logs
WHERE user_id = $1
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;

-- name: ListAdminAuditLogs :many
SELECT *
FROM public.audit_logs
WHERE (sqlc.narg(user_id)::uuid IS NULL OR user_id = sqlc.narg(user_id)::uuid)
AND (sqlc.narg(admin_id)::uuid IS NULL OR admin_id = sqlc.narg(admin_id)::uuid)
AND (sqlc.narg(actor_type)::text IS NULL OR actor_type = sqlc.narg(actor_type)::text)
ORDER BY created_at DESC, id DESC
LIMIT $1 OFFSET $2;
