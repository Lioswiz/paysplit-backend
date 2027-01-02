package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	db "paysplit/internal/database/sqlc"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

type ProfileHandler struct {
	queries *db.Queries
}

func NewProfileHandler(queries *db.Queries) *ProfileHandler {
	return &ProfileHandler{queries: queries}
}

type UpdateProfileRequest struct {
	FirstName   *string `json:"first_name"`
	LastName    *string `json:"last_name"`
	PhoneNumber *string `json:"phone_number"`
}

func (h *ProfileHandler) UpdateProfile(c *gin.Context) {
	var req UpdateProfileRequest

	c.Request.Body = http.MaxBytesReader(
		c.Writer, c.Request.Body, 4096,
	)

	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid profile data",
		})
		return
	}

	if decoder.Decode(new(any)) != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request body",
		})
		return
	}

	if req.FirstName == nil &&
		req.LastName == nil &&
		req.PhoneNumber == nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Provide at least one profile field",
		})
		return
	}

	value, exists := c.Get("user_profile")
	profile, ok := value.(db.User)

	if !exists || !ok {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "User profile unavailable",
		})
		return
	}

	params := db.UpdateUserProfileParams{
		ID:          profile.ID,
		FirstName:   profile.FirstName,
		LastName:    profile.LastName,
		PhoneNumber: profile.PhoneNumber,
	}

	if req.FirstName != nil {
		name := strings.TrimSpace(*req.FirstName)

		if name == "" || len([]rune(name)) > 100 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid first name",
			})
			return
		}

		params.FirstName = pgtype.Text{
			String: name,
			Valid:  true,
		}
	}

	if req.LastName != nil {
		name := strings.TrimSpace(*req.LastName)

		if name == "" || len([]rune(name)) > 100 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid last name",
			})
			return
		}

		params.LastName = pgtype.Text{
			String: name,
			Valid:  true,
		}
	}

	if req.PhoneNumber != nil {
		phone := strings.TrimSpace(*req.PhoneNumber)

		if !validPhoneNumber(phone) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Use international phone format",
			})
			return
		}

		params.PhoneNumber = pgtype.Text{
			String: phone,
			Valid:  true,
		}
	}

	updated, err := h.queries.UpdateUserProfile(
		c.Request.Context(),
		params,
	)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Unable to update profile",
		})
		return
	}

	c.Set("user_profile", updated)

	GetCurrentUser(c)
}

func validPhoneNumber(phone string) bool {
	if len(phone) < 8 || len(phone) > 16 {
		return false
	}

	if phone[0] != '+' {
		return false
	}

	if phone[1] < '1' || phone[1] > '9' {
		return false
	}

	for _, digit := range phone[1:] {
		if digit < '0' || digit > '9' {
			return false
		}
	}

	return true
}
