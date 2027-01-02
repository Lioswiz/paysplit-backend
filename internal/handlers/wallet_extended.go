package handlers

import (
	"errors"
	"net/http"
	"strings"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/audit"
	"paysplit/internal/services/validation"
	"paysplit/internal/services/wallet"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type WalletExtendedHandler struct {
	queries *db.Queries
	wallets *wallet.Service
	audit   *audit.Service
}

func NewWalletExtendedHandler(queries *db.Queries, wallets *wallet.Service, auditSvc *audit.Service) *WalletExtendedHandler {
	return &WalletExtendedHandler{queries: queries, wallets: wallets, audit: auditSvc}
}

func (h *WalletExtendedHandler) Register(routes *gin.RouterGroup) {
	routes.POST("/detailed", h.CreateDetailed)
	routes.PUT("/:id/details", h.UpdateDetails)
	routes.GET("/:id/details", h.GetDetails)
	routes.POST("/:id/returns/review", h.ReviewReturn)
	routes.POST("/:id/returns", h.ExecuteReturn)
}

func computeProgress(balanceKobo int64, target pgtype.Int8) *float64 {
	if !target.Valid || target.Int64 <= 0 {
		return nil
	}
	pct := float64(balanceKobo) * 100.0 / float64(target.Int64)
	if pct < 0 {
		pct = 0
	}
	return &pct
}

// CreateDetailed handles POST /api/v1/wallets/detailed (FR-09).
func (h *WalletExtendedHandler) CreateDetailed(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var req struct {
		Name             string `json:"name"`
		Category         string `json:"category"`
		TargetAmountKobo *int64 `json:"target_amount_kobo"`
		Description      string `json:"description"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if err := wallet.ValidateName(name); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid wallet name"})
		return
	}
	category, err := validation.NormalizeWalletCategory(req.Category)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid wallet category; allowed: savings, emergency, rent, bills, education, travel, investment, other"})
		return
	}
	var target pgtype.Int8
	if req.TargetAmountKobo != nil {
		if *req.TargetAmountKobo <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "target_amount_kobo must be greater than zero"})
			return
		}
		target = pgtype.Int8{Int64: *req.TargetAmountKobo, Valid: true}
	}
	var desc pgtype.Text
	if d := strings.TrimSpace(req.Description); d != "" {
		desc = pgtype.Text{String: d, Valid: true}
	}

	ctx := c.Request.Context()
	w, err := h.queries.CreateSavingsWalletDetailed(ctx, userID, name, category, target, desc)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "wallet with that name already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to create wallet"})
		return
	}
	// Ensure corresponding ledger liability account exists
	_, _ = h.wallets.Balance(ctx, c.GetString("user_id"), uuidText(w.ID))
	h.audit.Log(ctx, audit.Event{
		UserID: userID, ActorType: "user", Action: "wallet.created",
		ResourceType: "wallet", ResourceID: uuidText(w.ID),
		Metadata: map[string]any{"category": category}, IP: c.ClientIP(),
	})
	c.JSON(http.StatusCreated, gin.H{
		"wallet":       w,
		"balance_kobo": 0,
		"note":         "Category is informational only and does not represent an investment product.",
	})
}

// UpdateDetails handles PUT /api/v1/wallets/:id/details (FR-09 / FR-10).
func (h *WalletExtendedHandler) UpdateDetails(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var wid pgtype.UUID
	if err := wid.Scan(c.Param("id")); err != nil || !wid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid wallet id"})
		return
	}
	var req struct {
		Name             string `json:"name"`
		Category         string `json:"category"`
		TargetAmountKobo *int64 `json:"target_amount_kobo"`
		Description      string `json:"description"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if err := wallet.ValidateName(name); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid wallet name"})
		return
	}
	category, err := validation.NormalizeWalletCategory(req.Category)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid wallet category"})
		return
	}
	var target pgtype.Int8
	if req.TargetAmountKobo != nil {
		if *req.TargetAmountKobo <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "target_amount_kobo must be greater than zero"})
			return
		}
		target = pgtype.Int8{Int64: *req.TargetAmountKobo, Valid: true}
	}
	var desc pgtype.Text
	if d := strings.TrimSpace(req.Description); d != "" {
		desc = pgtype.Text{String: d, Valid: true}
	}

	updated, err := h.queries.UpdateSavingsWalletDetails(c.Request.Context(), wid, userID, name, category, target, desc)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "active savings wallet not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to update wallet"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"wallet": updated})
}

// GetDetails handles GET /api/v1/wallets/:id/details (FR-10).
func (h *WalletExtendedHandler) GetDetails(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var wid pgtype.UUID
	if err := wid.Scan(c.Param("id")); err != nil || !wid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid wallet id"})
		return
	}
	ctx := c.Request.Context()
	w, err := h.queries.GetWalletExtended(ctx, wid, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "wallet not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve wallet"})
		return
	}

	totals, _ := h.queries.GetUserWalletTotals(ctx, userID, wid)
	balanceKobo := totals.TotalAllocatedKobo - totals.TotalReturnedKobo

	var linkedRule any
	if r, err := h.queries.GetUserWalletLinkedRule(ctx, userID, wid); err == nil {
		linkedRule = r
	}

	limit, offset := parsePagination(c, 20, 100)
	activity, _ := h.queries.ListUserCentralTransactions(ctx, userID, db.CentralTxFilter{
		DestinationID: pgtype.Text{String: uuidText(wid), Valid: true},
		Limit:         limit,
		Offset:        offset,
	})

	c.JSON(http.StatusOK, gin.H{
		"wallet":                   w,
		"available_balance_kobo":   balanceKobo,
		"total_allocated_kobo":     totals.TotalAllocatedKobo,
		"total_returned_kobo":      totals.TotalReturnedKobo,
		"pending_unavailable_kobo": 0,
		"target_amount_kobo":       w.TargetAmountKobo,
		"target_progress_percent":  computeProgress(balanceKobo, w.TargetAmountKobo),
		"target_is_informational":  true,
		"linked_rule":              linkedRule,
		"activity":                 activity,
		"wallet_return_supported":  false,
	})
}

// ReviewReturn handles POST /api/v1/wallets/:id/returns/review (FR-11 provider-conditional).
func (h *WalletExtendedHandler) ReviewReturn(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{
		"code":      "WALLET_RETURN_UNAVAILABLE",
		"supported": false,
		"error":     "Wallet-to-collection-account return is not currently supported by the configured Squad sandbox provider. Per FR-11, this capability is explicitly disclosed as unavailable rather than simulated.",
	})
}

// ExecuteReturn handles POST /api/v1/wallets/:id/returns (FR-11 provider-conditional).
func (h *WalletExtendedHandler) ExecuteReturn(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{
		"code":      "WALLET_RETURN_UNAVAILABLE",
		"supported": false,
		"error":     "Wallet-to-collection-account return is not currently supported by the configured Squad sandbox provider. No funds were moved.",
	})
}
