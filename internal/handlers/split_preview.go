package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"paysplit/internal/services/splitengine"
	"paysplit/internal/services/splitrule"
)

func (h *SplitRuleHandler) Preview(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	var req struct {
		IncomeKobo int64 `json:"income_kobo"`
	}

	if !readBeneficiaryBody(c, &req) {
		return
	}

	if req.IncomeKobo <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "income_kobo must be greater than zero",
		})
		return
	}

	plan, err := h.service.Preview(
		c.Request.Context(),
		userID,
		req.IncomeKobo,
	)

	if err != nil {
		switch {
		case errors.Is(err, splitengine.ErrInvalidIncome),
			errors.Is(err, splitrule.ErrInvalidRule):

			c.JSON(http.StatusBadRequest, gin.H{
				"error": "invalid preview request",
			})

		case errors.Is(err, splitengine.ErrInsufficientIncome):
			c.JSON(http.StatusConflict, gin.H{
				"error": "allocations exceed available income",
			})

		case errors.Is(err, splitengine.ErrPercentageLimit):
			c.JSON(http.StatusConflict, gin.H{
				"error": "total percentages exceed 100 percent",
			})

		case errors.Is(err, splitengine.ErrInvalidRule):
			c.JSON(http.StatusConflict, gin.H{
				"error": "invalid active split rule configuration",
			})

		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "unable to calculate salary preview",
			})
		}

		return
	}

	c.JSON(http.StatusOK, gin.H{
		"currency":             "NGN",
		"preview_only":         true,
		"execution_authorized": false,
		"plan":                 plan,
	})
}
