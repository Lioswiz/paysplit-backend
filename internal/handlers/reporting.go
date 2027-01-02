package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/audit"
	"paysplit/internal/services/kyc"
	"paysplit/internal/services/payout"
	"paysplit/internal/services/salaryexecution"
	"paysplit/internal/services/schedule"
	"paysplit/internal/services/splitengine"
	"paysplit/internal/services/statement"
	"paysplit/internal/services/validation"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type ReportingHandler struct {
	queries         *db.Queries
	salaryExecution *salaryexecution.Service
	payoutService   *payout.Service
	audit           *audit.Service
	executionOn     bool
}

func NewReportingHandler(
	queries *db.Queries,
	salaryExec *salaryexecution.Service,
	payoutSvc *payout.Service,
	auditSvc *audit.Service,
	executionEnabled bool,
) *ReportingHandler {
	return &ReportingHandler{
		queries:         queries,
		salaryExecution: salaryExec,
		payoutService:   payoutSvc,
		audit:           auditSvc,
		executionOn:     executionEnabled,
	}
}

func parseDateParam(raw string) (pgtype.Timestamptz, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return pgtype.Timestamptz{}, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return pgtype.Timestamptz{Time: t, Valid: true}, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return pgtype.Timestamptz{Time: t, Valid: true}, nil
	}
	return pgtype.Timestamptz{}, errors.New("invalid date format; use YYYY-MM-DD or RFC3339")
}

// Dashboard handles GET /api/v1/dashboard (FR-21).
func (h *ReportingHandler) Dashboard(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	now := time.Now().In(schedule.WAT)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, schedule.WAT)
	monthEnd := monthStart.AddDate(0, 1, 0).Add(-time.Nanosecond)
	periodLabel := now.Format("January 2006")

	user, err := h.queries.GetUserExtended(ctx, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to load dashboard"})
		return
	}

	confirmedMonthKobo, confirmedMonthCount, _ := h.queries.GetUserConfirmedSalarySummary(
		ctx, userID,
		pgtype.Timestamptz{Time: monthStart, Valid: true},
		pgtype.Timestamptz{Time: monthEnd, Valid: true},
	)
	totalConfirmedKobo, _, _ := h.queries.GetUserConfirmedSalarySummary(ctx, userID, pgtype.Timestamptz{}, pgtype.Timestamptz{})
	successfulWalletAllocs, _ := h.queries.GetSuccessfulWalletAllocationTotal(ctx, userID)
	successfulTransfers, _ := h.queries.GetSuccessfulTransferTotal(ctx, userID)
	pendingReserved, _ := h.queries.GetPendingTransferReserveTotal(ctx, userID)

	walletRows, _ := h.queries.ListUserWalletBalances(ctx, userID)
	var availableBalanceKobo, totalSavingsBalanceKobo int64
	for _, w := range walletRows {
		if w.Wallet.WalletType == "available" {
			availableBalanceKobo += w.BalanceKobo
		} else {
			totalSavingsBalanceKobo += w.BalanceKobo
		}
	}

	var acctView any
	hasActiveAcct := false
	if acct, err := h.queries.GetUserCollectionAccount(ctx, userID); err == nil {
		hasActiveAcct = acct.Status == "active"
		acctView = gin.H{
			"id":             acct.ID,
			"status":         acct.Status,
			"bank_name":      acct.BankName,
			"account_name":   acct.AccountName,
			"account_number": acct.AccountNumber,
			"currency":       acct.Currency,
			"environment":    acct.Environment,
		}
	}

	eligibility, _ := kyc.GetEligibility(ctx, h.queries, userID)
	session, sessErr := h.queries.GetLatestKYCSession(ctx, db.GetLatestKYCSessionParams{UserID: userID, Environment: kyc.Environment})
	internalStatus := user.KycStatus
	if sessErr == nil {
		internalStatus = session.Status
	}
	normKYC, nextAction := validation.NormalizeKYCStatus(internalStatus, sessErr == nil)

	var dayPtr *int16
	if user.ExpectedSalaryDay.Valid {
		d := user.ExpectedSalaryDay.Int16
		dayPtr = &d
	}
	salarySchedule := schedule.ComputeEstimate(dayPtr, now, confirmedMonthCount > 0)

	unallocated, _ := h.queries.ListUserUnallocatedSettledIncome(ctx, userID)
	var unallocatedKobo int64
	for _, ie := range unallocated {
		unallocatedKobo += ie.NetAmountKobo
	}

	recentSplits, _ := h.queries.ListUserSplitExecutions(ctx, userID, 5, 0)
	recentTxs, _ := h.queries.ListUserCentralTransactions(ctx, userID, db.CentralTxFilter{Limit: 10, Offset: 0})

	prompts := make([]string, 0)
	if !user.FirstName.Valid || !user.LastName.Valid || !user.PhoneNumber.Valid {
		prompts = append(prompts, "complete_profile")
	}
	if normKYC != "approved" {
		prompts = append(prompts, "complete_kyc")
	}
	if !hasActiveAcct {
		prompts = append(prompts, "provision_collection_account")
	}
	if !user.ExpectedSalaryDay.Valid {
		prompts = append(prompts, "set_expected_salary_date")
	}

	totalSuccessfulAllocations := successfulWalletAllocs + successfulTransfers

	c.JSON(http.StatusOK, gin.H{
		"period_label":                   periodLabel,
		"currency":                       "NGN",
		"salary_account":                 acctView,
		"current_available_balance_kobo": availableBalanceKobo,
		"total_savings_wallet_kobo":      totalSavingsBalanceKobo,
		"salary_received_period_kobo":    confirmedMonthKobo,
		"total_confirmed_salary_kobo":    totalConfirmedKobo,
		"total_successful_allocations":   totalSuccessfulAllocations,
		"pending_reserved_kobo":          pendingReserved,
		"unallocated_confirmed_kobo":     unallocatedKobo,
		"remainder_kobo":                 availableBalanceKobo,
		"expected_schedule":              salarySchedule,
		"wallets":                        walletRows,
		"recent_splits":                  recentSplits,
		"recent_transactions":            recentTxs,
		"run_now_eligible":               eligibility.DisbursementAllowed && hasActiveAcct && len(unallocated) > 0,
		"unallocated_income_count":       len(unallocated),
		"kyc_status":                     normKYC,
		"kyc_next_action":                nextAction,
		"setup_prompts":                  prompts,
	})
}

// ListIncomeEvents handles GET /api/v1/income-events (FR-07, FR-18).
func (h *ReportingHandler) ListIncomeEvents(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	events, err := h.queries.ListUserIncomeEvents(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve income events"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"income_events": events, "count": len(events)})
}

// GetIncomeEvent handles GET /api/v1/income-events/:id.
func (h *ReportingHandler) GetIncomeEvent(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var id pgtype.UUID
	if err := id.Scan(c.Param("id")); err != nil || !id.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid income event id"})
		return
	}
	ev, err := h.queries.GetUserIncomeEvent(c.Request.Context(), db.GetUserIncomeEventParams{ID: id, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "income event not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve income event"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"income_event": ev})
}

// ListExecutions handles GET /api/v1/executions (FR-20).
func (h *ReportingHandler) ListExecutions(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	limit, offset := parsePagination(c, 20, 100)
	rows, err := h.queries.ListUserSplitExecutions(c.Request.Context(), userID, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to list split executions"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"executions": rows, "limit": limit, "offset": offset})
}

// GetExecution handles GET /api/v1/executions/:id (FR-20).
func (h *ReportingHandler) GetExecution(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var eid pgtype.UUID
	if err := eid.Scan(c.Param("id")); err != nil || !eid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid execution id"})
		return
	}
	ctx := c.Request.Context()
	exec, err := h.queries.GetUserSplitExecution(ctx, userID, eid)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "split execution not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve split execution"})
		return
	}
	items, _ := h.queries.ListSplitExecutionItems(ctx, userID, eid)
	transfers, _ := h.queries.ListSalaryExecutionTransfers(ctx, db.ListSalaryExecutionTransfersParams{
		UserID: userID, SplitExecutionID: eid,
	})
	c.JSON(http.StatusOK, gin.H{
		"execution":      exec,
		"remainder_kobo": exec.TotalAmountKobo - exec.AllocatedAmountKobo,
		"items":          items,
		"transfers":      transfers,
	})
}

// ReviewRunNow handles POST /api/v1/executions/run-now/review (FR-18).
func (h *ReportingHandler) ReviewRunNow(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	eligibility, err := kyc.GetEligibility(ctx, h.queries, userID)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "unable to evaluate eligibility"})
		return
	}
	unallocated, err := h.queries.ListUserUnallocatedSettledIncome(ctx, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to inspect confirmed salary"})
		return
	}
	if len(unallocated) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"eligible": false,
			"reason":   "no_confirmed_unallocated_salary",
			"message":  "No confirmed, settled unallocated salary funds are available to split.",
		})
		return
	}
	rules, _ := h.queries.ListActiveSplitRules(ctx, userID)
	target := unallocated[0]
	plan, planErr := splitengine.CalculateWithSkipPolicy(target.NetAmountKobo, rules)
	if planErr != nil {
		c.JSON(http.StatusConflict, gin.H{"error": planErr.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"eligible":             eligibility.DisbursementAllowed,
		"preview_only":         true,
		"income_event_id":      target.ID,
		"net_salary_kobo":      target.NetAmountKobo,
		"provider_reference":   target.ProviderReference,
		"plan":                 plan,
		"disbursement_allowed": eligibility.DisbursementAllowed,
	})
}

// RunNow handles POST /api/v1/executions/run-now (FR-18).
func (h *ReportingHandler) RunNow(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var req struct {
		IncomeEventID string `json:"income_event_id"`
		Confirmed     bool   `json:"confirmed"`
	}
	if !decodeStrictJSON(c, &req, 4096) {
		return
	}
	if !req.Confirmed {
		c.JSON(http.StatusBadRequest, gin.H{"error": "explicit review confirmation (confirmed: true) is required"})
		return
	}
	if !h.executionOn {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":  "SALARY_EXECUTION_DISABLED",
			"error": "Sandbox salary execution is currently disabled by configuration.",
		})
		return
	}
	var incomeID pgtype.UUID
	if err := incomeID.Scan(req.IncomeEventID); err != nil || !incomeID.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid income_event_id is required"})
		return
	}
	res, err := h.salaryExecution.Execute(c.Request.Context(), userID, incomeID, "manual")
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	h.audit.Log(c.Request.Context(), audit.Event{
		UserID: userID, ActorType: "user", Action: "salary_execution.manual_run_now",
		ResourceType: "split_execution", ResourceID: uuidText(res.Execution.ID),
		Metadata: map[string]any{"replayed": res.Replayed, "allocated_kobo": res.Execution.AllocatedAmountKobo},
		IP:       c.ClientIP(),
	})
	c.JSON(http.StatusOK, gin.H{
		"execution":      res.Execution,
		"replayed":       res.Replayed,
		"remainder_kobo": res.Execution.TotalAmountKobo - res.Execution.AllocatedAmountKobo,
	})
}

// ListTransactions handles GET /api/v1/transactions (FR-22).
func (h *ReportingHandler) ListTransactions(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	limit, offset := parsePagination(c, 25, 200)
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

	optText := func(key string) pgtype.Text {
		if v := strings.TrimSpace(c.Query(key)); v != "" {
			return pgtype.Text{String: v, Valid: true}
		}
		return pgtype.Text{}
	}

	rows, err := h.queries.ListUserCentralTransactions(c.Request.Context(), userID, db.CentralTxFilter{
		TxType:        optText("type"),
		Status:        optText("status"),
		DestinationID: optText("destination_id"),
		DateFrom:      dateFrom,
		DateTo:        dateTo,
		Search:        optText("search"),
		Limit:         limit,
		Offset:        offset,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve transactions"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"transactions": rows,
		"count":        len(rows),
		"limit":        limit,
		"offset":       offset,
	})
}

// GetReceipt handles GET /api/v1/transactions/:id/receipt (FR-23).
func (h *ReportingHandler) GetReceipt(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	txID := strings.TrimSpace(c.Param("id"))
	rows, err := h.queries.ListUserCentralTransactions(c.Request.Context(), userID, db.CentralTxFilter{Limit: 500, Offset: 0})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to load transaction receipt"})
		return
	}
	for _, r := range rows {
		if uuidText(r.ID) == txID || r.Reference == txID {
			if r.Status != "successful" && r.Status != "completed" {
				c.JSON(http.StatusConflict, gin.H{
					"code":          "RECEIPT_UNAVAILABLE",
					"status":        r.Status,
					"error":         "Receipts are only generated for confirmed, successful transactions.",
					"failure_reason": r.FailureReason,
				})
				return
			}
			c.JSON(http.StatusOK, gin.H{
				"receipt": gin.H{
					"reference":          r.Reference,
					"transaction_type":   r.TransactionType,
					"description":        r.Description,
					"amount_kobo":        r.AmountKobo,
					"amount_formatted":   statement.FormatMoney(r.AmountKobo, r.Currency),
					"currency":           r.Currency,
					"source":             r.Source,
					"destination":        r.Destination,
					"status":             r.Status,
					"provider_reference": r.ProviderReference,
					"date":               r.OccurredAt,
					"authoritative":      true,
				},
			})
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "transaction not found"})
}

// DownloadStatement handles GET /api/v1/statements?format=csv|pdf&from=YYYY-MM-DD&to=YYYY-MM-DD (FR-22, FR-23).
func (h *ReportingHandler) DownloadStatement(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "csv")))
	if format != "csv" && format != "pdf" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "format must be csv or pdf"})
		return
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

	ctx := c.Request.Context()
	user, _ := h.queries.GetUserExtended(ctx, userID)
	accountName := strings.TrimSpace(user.FirstName.String + " " + user.LastName.String)
	if accountName == "" {
		accountName = c.GetString("user_email")
	}

	rows, err := h.queries.ListUserCentralTransactions(ctx, userID, db.CentralTxFilter{
		DateFrom: dateFrom,
		DateTo:   dateTo,
		Limit:    1000,
		Offset:   0,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to build statement"})
		return
	}

	lines := make([]statement.Line, 0, len(rows))
	for _, r := range rows {
		d := ""
		if r.OccurredAt.Valid {
			d = r.OccurredAt.Time.UTC().Format("2006-01-02")
		}
		lines = append(lines, statement.Line{
			Date:              d,
			Reference:         r.Reference,
			Type:              r.TransactionType,
			Description:       r.Description,
			Source:            r.Source,
			Destination:       r.Destination,
			AmountKobo:        r.AmountKobo,
			Currency:          r.Currency,
			Status:            r.Status,
			ProviderReference: r.ProviderReference.String,
		})
	}

	periodLabel := "All available history"
	if dateFrom.Valid || dateTo.Valid {
		fromStr := "beginning"
		if dateFrom.Valid {
			fromStr = dateFrom.Time.UTC().Format("2006-01-02")
		}
		toStr := "present"
		if dateTo.Valid {
			toStr = dateTo.Time.UTC().Format("2006-01-02")
		}
		periodLabel = fmt.Sprintf("%s to %s", fromStr, toStr)
	}

	data := statement.StatementData{
		Title:       "PaySplit Account Statement",
		AccountName: accountName,
		PeriodLabel: periodLabel,
		GeneratedAt: time.Now().UTC(),
		Currency:    "NGN",
		Lines:       lines,
	}

	if format == "csv" {
		body, err := statement.GenerateCSV(data)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to generate CSV statement"})
			return
		}
		c.Header("Content-Disposition", `attachment; filename="paysplit-statement.csv"`)
		c.Data(http.StatusOK, "text/csv; charset=utf-8", body)
		return
	}

	pdfBytes := statement.GeneratePDF(data)
	c.Header("Content-Disposition", `attachment; filename="paysplit-statement.pdf"`)
	c.Data(http.StatusOK, "application/pdf", pdfBytes)
}

// GetTransfer handles GET /api/v1/transfers/:id (FR-28).
func (h *ReportingHandler) GetTransfer(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var tid pgtype.UUID
	if err := tid.Scan(c.Param("id")); err != nil || !tid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid transfer id"})
		return
	}
	t, err := h.queries.GetUserTransfer(c.Request.Context(), tid, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "transfer not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "unable to retrieve transfer"})
		return
	}
	attempts, _ := h.queries.ListTransferAttempts(c.Request.Context(), userID, tid)
	c.JSON(http.StatusOK, gin.H{"transfer": t, "attempts": attempts})
}

// RequeryTransfer handles POST /api/v1/transfers/:id/requery (FR-28).
func (h *ReportingHandler) RequeryTransfer(c *gin.Context) {
	userID, ok := parseContextUUID(c)
	if !ok {
		return
	}
	var tid pgtype.UUID
	if err := tid.Scan(c.Param("id")); err != nil || !tid.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid transfer id"})
		return
	}
	updated, err := h.payoutService.RequeryAndReconcile(c.Request.Context(), userID, tid)
	if errors.Is(err, payout.ErrProviderDisabled) {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":  "PAYOUT_PROVIDER_DISABLED",
			"error": "External payout requery is unavailable while payout execution is disabled.",
		})
		return
	}
	if errors.Is(err, payout.ErrTransferNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "transfer not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "unable to reconcile transfer status"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"transfer": updated})
}
