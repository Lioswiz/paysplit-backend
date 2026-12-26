package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/adminauth"
	"paysplit/internal/services/audit"
	"paysplit/internal/services/validation"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type AdminHandler struct {
	queries *db.Queries
	auth    *adminauth.Service
	audit   *audit.Service
}

func NewAdminHandler(queries *db.Queries, authSvc *adminauth.Service, auditSvc *audit.Service) *AdminHandler {
	return &AdminHandler{queries: queries, auth: authSvc, audit: auditSvc}
}

func RequireAdmin(authSvc *adminauth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		parts := strings.Fields(header)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "admin authentication required"})
			return
		}
		info, err := authSvc.Authenticate(c.Request.Context(), parts[1])
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired admin session; customer credentials are not permitted"})
			return
		}
		c.Set("admin_session", info)
		c.Set("admin_id", uuidText(info.AdminID))
		c.Set("admin_role", info.Role)
		c.Set("admin_token", parts[1])
		c.Next()
	}
}

func requireAdminRole(c *gin.Context, allowed ...string) bool {
	role := c.GetString("admin_role")
	if !adminauth.HasRole(role, allowed...) {
		c.JSON(http.StatusForbidden, gin.H{"error": "insufficient admin permissions"})
		return false
	}
	return true
}

func currentAdmin(c *gin.Context) (db.AdminSessionInfo, bool) {
	v, ok := c.Get("admin_session")
	if !ok {
		return db.AdminSessionInfo{}, false
	}
	info, ok := v.(db.AdminSessionInfo)
	return info, ok
}

// Login handles POST /api/v1/admin/auth/login (FR-29).
func (h *AdminHandler) Login(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	res, err := h.auth.Login(c.Request.Context(), req.Email, req.Password, c.ClientIP(), c.Request.UserAgent())
	if errors.Is(err, adminauth.ErrInvalidCredentials) || errors.Is(err, adminauth.ErrAdminDisabled) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid admin credentials"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to sign in"})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		AdminID: res.Admin.ID, ActorType: "admin", Action: "admin.login",
		ResourceType: "admin", ResourceID: uuidText(res.Admin.ID), IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{
		"access_token": res.Token,
		"token_type":   "bearer",
		"expires_at":   res.ExpiresAt,
		"admin": gin.H{
			"id":           res.Admin.ID,
			"email":        res.Admin.Email,
			"first_name":   res.Admin.FirstName,
			"last_name":    res.Admin.LastName,
			"phone_number": res.Admin.PhoneNumber,
			"role":         res.Admin.Role,
		},
	})
}

// Logout handles POST /api/v1/admin/auth/logout (FR-29).
func (h *AdminHandler) Logout(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	info, ok := currentAdmin(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin authentication required"})
		return
	}
	_ = h.auth.Logout(c.Request.Context(), c.GetString("admin_token"))
	h.audit.Log(c.Request.Context(), audit.Event{
		AdminID: info.AdminID, ActorType: "admin", Action: "admin.logout",
		ResourceType: "admin", ResourceID: uuidText(info.AdminID), IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{"message": "admin logged out"})
}

// ForgotPassword handles POST /api/v1/admin/auth/forgot-password (FR-29).
func (h *AdminHandler) ForgotPassword(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		Email string `json:"email"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	_, adminID, _ := h.auth.RequestPasswordReset(c.Request.Context(), req.Email)
	if adminID.Valid {
		h.audit.Log(c.Request.Context(), audit.Event{
			AdminID: adminID, ActorType: "admin", Action: "admin.password_reset_requested",
			ResourceType: "admin", ResourceID: uuidText(adminID), IP: c.ClientIP(),
		})
	}
	c.JSON(http.StatusOK, gin.H{"message": "If an active admin account exists, a reset code has been dispatched."})
}

// ResetPassword handles POST /api/v1/admin/auth/reset-password (FR-29).
func (h *AdminHandler) ResetPassword(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		Email       string `json:"email"`
		Code        string `json:"code"`
		NewPassword string `json:"new_password"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	if err := validation.ValidatePasswordStrength(req.NewPassword); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	adminID, err := h.auth.ResetPassword(c.Request.Context(), req.Email, req.Code, req.NewPassword)
	if errors.Is(err, adminauth.ErrInvalidResetCode) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid or expired reset code"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to reset password"})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		AdminID: adminID, ActorType: "admin", Action: "admin.password_reset_completed",
		ResourceType: "admin", ResourceID: uuidText(adminID), IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{"message": "admin password reset successfully"})
}

// GetMe handles GET /api/v1/admin/me (FR-33).
func (h *AdminHandler) GetMe(c *gin.Context) {
	info, ok := currentAdmin(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin authentication required"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"admin": info})
}

// UpdateMe handles PATCH /api/v1/admin/me (FR-33).
func (h *AdminHandler) UpdateMe(c *gin.Context) {
	info, ok := currentAdmin(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin authentication required"})
		return
	}
	var req struct {
		FirstName   *string `json:"first_name"`
		LastName    *string `json:"last_name"`
		PhoneNumber *string `json:"phone_number"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	first := info.FirstName
	last := info.LastName
	phone := info.PhoneNumber
	if req.FirstName != nil {
		v := strings.TrimSpace(*req.FirstName)
		if v == "" || len([]rune(v)) > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid first_name"})
			return
		}
		first = v
	}
	if req.LastName != nil {
		v := strings.TrimSpace(*req.LastName)
		if v == "" || len([]rune(v)) > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid last_name"})
			return
		}
		last = v
	}
	if req.PhoneNumber != nil {
		v := strings.TrimSpace(*req.PhoneNumber)
		phone = pgtype.Text{String: v, Valid: v != ""}
	}
	updated, err := h.queries.UpdateAdminProfile(c.Request.Context(), info.AdminID, first, last, phone)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to update admin profile"})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		AdminID: info.AdminID, ActorType: "admin", Action: "admin.profile_updated",
		ResourceType: "admin", ResourceID: uuidText(info.AdminID), IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{"admin": updated})
}

// ChangePassword handles POST /api/v1/admin/me/change-password (FR-33).
func (h *AdminHandler) ChangePassword(c *gin.Context) {
	info, ok := currentAdmin(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin authentication required"})
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	if err := validation.ValidatePasswordStrength(req.NewPassword); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	err := h.auth.ChangePassword(c.Request.Context(), info.AdminID, req.CurrentPassword, req.NewPassword)
	if errors.Is(err, adminauth.ErrInvalidCredentials) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "current password is incorrect"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to change password"})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		AdminID: info.AdminID, ActorType: "admin", Action: "admin.password_changed",
		ResourceType: "admin", ResourceID: uuidText(info.AdminID), IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{"message": "password changed; all existing admin sessions revoked"})
}

// Overview handles GET /api/v1/admin/overview (FR-30).
func (h *AdminHandler) Overview(c *gin.Context) {
	overview, err := h.queries.AdminPlatformOverview(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve platform overview"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"overview": overview, "currency": "NGN"})
}

// ListUsers handles GET /api/v1/admin/users (FR-30).
func (h *AdminHandler) ListUsers(c *gin.Context) {
	limit, offset := parsePagination(c, 25, 100)
	var search, kycStatus pgtype.Text
	if s := strings.TrimSpace(c.Query("search")); s != "" {
		search = pgtype.Text{String: s, Valid: true}
	}
	if ks := strings.TrimSpace(c.Query("kyc_status")); ks != "" {
		kycStatus = pgtype.Text{String: ks, Valid: true}
	}
	rows, err := h.queries.AdminListUsers(c.Request.Context(), search, kycStatus, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to list users"})
		return
	}
	items := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		eligible := r.User.KycStatus == "verified" && r.CollectionAccountID.Valid && r.CollectionAccountStatus.String == "active"
		ineligibleReason := ""
		if !eligible {
			if r.User.KycStatus != "verified" {
				ineligibleReason = "user KYC is not verified"
			} else {
				ineligibleReason = "user does not have an active provisioned salary collection account"
			}
		}
		items = append(items, gin.H{
			"user":                      r.User,
			"collection_account_id":     r.CollectionAccountID,
			"collection_account_status": r.CollectionAccountStatus,
			"collection_bank_name":      r.CollectionBankName,
			"collection_account_number": r.CollectionAccountNumber,
			"test_payin_eligible":       eligible,
			"ineligibility_reason":      ineligibleReason,
		})
	}
	c.JSON(http.StatusOK, gin.H{"users": items, "limit": limit, "offset": offset})
}

// GetUserDetail handles GET /api/v1/admin/users/:id (FR-30, FR-31).
func (h *AdminHandler) GetUserDetail(c *gin.Context) {
	info, _ := currentAdmin(c)
	var uid pgtype.UUID
	if err := uid.Scan(c.Param("id")); err != nil || !uid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	ctx := c.Request.Context()
	user, err := h.queries.GetUserExtended(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve user"})
		return
	}
	acct, acctErr := h.queries.GetUserCollectionAccount(ctx, uid)
	var acctView any
	eligible := false
	if acctErr == nil {
		acctView = acct
		eligible = user.KycStatus == "verified" && acct.Status == "active"
	}
	wallets, _ := h.queries.ListUserWalletBalances(ctx, uid)
	bens, _ := h.queries.ListBeneficiariesExtended(ctx, uid)
	maskedBens := make([]gin.H, 0, len(bens))
	for _, b := range bens {
		maskedBens = append(maskedBens, formatBeneficiaryExt(b))
	}
	rules, _ := h.queries.ListUserSplitRulesByStatus(ctx, uid, pgtype.Text{String: "all", Valid: true})
	executions, _ := h.queries.ListUserSplitExecutions(ctx, uid, 50, 0)
	incomeEvents, _ := h.queries.ListUserIncomeEvents(ctx, uid)

	h.audit.Log(ctx, audit.Event{
		AdminID: info.AdminID, UserID: uid, ActorType: "admin", Action: "admin.user_inspected",
		ResourceType: "user", ResourceID: uuidText(uid), IP: c.ClientIP(),
	})

	c.JSON(http.StatusOK, gin.H{
		"user":                user,
		"collection_account":  acctView,
		"test_payin_eligible": eligible,
		"wallets":             wallets,
		"beneficiaries":       maskedBens,
		"split_rules":         rules,
		"executions":          executions,
		"income_events":       incomeEvents,
	})
}

// ListSalaryTransactions handles GET /api/v1/admin/salary-transactions (FR-31).
func (h *AdminHandler) ListSalaryTransactions(c *gin.Context) {
	limit, offset := parsePagination(c, 25, 100)
	var uid pgtype.UUID
	if raw := strings.TrimSpace(c.Query("user_id")); raw != "" {
		if err := uid.Scan(raw); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user_id filter"})
			return
		}
	}
	var status pgtype.Text
	if raw := strings.TrimSpace(c.Query("status")); raw != "" {
		status = pgtype.Text{String: raw, Valid: true}
	}
	dateFrom, err := parseDateParam(c.Query("from"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	dateTo, err := parseDateParam(c.Query("to"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	rows, err := h.queries.AdminListSalaryTransactions(c.Request.Context(), uid, status, dateFrom, dateTo, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to list salary transactions"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"transactions": rows, "limit": limit, "offset": offset})
}

// InitiateTestPayin handles POST /api/v1/admin/test-payins (FR-32).
// Creates an auditable pending sandbox pay-in strictly for verified users with provisioned accounts.
// Status stays 'pending' until the real provider confirmation / webhook event settles it.
func (h *AdminHandler) InitiateTestPayin(c *gin.Context) {
	if !requireAdminRole(c, "ops_admin") {
		return
	}
	info, _ := currentAdmin(c)
	var req struct {
		UserID     string `json:"user_id"`
		AmountKobo int64  `json:"amount_kobo"`
		Notes      string `json:"notes"`
		Confirmed  bool   `json:"confirmed"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	if !req.Confirmed {
		c.JSON(http.StatusBadRequest, gin.H{"error": "explicit confirmation (confirmed: true) is required"})
		return
	}
	if req.AmountKobo <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "amount_kobo must be greater than zero"})
		return
	}
	var uid pgtype.UUID
	if err := uid.Scan(req.UserID); err != nil || !uid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid user_id is required"})
		return
	}

	ctx := c.Request.Context()
	user, err := h.queries.GetUserExtended(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to load user"})
		return
	}
	if user.KycStatus != "verified" {
		c.JSON(http.StatusForbidden, gin.H{"error": "only verified users are eligible for sandbox test pay-ins"})
		return
	}
	acct, err := h.queries.GetUserCollectionAccount(ctx, uid)
	if err != nil || acct.Status != "active" {
		c.JSON(http.StatusForbidden, gin.H{"error": "user must have an active provisioned sandbox collection account"})
		return
	}

	var rnd [6]byte
	_, _ = rand.Read(rnd[:])
	providerRef := fmt.Sprintf("admin-sandbox-payin-%d-%s", time.Now().UTC().Unix(), hex.EncodeToString(rnd[:]))

	ie, err := h.queries.CreatePendingIncomeEvent(ctx, db.CreatePendingIncomeEventParams{
		UserID:              uid,
		CollectionAccountID: acct.ID,
		Provider:            acct.Provider,
		ProviderReference:   providerRef,
		AmountKobo:          req.AmountKobo,
		ReceivedAt:          pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to record pending sandbox income event"})
		return
	}

	payin, err := h.queries.CreateAdminTestPayin(ctx, db.AdminTestPayin{
		AdminID:             info.AdminID,
		UserID:              uid,
		CollectionAccountID: acct.ID,
		IncomeEventID:       ie.ID,
		AmountKobo:          req.AmountKobo,
		Provider:            acct.Provider,
		ProviderReference:   providerRef,
		Notes:               pgtype.Text{String: strings.TrimSpace(req.Notes), Valid: strings.TrimSpace(req.Notes) != ""},
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to record admin test pay-in"})
		return
	}

	h.audit.Log(ctx, audit.Event{
		AdminID: info.AdminID, UserID: uid, ActorType: "admin", Action: "admin.test_payin_initiated",
		ResourceType: "admin_test_payin", ResourceID: uuidText(payin.ID),
		Metadata: map[string]any{"provider_reference": providerRef, "amount_kobo": req.AmountKobo, "environment": "sandbox"},
		IP:       c.ClientIP(),
	})

	c.JSON(http.StatusCreated, gin.H{
		"test_payin":   payin,
		"income_event": ie,
		"environment":  "sandbox",
		"status":       "pending",
		"note":         "Pay-in recorded as pending. It will enter the split engine only after authoritative provider settlement confirmation.",
	})
}

// ListTestPayins handles GET /api/v1/admin/test-payins (FR-32).
func (h *AdminHandler) ListTestPayins(c *gin.Context) {
	limit, offset := parsePagination(c, 25, 100)
	var uid pgtype.UUID
	if raw := strings.TrimSpace(c.Query("user_id")); raw != "" {
		if err := uid.Scan(raw); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user_id filter"})
			return
		}
	}
	items, err := h.queries.ListAdminTestPayins(c.Request.Context(), uid, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to list test pay-ins"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"test_payins": items, "limit": limit, "offset": offset})
}

// ListAuditLogs handles GET /api/v1/admin/audit-logs (FR-26, FR-29).
func (h *AdminHandler) ListAuditLogs(c *gin.Context) {
	limit, offset := parsePagination(c, 50, 200)
	var uid, aid pgtype.UUID
	var actor pgtype.Text
	if raw := strings.TrimSpace(c.Query("user_id")); raw != "" {
		if err := uid.Scan(raw); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user_id"})
			return
		}
	}
	if raw := strings.TrimSpace(c.Query("admin_id")); raw != "" {
		if err := aid.Scan(raw); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid admin_id"})
			return
		}
	}
	if raw := strings.TrimSpace(c.Query("actor_type")); raw != "" {
		actor = pgtype.Text{String: raw, Valid: true}
	}
	logs, err := h.queries.ListAdminAuditLogs(c.Request.Context(), uid, aid, actor, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to list audit logs"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"audit_logs": logs, "limit": limit, "offset": offset})
}
