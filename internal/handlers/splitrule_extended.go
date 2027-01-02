package handlers

import (
	"errors"
	"net/http"
	"strings"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/audit"
	"paysplit/internal/services/kyc"
	"paysplit/internal/services/validation"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type SplitRuleExtendedHandler struct {
	queries *db.Queries
	audit   *audit.Service
}

func NewSplitRuleExtendedHandler(queries *db.Queries, auditSvc *audit.Service) *SplitRuleExtendedHandler {
	return &SplitRuleExtendedHandler{queries: queries, audit: auditSvc}
}

func (h *SplitRuleExtendedHandler) Register(routes *gin.RouterGroup) {
	routes.POST("/draft", h.CreateDraft)
	routes.GET("/filter", h.ListByStatus)
	routes.POST("/:id/activate", h.Activate)
	routes.POST("/:id/pause", h.Pause)
	routes.POST("/:id/resume", h.Resume)
	routes.GET("/:id/history", h.History)
}

// CreateDraft handles POST /api/v1/split-rules/draft (FR-14, FR-15, FR-16).
func (h *SplitRuleExtendedHandler) CreateDraft(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var req struct {
		Name            string `json:"name"`
		DestinationType string `json:"destination_type"`
		WalletID        string `json:"wallet_id"`
		BeneficiaryID   string `json:"beneficiary_id"`
		AllocationType  string `json:"allocation_type"`
		FixedAmountKobo *int64 `json:"fixed_amount_kobo"`
		PercentageBps   *int32 `json:"percentage_bps"`
		Priority        int32  `json:"priority"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if len([]rune(name)) < 2 || len([]rune(name)) > 150 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "rule name must be 2-150 characters"})
		return
	}
	if err := validation.ValidatePriority(req.Priority); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	var wid, bid pgtype.UUID
	switch req.DestinationType {
	case "wallet":
		if err := wid.Scan(req.WalletID); err != nil || !wid.Valid || req.BeneficiaryID != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "valid wallet_id required and beneficiary_id must be empty"})
			return
		}
		if _, err := h.queries.GetUserWallet(c.Request.Context(), db.GetUserWalletParams{ID: wid, UserID: userID}); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "owned wallet not found"})
			return
		}
	case "beneficiary":
		if err := bid.Scan(req.BeneficiaryID); err != nil || !bid.Valid || req.WalletID != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "valid beneficiary_id required and wallet_id must be empty"})
			return
		}
		if _, err := h.queries.GetUserBeneficiary(c.Request.Context(), db.GetUserBeneficiaryParams{ID: bid, UserID: userID}); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "owned beneficiary not found"})
			return
		}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "destination_type must be wallet or beneficiary"})
		return
	}

	var fixed pgtype.Int8
	var pct pgtype.Int4
	switch req.AllocationType {
	case "fixed":
		if req.FixedAmountKobo == nil || *req.FixedAmountKobo <= 0 || req.PercentageBps != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "positive fixed_amount_kobo required and percentage_bps must be empty"})
			return
		}
		fixed = pgtype.Int8{Int64: *req.FixedAmountKobo, Valid: true}
	case "percentage":
		if req.PercentageBps == nil || *req.PercentageBps < 1 || *req.PercentageBps > 10000 || req.FixedAmountKobo != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "percentage_bps between 1 and 10000 required and fixed_amount_kobo must be empty"})
			return
		}
		pct = pgtype.Int4{Int32: *req.PercentageBps, Valid: true}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "allocation_type must be fixed or percentage"})
		return
	}

	rule, err := h.queries.CreateSplitRuleWithStatus(
		c.Request.Context(), userID, name, req.DestinationType, wid, bid,
		req.AllocationType, fixed, pct, req.Priority, "draft",
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "a split rule already exists for this destination; reconfigure the existing rule instead"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to create draft split rule"})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		UserID: userID, ActorType: "user", Action: "split_rule.draft_created",
		ResourceType: "split_rule", ResourceID: uuidText(rule.ID), IP: c.ClientIP(),
	})
	c.JSON(http.StatusCreated, gin.H{"split_rule": rule, "execution_initiated": false})
}

// ListByStatus handles GET /api/v1/split-rules/filter?status=all|active|paused|draft (FR-17).
func (h *SplitRuleExtendedHandler) ListByStatus(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	raw := strings.ToLower(strings.TrimSpace(c.Query("status")))
	var status pgtype.Text
	switch raw {
	case "":
		// default excludes deleted
	case "all", "active", "paused", "draft", "deleted":
		status = pgtype.Text{String: raw, Valid: true}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid status filter; allowed: all, active, paused, draft"})
		return
	}
	rules, err := h.queries.ListUserSplitRulesByStatus(c.Request.Context(), userID, status)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to list split rules"})
		return
	}
	eligibility, _ := kyc.GetEligibility(c.Request.Context(), h.queries, userID)
	blockedReason := ""
	if !eligibility.DisbursementAllowed {
		blockedReason = "KYC verification required before rules can execute financially"
	}
	c.JSON(http.StatusOK, gin.H{
		"split_rules":                 rules,
		"financial_execution_allowed": eligibility.DisbursementAllowed,
		"blocked_reason":              blockedReason,
	})
}

// Activate handles POST /api/v1/split-rules/:id/activate (FR-16).
func (h *SplitRuleExtendedHandler) Activate(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var rid pgtype.UUID
	if err := rid.Scan(c.Param("id")); err != nil || !rid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid rule id"})
		return
	}
	var req struct {
		Confirmed bool `json:"confirmed"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	if !req.Confirmed {
		c.JSON(http.StatusBadRequest, gin.H{"error": "explicit review confirmation (confirmed: true) is required to activate a split rule"})
		return
	}
	ctx := c.Request.Context()
	eligibility, err := kyc.GetEligibility(ctx, h.queries, userID)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "unable to verify eligibility"})
		return
	}
	if !eligibility.DisbursementAllowed {
		c.JSON(http.StatusForbidden, gin.H{
			"code":  "KYC_REQUIRED",
			"error": "Complete KYC verification is required before activating split rules for financial execution.",
		})
		return
	}
	updated, err := h.queries.SetSplitRuleStatus(ctx, rid, userID, "active")
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "split rule not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to activate split rule"})
		return
	}
	h.audit.Log(ctx, audit.Event{
		UserID: userID, ActorType: "user", Action: "split_rule.activated",
		ResourceType: "split_rule", ResourceID: uuidText(rid), IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{"split_rule": updated})
}

// Pause handles POST /api/v1/split-rules/:id/pause (FR-17).
func (h *SplitRuleExtendedHandler) Pause(c *gin.Context) {
	h.changeRuleStatus(c, "paused", "split_rule.paused")
}

// Resume handles POST /api/v1/split-rules/:id/resume (FR-17).
func (h *SplitRuleExtendedHandler) Resume(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	eligibility, _ := kyc.GetEligibility(c.Request.Context(), h.queries, userID)
	if !eligibility.DisbursementAllowed {
		c.JSON(http.StatusForbidden, gin.H{
			"code":  "KYC_REQUIRED",
			"error": "Complete KYC verification is required before resuming split rules.",
		})
		return
	}
	h.changeRuleStatus(c, "active", "split_rule.resumed")
}

func (h *SplitRuleExtendedHandler) changeRuleStatus(c *gin.Context, status, auditAction string) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var rid pgtype.UUID
	if err := rid.Scan(c.Param("id")); err != nil || !rid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid rule id"})
		return
	}
	updated, err := h.queries.SetSplitRuleStatus(c.Request.Context(), rid, userID, status)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "split rule not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to update split rule status"})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		UserID: userID, ActorType: "user", Action: auditAction,
		ResourceType: "split_rule", ResourceID: uuidText(rid), IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{"split_rule": updated})
}

// History handles GET /api/v1/split-rules/:id/history (FR-17).
func (h *SplitRuleExtendedHandler) History(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var rid pgtype.UUID
	if err := rid.Scan(c.Param("id")); err != nil || !rid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid rule id"})
		return
	}
	limit, offset := parsePagination(c, 20, 100)
	history, err := h.queries.ListRuleExecutionHistory(c.Request.Context(), userID, rid, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve rule history"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"history": history, "count": len(history)})
}
