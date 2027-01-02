package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"

	"paysplit/internal/services/wallet"
)

type WalletHandler struct {
	service *wallet.Service
}

func NewWalletHandler(
	service *wallet.Service,
) *WalletHandler {
	return &WalletHandler{service: service}
}

func (h *WalletHandler) Register(
	routes *gin.RouterGroup,
) {
	routes.POST("", h.Create)
	routes.GET("", h.List)
	routes.GET("/:id", h.Get)
	routes.PATCH("/:id", h.Rename)
	routes.DELETE("/:id", h.Archive)
	routes.GET("/:id/balance", h.Balance)
	routes.GET("/:id/transactions", h.Transactions)
}

type walletNameRequest struct {
	Name string `json:"name"`
}

func walletUserID(c *gin.Context) (string, bool) {
	value, exists := c.Get("user_id")

	userID, valid := value.(string)

	if !exists || !valid || userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "authentication required",
		})
		return "", false
	}

	return userID, true
}

func readWalletName(
	c *gin.Context,
) (walletNameRequest, bool) {
	var req walletNameRequest

	c.Request.Body = http.MaxBytesReader(
		c.Writer,
		c.Request.Body,
		4096,
	)

	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request body",
		})
		return req, false
	}

	if err := decoder.Decode(new(interface{})); err != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request body",
		})
		return req, false
	}

	if err := wallet.ValidateName(req.Name); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid wallet name",
		})
		return req, false
	}

	return req, true
}

func walletError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	message := "wallet operation failed"

	var pgErr *pgconn.PgError

	switch {
	case errors.Is(err, wallet.ErrInvalidWallet):
		status = http.StatusBadRequest
		message = "invalid wallet details"

	case errors.Is(err, wallet.ErrWalletNotFound):
		status = http.StatusNotFound
		message = "wallet not found"

	case errors.Is(err, wallet.ErrWalletNotEmpty):
		status = http.StatusConflict
		message = "wallet has outstanding funds"

	case errors.Is(err, wallet.ErrWalletHasActiveRules):
		status = http.StatusConflict
		message = "wallet has active split rules"

	case errors.Is(err, wallet.ErrWalletNotArchivable):
		status = http.StatusConflict
		message = "wallet cannot be archived"

	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		status = http.StatusConflict
		message = "wallet already exists"
	}

	c.JSON(status, gin.H{"error": message})
}

func (h *WalletHandler) Create(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	req, ok := readWalletName(c)
	if !ok {
		return
	}

	result, err := h.service.CreateSavings(
		c.Request.Context(),
		userID,
		req.Name,
	)
	if err != nil {
		walletError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"wallet": result,
	})
}

func (h *WalletHandler) List(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	result, err := h.service.List(
		c.Request.Context(), userID,
	)
	if err != nil {
		walletError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"wallets": result,
	})
}

func (h *WalletHandler) Get(c *gin.Context) {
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
		walletError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"wallet": result,
	})
}

func (h *WalletHandler) Rename(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	req, ok := readWalletName(c)
	if !ok {
		return
	}

	result, err := h.service.Rename(
		c.Request.Context(),
		userID,
		c.Param("id"),
		req.Name,
	)
	if err != nil {
		walletError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"wallet": result,
	})
}

func (h *WalletHandler) Archive(c *gin.Context) {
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
		walletError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "wallet archived",
		"wallet":  result,
	})
}

func (h *WalletHandler) Balance(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	result, err := h.service.Balance(
		c.Request.Context(),
		userID,
		c.Param("id"),
	)
	if err != nil {
		walletError(c, err)
		return
	}

	c.JSON(http.StatusOK, result)
}

func (h *WalletHandler) Transactions(c *gin.Context) {
	userID, ok := walletUserID(c)
	if !ok {
		return
	}

	result, err := h.service.Transactions(
		c.Request.Context(),
		userID,
		c.Param("id"),
	)
	if err != nil {
		walletError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"transactions": result,
	})
}
