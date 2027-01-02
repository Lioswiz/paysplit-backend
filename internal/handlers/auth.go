package handlers

import (
	"errors"
	"net/http"
	"strings"

	"paysplit/internal/integrations/supabase"
	"paysplit/internal/services/auth"

	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	service *auth.Service
}

func NewAuthHandler(service *auth.Service) *AuthHandler {
	return &AuthHandler{
		service: service,
	}
}

type RegisterRequest struct {
	Email    string `json:"email" binding:"required,email,max=254"`
	Password string `json:"password" binding:"required,min=8,max=72"`
}

type LoginRequest struct {
	Email    string `json:"email" binding:"required,email,max=254"`
	Password string `json:"password" binding:"required,max=72"`
}

func (h *AuthHandler) Register(c *gin.Context) {
	var req RegisterRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "A valid email and password of at least 8 characters are required",
		})
		return
	}

	result, err := h.service.Register(
		c.Request.Context(),
		strings.TrimSpace(req.Email),
		req.Password,
	)

	if err != nil {
		handleAuthError(c, err)
		return
	}

	c.Header("Cache-Control", "no-store")

	c.Data(
		http.StatusCreated,
		"application/json",
		result,
	)
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req LoginRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Valid email and password are required",
		})
		return
	}

	result, err := h.service.Login(
		c.Request.Context(),
		strings.TrimSpace(req.Email),
		req.Password,
	)

	if err != nil {
		handleAuthError(c, err)
		return
	}

	c.Header("Cache-Control", "no-store")

	c.Data(
		http.StatusOK,
		"application/json",
		result,
	)
}

func handleAuthError(c *gin.Context, err error) {
	var apiErr *supabase.APIError

	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case 400, 401, 403, 422:
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Authentication request rejected",
			})
		case 429:
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error": "Too many requests",
			})
		default:
			c.JSON(http.StatusBadGateway, gin.H{
				"error": "Authentication provider error",
			})
		}
		return
	}

	c.JSON(http.StatusServiceUnavailable, gin.H{
		"error": "Authentication service unavailable",
	})
}
