package middleware

import (
	"net/http"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/kyc"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

func RequireVerifiedKYC(
	queries *db.Queries,
) gin.HandlerFunc {

	return func(c *gin.Context) {

		var userID pgtype.UUID

		if err := userID.Scan(
			c.GetString("user_id"),
		); err != nil || !userID.Valid {

			c.AbortWithStatusJSON(
				http.StatusUnauthorized,
				gin.H{
					"error": "Authentication required",
				},
			)

			return
		}

		eligibility, err := kyc.GetEligibility(
			c.Request.Context(),
			queries,
			userID,
		)

		if err != nil {
			c.AbortWithStatusJSON(
				http.StatusServiceUnavailable,
				gin.H{
					"error": "Unable to determine financial eligibility",
				},
			)

			return
		}

		if !eligibility.DisbursementAllowed {
			c.AbortWithStatusJSON(
				http.StatusForbidden,
				gin.H{
					"error":       "Complete KYC verification required",
					"code":        "KYC_REQUIRED",
					"eligibility": eligibility,
				},
			)

			return
		}

		c.Set("financial_eligibility", eligibility)

		c.Next()
	}
}
