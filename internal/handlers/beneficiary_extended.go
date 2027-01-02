package handlers

import (
	"errors"
	"net/http"
	"strings"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/audit"
	"paysplit/internal/services/beneficiary"
	"paysplit/internal/services/validation"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type BeneficiaryExtendedHandler struct {
	queries *db.Queries
	audit   *audit.Service
}

func NewBeneficiaryExtendedHandler(queries *db.Queries, auditSvc *audit.Service) *BeneficiaryExtendedHandler {
	return &BeneficiaryExtendedHandler{queries: queries, audit: auditSvc}
}

func (h *BeneficiaryExtendedHandler) Register(routes *gin.RouterGroup) {
	routes.POST("/detailed", h.CreateDetailed)
	routes.PUT("/:id/details", h.UpdateDetails)
	routes.GET("/:id/details", h.GetDetails)
}

func formatBeneficiaryExt(b db.BeneficiaryExtended) gin.H {
	return gin.H{
		"id":                    b.ID,
		"user_id":               b.UserID,
		"name":                  b.Name,
		"category":              b.Category,
		"bank_name":             b.BankName,
		"bank_code":             b.BankCode,
		"account_name":          b.AccountName,
		"account_number_masked": validation.MaskAccountNumber(b.AccountNumber),
		"narration":             b.Narration,
		"is_verified":           b.IsVerified,
		"status":                b.Status,
		"created_at":            b.CreatedAt,
		"updated_at":            b.UpdatedAt,
	}
}

// CreateDetailed handles POST /api/v1/beneficiaries/detailed (FR-12).
func (h *BeneficiaryExtendedHandler) CreateDetailed(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var req struct {
		Name          string `json:"name"`
		Category      string `json:"category"`
		BankName      string `json:"bank_name"`
		BankCode      string `json:"bank_code"`
		AccountName   string `json:"account_name"`
		AccountNumber string `json:"account_number"`
		Narration     string `json:"narration"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	baseReq := beneficiary.CreateRequest{
		Name:          strings.TrimSpace(req.Name),
		BankName:      strings.TrimSpace(req.BankName),
		BankCode:      strings.TrimSpace(req.BankCode),
		AccountName:   strings.TrimSpace(req.AccountName),
		AccountNumber: strings.TrimSpace(req.AccountNumber),
	}
	if err := beneficiary.ValidateRequest(baseReq); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid beneficiary details"})
		return
	}
	category, err := validation.NormalizeBeneficiaryCategory(req.Category)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid beneficiary category; allowed: family, personal, rent, utilities, education, bills, other"})
		return
	}
	var narration pgtype.Text
	if n := strings.TrimSpace(req.Narration); n != "" {
		if len([]rune(n)) > 200 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "narration must be at most 200 characters"})
			return
		}
		narration = pgtype.Text{String: n, Valid: true}
	}

	b, err := h.queries.CreateBeneficiaryDetailed(
		c.Request.Context(), userID, baseReq.Name, category,
		baseReq.BankName, baseReq.BankCode, baseReq.AccountName, baseReq.AccountNumber, narration,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "beneficiary already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to create beneficiary"})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		UserID: userID, ActorType: "user", Action: "beneficiary.created",
		ResourceType: "beneficiary", ResourceID: uuidText(b.ID),
		Metadata: map[string]any{"category": category, "bank_code": b.BankCode}, IP: c.ClientIP(),
	})
	c.JSON(http.StatusCreated, gin.H{
		"beneficiary":       formatBeneficiaryExt(b),
		"payment_initiated": false,
	})
}

// UpdateDetails handles PUT /api/v1/beneficiaries/:id/details (FR-12).
// Automatically resets is_verified when critical bank/account details change.
func (h *BeneficiaryExtendedHandler) UpdateDetails(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var bid pgtype.UUID
	if err := bid.Scan(c.Param("id")); err != nil || !bid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid beneficiary id"})
		return
	}
	var req struct {
		Name          string `json:"name"`
		Category      string `json:"category"`
		BankName      string `json:"bank_name"`
		BankCode      string `json:"bank_code"`
		AccountName   string `json:"account_name"`
		AccountNumber string `json:"account_number"`
		Narration     string `json:"narration"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	baseReq := beneficiary.CreateRequest{
		Name:          strings.TrimSpace(req.Name),
		BankName:      strings.TrimSpace(req.BankName),
		BankCode:      strings.TrimSpace(req.BankCode),
		AccountName:   strings.TrimSpace(req.AccountName),
		AccountNumber: strings.TrimSpace(req.AccountNumber),
	}
	if err := beneficiary.ValidateRequest(baseReq); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid beneficiary details"})
		return
	}
	category, err := validation.NormalizeBeneficiaryCategory(req.Category)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid beneficiary category"})
		return
	}
	var narration pgtype.Text
	if n := strings.TrimSpace(req.Narration); n != "" {
		narration = pgtype.Text{String: n, Valid: true}
	}

	updated, err := h.queries.UpdateBeneficiaryDetails(
		c.Request.Context(), bid, userID, baseReq.Name, category, narration,
		baseReq.BankName, baseReq.BankCode, baseReq.AccountName, baseReq.AccountNumber,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "active beneficiary not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to update beneficiary"})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		UserID: userID, ActorType: "user", Action: "beneficiary.updated",
		ResourceType: "beneficiary", ResourceID: uuidText(updated.ID),
		Metadata: map[string]any{"is_verified": updated.IsVerified}, IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{
		"beneficiary":            formatBeneficiaryExt(updated),
		"revalidation_required":  !updated.IsVerified,
	})
}

// GetDetails handles GET /api/v1/beneficiaries/:id/details (FR-13).
func (h *BeneficiaryExtendedHandler) GetDetails(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var bid pgtype.UUID
	if err := bid.Scan(c.Param("id")); err != nil || !bid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid beneficiary id"})
		return
	}
	ctx := c.Request.Context()
	b, err := h.queries.GetBeneficiaryExtended(ctx, bid, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "beneficiary not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve beneficiary"})
		return
	}

	var linkedRule any
	if r, err := h.queries.GetUserBeneficiaryLinkedRule(ctx, userID, bid); err == nil {
		linkedRule = r
	}
	limit, offset := parsePagination(c, 20, 100)
	transfers, _ := h.queries.ListBeneficiaryTransfers(ctx, userID, bid, limit, offset)

	c.JSON(http.StatusOK, gin.H{
		"beneficiary": formatBeneficiaryExt(b),
		"linked_rule": linkedRule,
		"transfers":   transfers,
	})
}
