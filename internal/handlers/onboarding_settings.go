package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/audit"
	"paysplit/internal/services/auth"
	"paysplit/internal/services/kyc"
	"paysplit/internal/services/schedule"
	"paysplit/internal/services/validation"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type OnboardingSettingsHandler struct {
	queries *db.Queries
	auth    *auth.Service
	audit   *audit.Service
}

func NewOnboardingSettingsHandler(queries *db.Queries, authSvc *auth.Service, auditSvc *audit.Service) *OnboardingSettingsHandler {
	return &OnboardingSettingsHandler{queries: queries, auth: authSvc, audit: auditSvc}
}

func parseContextUUID(c *gin.Context) (pgtype.UUID, bool) {
	var id pgtype.UUID
	raw := c.GetString("user_id")
	if err := id.Scan(raw); err != nil || !id.Valid || id.Bytes == ([16]byte{}) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		return id, false
	}
	return id, true
}

func decodeStrictJSON(c *gin.Context, target any, maxBytes int64) bool {
	if maxBytes <= 0 {
		maxBytes = 8192
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return false
	}
	return true
}

// ResendVerification handles POST /api/v1/auth/resend-verification (FR-01).
func (h *OnboardingSettingsHandler) ResendVerification(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		Email string `json:"email"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	email := strings.TrimSpace(req.Email)
	if email == "" || !strings.Contains(email, "@") || len(email) > 254 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid email address is required"})
		return
	}
	_ = h.auth.ResendVerification(c.Request.Context(), email)
	// Always return neutral success message to avoid account enumeration.
	c.JSON(http.StatusOK, gin.H{
		"message": "If an unverified account exists for that email, a verification link has been sent.",
	})
}

// RegisterExtended handles POST /api/v1/auth/register-full (FR-01 with name & confirm_password).
func (h *OnboardingSettingsHandler) RegisterExtended(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		FirstName       string `json:"first_name"`
		LastName        string `json:"last_name"`
		Email           string `json:"email"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirm_password"`
	}
	if !decodeStrictJSON(c, &req, 8192) {
		return
	}
	firstName := strings.TrimSpace(req.FirstName)
	lastName := strings.TrimSpace(req.LastName)
	email := strings.TrimSpace(req.Email)
	if firstName == "" || lastName == "" || email == "" || !strings.Contains(email, "@") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "first_name, last_name and a valid email are required"})
		return
	}
	if req.Password != req.ConfirmPassword {
		c.JSON(http.StatusBadRequest, gin.H{"error": validation.ErrPasswordMismatch.Error()})
		return
	}
	if err := validation.ValidatePasswordStrength(req.Password); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	result, err := h.auth.RegisterWithMetadata(c.Request.Context(), email, req.Password, firstName, lastName)
	if err != nil {
		handleAuthError(c, err)
		return
	}
	c.Data(http.StatusCreated, "application/json", result)
}

// ListCountries handles GET /api/v1/meta/countries (FR-03, Regional Adaptability).
func (h *OnboardingSettingsHandler) ListCountries(c *gin.Context) {
	countries := validation.SupportedCountries()
	items := make([]gin.H, 0, len(countries))
	for _, cr := range countries {
		items = append(items, gin.H{
			"code":          cr.Code,
			"name":          cr.Name,
			"dial_code":     cr.DialCode,
			"currency":      cr.Currency,
			"kyc_provider":  cr.KYCProvider,
			"kyc_available": cr.KYCProvider != "unconfigured",
			"phone_example": cr.Example,
		})
	}
	c.JSON(http.StatusOK, gin.H{"countries": items})
}

// UpdateCountryAndPhone handles PUT /api/v1/users/me/country (FR-03).
func (h *OnboardingSettingsHandler) UpdateCountryAndPhone(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var req struct {
		CountryCode string `json:"country_code"`
		PhoneNumber string `json:"phone_number"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	country, phone, err := validation.ValidateCountryPhone(req.CountryCode, req.PhoneNumber)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	updated, err := h.queries.UpdateUserCountryAndPhone(c.Request.Context(), userID, country, phone)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to update country and phone"})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		UserID: userID, ActorType: "user", Action: "profile.country_phone_updated",
		ResourceType: "user", ResourceID: c.GetString("user_id"),
		Metadata: map[string]any{"country_code": country}, IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{"user": updated})
}

// GetOnboarding handles GET /api/v1/users/me/onboarding (FR-02, FR-05).
func (h *OnboardingSettingsHandler) GetOnboarding(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	user, err := h.queries.GetUserExtended(ctx, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve onboarding status"})
		return
	}
	profileDone := user.FirstName.Valid && user.LastName.Valid && user.PhoneNumber.Valid && user.CountryCode != ""
	session, sessErr := h.queries.GetLatestKYCSession(ctx, db.GetLatestKYCSessionParams{UserID: userID, Environment: kyc.Environment})
	hasSession := sessErr == nil
	internalStatus := user.KycStatus
	if hasSession {
		internalStatus = session.Status
	}
	normStatus, nextAction := validation.NormalizeKYCStatus(internalStatus, hasSession)
	kycApproved := normStatus == "approved"

	acct, acctErr := h.queries.GetUserCollectionAccount(ctx, userID)
	hasActiveAcct := acctErr == nil && acct.Status == "active"

	eligibility, _ := kyc.GetEligibility(ctx, h.queries, userID)

	restrictions := make([]string, 0)
	if !profileDone {
		restrictions = append(restrictions, "profile_incomplete")
	}
	if !kycApproved {
		restrictions = append(restrictions, "kyc_required_for_financial_execution")
	}
	if !hasActiveAcct {
		restrictions = append(restrictions, "collection_account_not_provisioned")
	}

	step := "complete"
	if !profileDone {
		step = "complete_profile"
		nextAction = "Provide your first name, last name, country and valid phone number."
	} else if !kycApproved {
		step = "complete_kyc"
	} else if !hasActiveAcct {
		step = "provision_collection_account"
		nextAction = "Request your dedicated sandbox salary collection account."
	}

	c.JSON(http.StatusOK, gin.H{
		"email_verified":               true,
		"profile_completed":            profileDone,
		"country_code":                 user.CountryCode,
		"kyc_status":                   normStatus,
		"kyc_tier":                     eligibility.Tier,
		"collection_account_active":    hasActiveAcct,
		"expected_salary_day":          user.ExpectedSalaryDay,
		"financial_execution_allowed":  eligibility.DisbursementAllowed && hasActiveAcct,
		"configuration_allowed":        true,
		"next_step":                    step,
		"next_action_message":          nextAction,
		"restrictions":                 restrictions,
		"sandbox_pay_cycle_limit_kobo": eligibility.PayCycleLimitKobo,
	})
}

// GetSalarySchedule handles GET /api/v1/settings/salary-schedule (FR-08).
func (h *OnboardingSettingsHandler) GetSalarySchedule(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	user, err := h.queries.GetUserExtended(ctx, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve salary schedule"})
		return
	}
	now := time.Now().In(schedule.WAT)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, schedule.WAT)
	monthEnd := monthStart.AddDate(0, 1, 0).Add(-time.Nanosecond)
	_, count, _ := h.queries.GetUserConfirmedSalarySummary(
		ctx, userID,
		pgtype.Timestamptz{Time: monthStart, Valid: true},
		pgtype.Timestamptz{Time: monthEnd, Valid: true},
	)
	var dayPtr *int16
	if user.ExpectedSalaryDay.Valid {
		d := user.ExpectedSalaryDay.Int16
		dayPtr = &d
	}
	est := schedule.ComputeEstimate(dayPtr, now, count > 0)
	c.JSON(http.StatusOK, est)
}

// UpdateSalarySchedule handles PUT /api/v1/settings/salary-schedule (FR-08).
func (h *OnboardingSettingsHandler) UpdateSalarySchedule(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var req struct {
		ExpectedSalaryDay int `json:"expected_salary_day"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	if err := schedule.ValidateSalaryDay(req.ExpectedSalaryDay); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if _, err := h.queries.UpdateUserExpectedSalaryDay(c.Request.Context(), userID, int16(req.ExpectedSalaryDay)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to update expected salary day"})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		UserID: userID, ActorType: "user", Action: "settings.salary_day_updated",
		ResourceType: "user", ResourceID: c.GetString("user_id"),
		Metadata: map[string]any{"expected_salary_day": req.ExpectedSalaryDay}, IP: c.ClientIP(),
	})
	h.GetSalarySchedule(c)
}

// ExportData handles GET /api/v1/users/me/export (FR-26 / privacy export).
func (h *OnboardingSettingsHandler) ExportData(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	user, err := h.queries.GetUserExtended(ctx, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to export profile data"})
		return
	}
	wallets, _ := h.queries.ListUserWalletBalances(ctx, userID)
	bens, _ := h.queries.ListBeneficiariesExtended(ctx, userID)
	maskedBens := make([]gin.H, 0, len(bens))
	for _, b := range bens {
		maskedBens = append(maskedBens, gin.H{
			"id": b.ID, "name": b.Name, "category": b.Category,
			"bank_name": b.BankName, "account_name": b.AccountName,
			"account_number_masked": validation.MaskAccountNumber(b.AccountNumber),
			"narration":             b.Narration, "status": b.Status, "created_at": b.CreatedAt,
		})
	}
	rules, _ := h.queries.ListUserSplitRulesByStatus(ctx, userID, pgtype.Text{String: "all", Valid: true})
	txs, _ := h.queries.ListUserCentralTransactions(ctx, userID, db.CentralTxFilter{Limit: 1000, Offset: 0})
	h.audit.Log(ctx, audit.Event{
		UserID: userID, ActorType: "user", Action: "privacy.data_exported",
		ResourceType: "user", ResourceID: c.GetString("user_id"), IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{
		"exported_at":   time.Now().UTC().Format(time.RFC3339),
		"profile":       user,
		"wallets":       wallets,
		"beneficiaries": maskedBens,
		"split_rules":   rules,
		"transactions":  txs,
		"note":          "Sensitive identity documents and full bank account numbers are masked in exports.",
	})
}

// CloseAccount handles POST /api/v1/users/me/close (FR-25: preserves financial records).
func (h *OnboardingSettingsHandler) CloseAccount(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var req struct {
		Confirm bool   `json:"confirm"`
		Reason  string `json:"reason"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	if !req.Confirm {
		c.JSON(http.StatusBadRequest, gin.H{"error": "explicit confirmation (confirm: true) is required to close an account"})
		return
	}
	ctx := c.Request.Context()
	// Check for outstanding pending transfers or non-zero wallet balances before closing.
	pending, err := h.queries.GetPendingTransferReserveTotal(ctx, userID)
	if err == nil && pending > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "cannot close account while external transfers are pending or unresolved"})
		return
	}
	balances, _ := h.queries.ListUserWalletBalances(ctx, userID)
	for _, wb := range balances {
		if wb.BalanceKobo != 0 {
			c.JSON(http.StatusConflict, gin.H{"error": "cannot close account with non-zero wallet balances"})
			return
		}
	}
	reason := pgtype.Text{String: strings.TrimSpace(req.Reason), Valid: strings.TrimSpace(req.Reason) != ""}
	updated, err := h.queries.CloseUserAccount(ctx, userID, reason)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to close account"})
		return
	}
	h.audit.Log(ctx, audit.Event{
		UserID: userID, ActorType: "user", Action: "account.closed",
		ResourceType: "user", ResourceID: c.GetString("user_id"),
		Metadata: map[string]any{"financial_history_preserved": true}, IP: c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{
		"message":                     "account closed; financial records preserved under retention policy",
		"account_status":              updated.AccountStatus,
		"closed_at":                   updated.ClosedAt,
		"financial_history_preserved": true,
	})
}
