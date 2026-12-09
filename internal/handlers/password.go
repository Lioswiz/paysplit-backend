package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type ForgotPasswordRequest struct {
	Email string `json:"email" binding:"required,email,max=254"`
}

type ResetPasswordRequest struct {
	Email    string `json:"email" binding:"required,email,max=254"`
	Code     string `json:"code" binding:"required,numeric,min=6,max=10"`
	Password string `json:"password" binding:"required,min=8,max=72"`
}

func (h *AuthHandler) ForgotPassword(c *gin.Context) {
	c.Header("Cache-Control", "no-store")

	c.Request.Body = http.MaxBytesReader(
		c.Writer, c.Request.Body, 4096,
	)

	var req ForgotPasswordRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Valid email address required",
		})
		return
	}

	err := h.service.ForgotPassword(
		c.Request.Context(),
		strings.TrimSpace(req.Email),
	)

	if err != nil {
		handleAuthError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "If the account exists, a recovery code will be sent",
	})
}

func (h *AuthHandler) ResetPassword(c *gin.Context) {
	c.Header("Cache-Control", "no-store")

	c.Request.Body = http.MaxBytesReader(
		c.Writer, c.Request.Body, 4096,
	)

	var req ResetPasswordRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Valid email, recovery code and password required",
		})
		return
	}

	err := h.service.ResetPassword(
		c.Request.Context(),
		strings.TrimSpace(req.Email),
		req.Code,
		req.Password,
	)

	if err != nil {
		handleAuthError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Password reset successfully",
	})
}
