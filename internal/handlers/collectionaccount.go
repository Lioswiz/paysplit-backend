package handlers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/collectionaccount"

	"github.com/gin-gonic/gin"
)

type collectionAccountService interface {
	Get(context.Context, string) (db.CollectionAccount, error)
	Request(context.Context, string) (db.CollectionAccount, error)
}

type CollectionAccountHandler struct {
	service collectionAccountService
}

func NewCollectionAccountHandler(
	service collectionAccountService,
) *CollectionAccountHandler {
	return &CollectionAccountHandler{service: service}
}

func (h *CollectionAccountHandler) Register(
	routes *gin.RouterGroup,
) {
	routes.GET("", h.Get)
	routes.POST("", h.Request)
}

func (h *CollectionAccountHandler) Get(c *gin.Context) {
	c.Header("Cache-Control", "no-store")

	userID := c.GetString("user_id")
	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Authentication required",
		})
		return
	}

	account, err := h.service.Get(
		c.Request.Context(),
		userID,
	)

	if err != nil {
		writeCollectionAccountError(c, err)
		return
	}

	c.JSON(http.StatusOK, collectionAccountResponse(account))
}

func (h *CollectionAccountHandler) Request(c *gin.Context) {
	c.Header("Cache-Control", "no-store")

	userID := c.GetString("user_id")
	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Authentication required",
		})
		return
	}

	if c.Request.Body != nil {
		body, err := io.ReadAll(
			http.MaxBytesReader(c.Writer, c.Request.Body, 4096),
		)

		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid request body",
			})
			return
		}

		value := strings.TrimSpace(string(body))

		if value != "" && value != "{}" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Collection account requests accept no account details",
			})
			return
		}
	}

	account, err := h.service.Request(
		c.Request.Context(),
		userID,
	)

	if err != nil {
		writeCollectionAccountError(c, err)
		return
	}

	c.JSON(http.StatusOK, collectionAccountResponse(account))
}

func collectionAccountResponse(
	account db.CollectionAccount,
) gin.H {
	response := gin.H{
		"id":           account.ID,
		"provider":     account.Provider,
		"currency":     account.Currency,
		"status":       account.Status,
		"environment":  account.Environment,
		"created_at":   account.CreatedAt,
		"updated_at":   account.UpdatedAt,
		"sandbox_only": true,
	}

	if account.Status == "active" {
		response["bank_name"] = account.BankName
		response["bank_code"] = account.BankCode
		response["account_name"] = account.AccountName
		response["account_number"] = account.AccountNumber
	}

	return response
}

func writeCollectionAccountError(
	c *gin.Context,
	err error,
) {
	switch {
	case errors.Is(err, collectionaccount.ErrInvalidUser):
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Authentication required",
		})

	case errors.Is(err, collectionaccount.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{
			"error": "Collection account not found",
			"code":  "COLLECTION_ACCOUNT_NOT_FOUND",
		})

	case errors.Is(err, collectionaccount.ErrKYCRequired):
		c.JSON(http.StatusForbidden, gin.H{
			"error": "Complete KYC verification required",
			"code":  "KYC_REQUIRED",
		})

	case errors.Is(err, collectionaccount.ErrProviderUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "Collection account provisioning is currently unavailable",
			"code":  "PROVIDER_UNAVAILABLE",
		})

	case errors.Is(err, collectionaccount.ErrAccountInactive):
		c.JSON(http.StatusConflict, gin.H{
			"error": "Collection account is inactive or failed",
			"code":  "ACCOUNT_INACTIVE",
		})

	default:
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Unable to process collection account request",
		})
	}
}
