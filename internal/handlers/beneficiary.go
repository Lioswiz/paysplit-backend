package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/beneficiary"
)

type BeneficiaryHandler struct {
	service *beneficiary.Service
}

func NewBeneficiaryHandler(
	service *beneficiary.Service,
) *BeneficiaryHandler {
	return &BeneficiaryHandler{service: service}
}

func (h *BeneficiaryHandler) Register(
	routes *gin.RouterGroup,
) {
	routes.POST("", h.Create)
	routes.GET("", h.List)
	routes.GET("/:id", h.Get)
	routes.PATCH("/:id", h.Rename)
	routes.DELETE("/:id", h.Archive)
}

func readBeneficiaryBody(c *gin.Context, target any) bool {
	c.Request.Body = http.MaxBytesReader(
		c.Writer,
		c.Request.Body,
		4096,
	)

	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(target); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request body",
		})
		return false
	}

	if err := decoder.Decode(new(any)); err != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request body",
		})
		return false
	}

	return true
}

func beneficiaryResponse(b db.Beneficiary) gin.H {
	masked := "**********"

	if len(b.AccountNumber) == 10 {
		masked = "******" + b.AccountNumber[6:]
	}

	return gin.H{
		"id":                    b.ID,
		"user_id":               b.UserID,
		"name":                  b.Name,
		"bank_name":             b.BankName,
		"bank_code":             b.BankCode,
		"account_name":          b.AccountName,
		"account_number_masked": masked,
		"is_verified":           b.IsVerified,
		"status":                b.Status,
		"created_at":            b.CreatedAt,
		"updated_at":            b.UpdatedAt,
	}
}

func beneficiaryError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	message := "beneficiary operation failed"

	var pgErr *pgconn.PgError

	switch {
	case errors.Is(err, beneficiary.ErrInvalidBeneficiary):
		status = http.StatusBadRequest
		message = "invalid beneficiary details"

	case errors.Is(err, beneficiary.ErrBeneficiaryNotFound):
		status = http.StatusNotFound
		message = "beneficiary not found"

	case errors.Is(err, beneficiary.ErrBeneficiaryNotArchivable):
		status = http.StatusConflict
		message = "beneficiary cannot be archived"

	case errors.Is(err, beneficiary.ErrActiveSplitRules):
		status = http.StatusConflict
		message = "beneficiary has active split rules"

	case errors.Is(err, beneficiary.ErrOutstandingTransfers):
		status = http.StatusConflict
		message = "beneficiary has outstanding transfers"

	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		status = http.StatusConflict
		message = "beneficiary already exists"
	}

	c.JSON(status, gin.H{"error": message})
}

func (h *BeneficiaryHandler) Create(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	var req beneficiary.CreateRequest

	if !readBeneficiaryBody(c, &req) {
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.BankName = strings.TrimSpace(req.BankName)
	req.BankCode = strings.TrimSpace(req.BankCode)
	req.AccountName = strings.TrimSpace(req.AccountName)
	req.AccountNumber = strings.TrimSpace(req.AccountNumber)

	if err := beneficiary.ValidateRequest(req); err != nil {
		beneficiaryError(c, err)
		return
	}

	result, err := h.service.Create(
		c.Request.Context(),
		userID,
		req,
	)

	if err != nil {
		beneficiaryError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"beneficiary": beneficiaryResponse(result),
	})
}

func (h *BeneficiaryHandler) List(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	result, err := h.service.List(
		c.Request.Context(),
		userID,
	)

	if err != nil {
		beneficiaryError(c, err)
		return
	}

	items := make([]gin.H, 0, len(result))

	for _, b := range result {
		items = append(items, beneficiaryResponse(b))
	}

	c.JSON(http.StatusOK, gin.H{
		"beneficiaries": items,
	})
}

func (h *BeneficiaryHandler) Get(c *gin.Context) {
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
		beneficiaryError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"beneficiary": beneficiaryResponse(result),
	})
}

func (h *BeneficiaryHandler) Rename(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	var req struct {
		Name string `json:"name"`
	}

	if !readBeneficiaryBody(c, &req) {
		return
	}

	if err := beneficiary.ValidateName(req.Name); err != nil {
		beneficiaryError(c, err)
		return
	}

	result, err := h.service.Rename(
		c.Request.Context(),
		userID,
		c.Param("id"),
		req.Name,
	)

	if err != nil {
		beneficiaryError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"beneficiary": beneficiaryResponse(result),
	})
}

func (h *BeneficiaryHandler) Archive(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	result, err := h.service.Archive(
		c.Request.Context(),
		userID,
		c.Param("id"),
	)

	if err != nil {
		beneficiaryError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":     "beneficiary archived",
		"beneficiary": beneficiaryResponse(result),
	})
}
