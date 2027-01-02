package audit

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/netip"
	"strings"

	db "paysplit/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

type Service struct {
	queries *db.Queries
}

func NewService(queries *db.Queries) *Service {
	return &Service{queries: queries}
}

type Event struct {
	UserID       pgtype.UUID
	AdminID      pgtype.UUID
	ActorType    string // user, admin, system, provider
	Action       string
	ResourceType string
	ResourceID   string
	Metadata     map[string]any
	IP           string
}

// Log records an audit event without ever storing secrets or failing callers on audit write errors.
func (s *Service) Log(ctx context.Context, evt Event) {
	if s == nil || s.queries == nil || evt.Action == "" {
		return
	}

	actor := evt.ActorType
	switch actor {
	case "user", "admin", "system", "provider":
	default:
		actor = "system"
	}

	sanitized := sanitizeMetadata(evt.Metadata)
	metaBytes, err := json.Marshal(sanitized)
	if err != nil {
		metaBytes = []byte(`{}`)
	}

	var ipPtr *netip.Addr
	if trimmed := strings.TrimSpace(evt.IP); trimmed != "" {
		if parsed, err := netip.ParseAddr(trimmed); err == nil {
			ipPtr = &parsed
		}
	}

	var resType, resID pgtype.Text
	if evt.ResourceType != "" {
		resType = pgtype.Text{String: evt.ResourceType, Valid: true}
	}
	if evt.ResourceID != "" {
		resID = pgtype.Text{String: evt.ResourceID, Valid: true}
	}

	if err := s.queries.CreateAuditLog(
		ctx, evt.UserID, evt.AdminID, actor, evt.Action, resType, resID, metaBytes, ipPtr,
	); err != nil {
		slog.Warn("audit_log_write_failed", "action", evt.Action, "actor_type", actor)
	}
}

func sanitizeMetadata(in map[string]any) map[string]any {
	if len(in) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "password") ||
			strings.Contains(lk, "secret") ||
			strings.Contains(lk, "token") ||
			strings.Contains(lk, "authorization") ||
			strings.Contains(lk, "bvn") ||
			strings.Contains(lk, "nin") ||
			strings.Contains(lk, "selfie") ||
			strings.Contains(lk, "image") ||
			strings.Contains(lk, "api_key") {
			out[k] = "[REDACTED]"
			continue
		}
		out[k] = v
	}
	return out
}
