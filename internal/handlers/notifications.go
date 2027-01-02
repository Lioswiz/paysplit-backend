package handlers

import (
	"errors"
	"net/http"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/notification"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type NotificationHandler struct {
	queries *db.Queries
	service *notification.Service
}

func NewNotificationHandler(queries *db.Queries, svc *notification.Service) *NotificationHandler {
	return &NotificationHandler{queries: queries, service: svc}
}

func (h *NotificationHandler) Register(routes *gin.RouterGroup) {
	routes.GET("", h.List)
	routes.PATCH("/:id/read", h.MarkRead)
	routes.POST("/read-all", h.MarkAllRead)
	routes.GET("/preferences", h.GetPreferences)
	routes.PUT("/preferences", h.UpdatePreferences)
}

func (h *NotificationHandler) List(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	limit, offset := parsePagination(c, 20, 100)
	var unreadOnly pgtype.Bool
	if c.Query("unread") == "true" {
		unreadOnly = pgtype.Bool{Bool: true, Valid: true}
	}
	items, err := h.queries.ListUserNotifications(c.Request.Context(), userID, unreadOnly, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve notifications"})
		return
	}
	unread, _ := h.queries.CountUnreadNotifications(c.Request.Context(), userID)
	c.JSON(http.StatusOK, gin.H{
		"notifications": items,
		"unread_count":  unread,
		"limit":         limit,
		"offset":        offset,
	})
}

func (h *NotificationHandler) MarkRead(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var nid pgtype.UUID
	if err := nid.Scan(c.Param("id")); err != nil || !nid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid notification id"})
		return
	}
	updated, err := h.queries.MarkNotificationRead(c.Request.Context(), nid, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "notification not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to update notification"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"notification": updated})
}

func (h *NotificationHandler) MarkAllRead(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	if err := h.queries.MarkAllNotificationsRead(c.Request.Context(), userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to mark notifications read"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "all notifications marked as read"})
}

func (h *NotificationHandler) GetPreferences(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	prefs, err := h.service.GetPreferences(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve notification preferences"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"preferences": prefs,
		"mandatory_notices": []string{
			"welcome_verification", "verification_result", "password_reset", "security_alert", "transfer_failed",
		},
	})
}

func (h *NotificationHandler) UpdatePreferences(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var req db.NotificationPreference
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	req.UserID = userID
	updated, err := h.service.UpdatePreferences(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to update notification preferences"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"preferences": updated})
}
