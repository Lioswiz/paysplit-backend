package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required,max=4096"`
}

func (h *AuthHandler) Refresh(c *gin.Context) {
	c.Header("Cache-Control", "no-store")

	c.Request.Body = http.MaxBytesReader(
		c.Writer, c.Request.Body, 8192,
	)

	var req RefreshRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Valid refresh token required",
		})
		return
	}

	result, err := h.service.RefreshToken(
		c.Request.Context(),
		req.RefreshToken,
	)

	if err != nil {
		handleAuthError(c, err)
		return
	}

	c.Data(
		http.StatusOK,
		"application/json",
		result,
	)
}

func (h *AuthHandler) Logout(c *gin.Context) {
	c.Header("Cache-Control", "no-store")

	header := c.GetHeader("Authorization")
	parts := strings.Fields(header)

	if len(parts) != 2 ||
		!strings.EqualFold(parts[0], "Bearer") {

		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Valid Bearer token required",
		})
		return
	}

	err := h.service.Logout(
		c.Request.Context(),
		parts[1],
	)

	if err != nil {
		handleAuthError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Logged out successfully",
	})
}
