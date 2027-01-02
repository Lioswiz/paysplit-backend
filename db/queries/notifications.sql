-- name: CreateNotification :one
INSERT INTO public.notifications (
    user_id,
    event_type,
    title,
    message,
    event_reference,
    email_status
)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id, event_type, event_reference)
DO NOTHING
RETURNING *;

-- name: ListUserNotifications :many
SELECT *
FROM public.notifications
WHERE user_id = $1
AND (sqlc.narg(unread_only)::boolean IS NULL OR (sqlc.narg(unread_only)::boolean = TRUE AND is_read = FALSE) OR sqlc.narg(unread_only)::boolean = FALSE)
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;

-- name: CountUnreadNotifications :one
SELECT COUNT(*)::bigint
FROM public.notifications
WHERE user_id = $1
AND is_read = FALSE;

-- name: MarkNotificationRead :one
UPDATE public.notifications
SET is_read = TRUE,
    read_at = COALESCE(read_at, NOW())
WHERE id = $1
AND user_id = $2
RETURNING *;

-- name: MarkAllNotificationsRead :exec
UPDATE public.notifications
SET is_read = TRUE,
    read_at = COALESCE(read_at, NOW())
WHERE user_id = $1
AND is_read = FALSE;

-- name: ListPendingEmailNotifications :many
SELECT *
FROM public.notifications
WHERE email_status = 'pending'
AND next_attempt_at <= NOW()
AND email_attempts < 5
ORDER BY created_at ASC
LIMIT $1;

-- name: UpdateNotificationEmailStatus :one
UPDATE public.notifications
SET email_status = $2,
    email_attempts = email_attempts + $3,
    email_sent_at = CASE WHEN $2 = 'sent' THEN NOW() ELSE email_sent_at END,
    next_attempt_at = COALESCE($4, next_attempt_at)
WHERE id = $1
RETURNING *;

-- name: GetNotificationPreferences :one
SELECT *
FROM public.notification_preferences
WHERE user_id = $1;

-- name: UpsertNotificationPreferences :one
INSERT INTO public.notification_preferences (
    user_id,
    email_salary_received,
    email_split_summary,
    email_disbursement_receipt,
    email_transfer_failed,
    email_monthly_summary,
    email_upcoming_split,
    email_security_alert,
    in_app_split_updates,
    in_app_transfer_updates,
    in_app_insufficient_funds,
    in_app_upcoming_split,
    in_app_security_alert,
    updated_at
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $13, NOW()
)
ON CONFLICT (user_id) DO UPDATE SET
    email_salary_received = EXCLUDED.email_salary_received,
    email_split_summary = EXCLUDED.email_split_summary,
    email_disbursement_receipt = EXCLUDED.email_disbursement_receipt,
    email_transfer_failed = EXCLUDED.email_transfer_failed,
    email_monthly_summary = EXCLUDED.email_monthly_summary,
    email_upcoming_split = EXCLUDED.email_upcoming_split,
    email_security_alert = EXCLUDED.email_security_alert,
    in_app_split_updates = EXCLUDED.in_app_split_updates,
    in_app_transfer_updates = EXCLUDED.in_app_transfer_updates,
    in_app_insufficient_funds = EXCLUDED.in_app_insufficient_funds,
    in_app_upcoming_split = EXCLUDED.in_app_upcoming_split,
    in_app_security_alert = EXCLUDED.in_app_security_alert,
    updated_at = NOW()
RETURNING *;
