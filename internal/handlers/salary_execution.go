package handlers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"

	"paysplit/internal/services/salaryexecution"
	"paysplit/internal/services/splitengine"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

type salaryExecutionService interface {
	Execute(
		context.Context,
		pgtype.UUID,
		pgtype.UUID,
		string,
	) (salaryexecution.Result, error)
}

type SalaryExecutionHandler struct {
	service salaryExecutionService
	enabled bool
}

func NewSalaryExecutionHandler(
	service salaryExecutionService,
	enabled bool,
) *SalaryExecutionHandler {
	return &SalaryExecutionHandler{
		service: service,
		enabled: enabled,
	}
}

func (h *SalaryExecutionHandler) Register(
	routes *gin.RouterGroup,
) {
	routes.POST("/:id/execute", h.Execute)
}

func (h *SalaryExecutionHandler) Execute(c *gin.Context) {

	c.Header("Cache-Control", "no-store")

	authenticatedUser, ok := walletUserID(c)

	if !ok {
		return
	}

	var userID pgtype.UUID

	if err := userID.Scan(authenticatedUser); err != nil ||
		!userID.Valid ||
		userID.Bytes == ([16]byte{}) {

		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Authentication required",
		})

		return
	}

	var incomeID pgtype.UUID

	if err := incomeID.Scan(c.Param("id")); err != nil ||
		!incomeID.Valid ||
		incomeID.Bytes == ([16]byte{}) {

		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid income event ID",
		})

		return
	}

	body, err := io.ReadAll(
		http.MaxBytesReader(c.Writer, c.Request.Body, 1024),
	)

	if err != nil {
		var oversized *http.MaxBytesError

		if errors.As(err, &oversized) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{
				"error": "Request body too large",
			})
		} else {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid request body",
			})
		}

		return
	}

	if len(bytes.TrimSpace(body)) != 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Salary execution does not accept a request body",
		})

		return
	}

	if !h.enabled {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":  "SALARY_EXECUTION_DISABLED",
			"error": "Sandbox salary execution is currently unavailable",
		})

		return
	}

	result, err := h.service.Execute(
		c.Request.Context(),
		userID,
		incomeID,
		"manual",
	)

	if err != nil {
		switch {

		case errors.Is(err, salaryexecution.ErrInvalidRequest):

			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid execution request",
			})

		case errors.Is(err, salaryexecution.ErrIncomeUnavailable):

			c.JSON(http.StatusNotFound, gin.H{
				"code":  "SETTLED_INCOME_UNAVAILABLE",
				"error": "Eligible settled income not found",
			})

		case errors.Is(err, salaryexecution.ErrNotEligible):

			c.JSON(http.StatusForbidden, gin.H{
				"code":  "FINANCIAL_ELIGIBILITY_REQUIRED",
				"error": "Salary execution is not permitted",
			})

		case errors.Is(err, salaryexecution.ErrCycleUnavailable):

			c.JSON(http.StatusConflict, gin.H{
				"code":  "PAY_CYCLE_UNAVAILABLE",
				"error": "Salary pay cycle is unavailable",
			})

		case errors.Is(err, salaryexecution.ErrDestinationUnavailable):

			c.JSON(http.StatusConflict, gin.H{
				"code":  "DESTINATION_UNAVAILABLE",
				"error": "One or more salary destinations are unavailable",
			})

		case errors.Is(err, salaryexecution.ErrExecutionConflict):

			c.JSON(http.StatusConflict, gin.H{
				"code":  "EXECUTION_CONFLICT",
				"error": "Conflicting salary execution",
			})

		case errors.Is(err, splitengine.ErrInsufficientIncome),
			errors.Is(err, splitengine.ErrPercentageLimit),
			errors.Is(err, splitengine.ErrInvalidRule):

			c.JSON(http.StatusConflict, gin.H{
				"code":  "INVALID_ALLOCATION",
				"error": "Unable to execute the configured salary allocations",
			})

		default:

			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "Unable to execute salary allocation",
			})
		}

		return
	}

	execution := result.Execution

	if !execution.ID.Valid ||
		execution.UserID != userID ||
		execution.IncomeEventID != incomeID ||
		execution.TotalAmountKobo <= 0 ||
		execution.AllocatedAmountKobo < 0 ||
		execution.AllocatedAmountKobo > execution.TotalAmountKobo {

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Unable to retrieve execution result",
		})

		return
	}

	c.JSON(http.StatusOK, gin.H{
		"execution_id":          execution.ID,
		"income_event_id":       execution.IncomeEventID,
		"pay_cycle_id":          execution.PayCycleID,
		"trigger_type":          execution.TriggerType,
		"status":                execution.Status,
		"total_amount_kobo":     execution.TotalAmountKobo,
		"allocated_amount_kobo": execution.AllocatedAmountKobo,
		"remaining_amount_kobo": execution.TotalAmountKobo -
			execution.AllocatedAmountKobo,
		"currency":    "NGN",
		"environment": "sandbox",
		"replayed":    result.Replayed,
	})
}
