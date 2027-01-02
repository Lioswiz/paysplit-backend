package handlers

import (
	"net/http"

	db "paysplit/internal/database/sqlc"

	"github.com/gin-gonic/gin"
)

func GetCurrentUser(c *gin.Context) {

	value, exists := c.Get("user_profile")

	if !exists {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "User profile unavailable",
		})
		return
	}

	profile, ok := value.(db.User)

	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Invalid user profile",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Profile retrieved successfully",
		"user": gin.H{
			"id":             c.GetString("user_id"),
			"email":          c.GetString("user_email"),
			"first_name":     profile.FirstName,
			"last_name":      profile.LastName,
			"phone_number":   profile.PhoneNumber,
			"kyc_status":     profile.KycStatus,
			"kyc_tier":       profile.KycTier,
			"account_status": profile.AccountStatus,
			"created_at":     profile.CreatedAt,
		},
	})
}
