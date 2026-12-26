package notification

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// EmailSender defines the vendor-independent transactional email port (FR-24).
type EmailSender interface {
	Send(ctx context.Context, toEmail, subject, textBody string) error
}

// NoopEmailSender records email delivery intent safely in logs without exposing PII or blocking flows.
type NoopEmailSender struct{}

func (NoopEmailSender) Send(_ context.Context, _, subject, _ string) error {
	slog.Info("email_delivery_noop", "subject", subject)
	return nil
}

// Mandatory event types cannot be opted out by user preferences.
var mandatoryEventTypes = map[string]bool{
	"welcome_verification": true,
	"verification_result":  true,
	"security_alert":       true,
	"password_reset":       true,
	"transfer_failed":      true,
}

type Event struct {
	UserID    pgtype.UUID
	Email     string
	EventType string
	Title     string
	Message   string
	Reference string
}

type Service struct {
	queries *db.Queries
	email   EmailSender
}

func NewService(queries *db.Queries, email EmailSender) *Service {
	if email == nil {
		email = NoopEmailSender{}
	}
	return &Service{queries: queries, email: email}
}

func DefaultPreferences(userID pgtype.UUID) db.NotificationPreference {
	return db.NotificationPreference{
		UserID:                   userID,
		EmailSalaryReceived:      true,
		EmailSplitSummary:        true,
		EmailDisbursementReceipt: true,
		EmailTransferFailed:      true,
		EmailMonthlySummary:      true,
		EmailUpcomingSplit:       true,
		EmailSecurityAlert:       true,
		InAppSplitUpdates:        true,
		InAppTransferUpdates:     true,
		InAppInsufficientFunds:   true,
		InAppUpcomingSplit:       true,
		InAppSecurityAlert:       true,
	}
}

func (s *Service) GetPreferences(ctx context.Context, userID pgtype.UUID) (db.NotificationPreference, error) {
	prefs, err := s.queries.GetNotificationPreferences(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultPreferences(userID), nil
	}
	return prefs, err
}

func (s *Service) UpdatePreferences(ctx context.Context, prefs db.NotificationPreference) (db.NotificationPreference, error) {
	// Mandatory security alerts always remain enabled.
	prefs.EmailSecurityAlert = true
	prefs.InAppSecurityAlert = true
	prefs.EmailTransferFailed = true
	return s.queries.UpsertNotificationPreferences(ctx, prefs)
}

func shouldSendEmail(eventType string, p db.NotificationPreference) bool {
	if mandatoryEventTypes[eventType] {
		return true
	}
	switch eventType {
	case "salary_received":
		return p.EmailSalaryReceived
	case "split_completed", "split_partial":
		return p.EmailSplitSummary
	case "disbursement_receipt":
		return p.EmailDisbursementReceipt
	case "transfer_failed", "transfer_retrying":
		return p.EmailTransferFailed
	case "monthly_summary":
		return p.EmailMonthlySummary
	case "upcoming_split":
		return p.EmailUpcomingSplit
	case "security_alert", "new_login":
		return true
	default:
		return true
	}
}

func shouldCreateInApp(eventType string, p db.NotificationPreference) bool {
	if mandatoryEventTypes[eventType] {
		return true
	}
	switch eventType {
	case "split_completed", "split_partial":
		return p.InAppSplitUpdates
	case "transfer_failed", "transfer_retrying", "disbursement_receipt":
		return p.InAppTransferUpdates
	case "insufficient_funds":
		return p.InAppInsufficientFunds
	case "upcoming_split":
		return p.InAppUpcomingSplit
	case "security_alert", "new_login":
		return true
	default:
		return true
	}
}

// Dispatch persists an idempotent in-app notification and attempts email delivery
// strictly decoupled from financial transaction success (FR-24).
func (s *Service) Dispatch(ctx context.Context, evt Event) {
	if s == nil || s.queries == nil || !evt.UserID.Valid || strings.TrimSpace(evt.EventType) == "" || strings.TrimSpace(evt.Reference) == "" {
		return
	}

	prefs, err := s.GetPreferences(ctx, evt.UserID)
	if err != nil {
		prefs = DefaultPreferences(evt.UserID)
	}

	inApp := shouldCreateInApp(evt.EventType, prefs)
	wantEmail := shouldSendEmail(evt.EventType, prefs) && strings.TrimSpace(evt.Email) != ""
	if !inApp && !wantEmail {
		return
	}

	emailStatus := "skipped"
	if wantEmail {
		emailStatus = "pending"
	}

	n, err := s.queries.CreateNotification(
		ctx, evt.UserID, evt.EventType, evt.Title, evt.Message, evt.Reference, emailStatus,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		// Duplicate notification suppressed by UNIQUE (user_id, event_type, event_reference)
		return
	}
	if err != nil {
		slog.Warn("notification_persist_failed", "event_type", evt.EventType)
		return
	}

	if wantEmail && n.ID.Valid {
		sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := s.email.Send(sendCtx, evt.Email, evt.Title, evt.Message); err != nil {
			next := pgtype.Timestamptz{Time: time.Now().Add(5 * time.Minute), Valid: true}
			_ = s.queries.UpdateNotificationEmailStatus(ctx, n.ID, "pending", 1, next)
			return
		}
		_ = s.queries.UpdateNotificationEmailStatus(ctx, n.ID, "sent", 1, pgtype.Timestamptz{})
	}
}
