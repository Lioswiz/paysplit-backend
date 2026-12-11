package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"paysplit/internal/services/splitrule"
)

type SplitRuleHandler struct {
	service *splitrule.Service
}

func NewSplitRuleHandler(
	service *splitrule.Service,
) *SplitRuleHandler {
	return &SplitRuleHandler{service: service}
}

func (h *SplitRuleHandler) Register(
	routes *gin.RouterGroup,
) {
	routes.POST("", h.Create)
	routes.POST("/preview", h.Preview)
	routes.GET("", h.List)
	routes.GET("/:id", h.Get)
	routes.PUT("/:id", h.Update)
	routes.DELETE("/:id", h.Deactivate)
}

func splitRuleError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	message := "split rule operation failed"

	switch {
	case errors.Is(err, splitrule.ErrInvalidRule):
		status = http.StatusBadRequest
		message = "invalid split rule"

	case errors.Is(err, splitrule.ErrInvalidDestination):
		status = http.StatusBadRequest
		message = "invalid split destination"

	case errors.Is(err, splitrule.ErrRuleNotFound):
		status = http.StatusNotFound
		message = "split rule not found"

	case errors.Is(err, splitrule.ErrPercentageLimit):
		status = http.StatusConflict
		message = "total active percentages exceed 100 percent"

	case errors.Is(err, splitrule.ErrInactiveUser):
		status = http.StatusForbidden
		message = "user account is not active"
	}

	c.JSON(status, gin.H{"error": message})
}

func (h *SplitRuleHandler) Create(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	var req splitrule.RuleRequest

	if !readBeneficiaryBody(c, &req) {
		return
	}

	if err := splitrule.ValidateRequest(req); err != nil {
		splitRuleError(c, err)
		return
	}

	result, err := h.service.Create(
		c.Request.Context(),
		userID,
		req,
	)

	if err != nil {
		splitRuleError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"split_rule": result,
	})
}

func (h *SplitRuleHandler) List(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	result, err := h.service.List(
		c.Request.Context(),
		userID,
	)

	if err != nil {
		splitRuleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"split_rules": result,
	})
}

func (h *SplitRuleHandler) Get(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	result, err := h.service.Get(
		c.Request.Context(),
		userID,
		c.Param("id"),
	)

	if err != nil {
		splitRuleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"split_rule": result,
	})
}

func (h *SplitRuleHandler) Update(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	var req splitrule.RuleRequest

	if !readBeneficiaryBody(c, &req) {
		return
	}

	if err := splitrule.ValidateRequest(req); err != nil {
		splitRuleError(c, err)
		return
	}

	result, err := h.service.Update(
		c.Request.Context(),
		userID,
		c.Param("id"),
		req,
	)

	if err != nil {
		splitRuleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"split_rule": result,
	})
}

func (h *SplitRuleHandler) Deactivate(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	result, err := h.service.Deactivate(
		c.Request.Context(),
		userID,
		c.Param("id"),
	)

	if err != nil {
		splitRuleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":    "split rule deactivated",
		"split_rule": result,
	})
}
