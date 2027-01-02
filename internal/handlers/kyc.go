package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/kyc"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxKYCBodySize = 8 * 1024 * 1024

type KYCHandler struct {
	service *kyc.Service
	queries *db.Queries
}

func NewKYCHandler(
	service *kyc.Service,
	queries *db.Queries,
) *KYCHandler {

	return &KYCHandler{
		service: service,
		queries: queries,
	}
}

func kycUserID(c *gin.Context) (pgtype.UUID, bool) {
	var id pgtype.UUID

	if err := id.Scan(c.GetString("user_id")); err != nil ||
		!id.Valid {

		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Authentication required",
		})

		return id, false
	}

	return id, true
}

func (h *KYCHandler) Verify(c *gin.Context) {
	userID, ok := kycUserID(c)

	if !ok {
		return
	}

	c.Request.Body = http.MaxBytesReader(
		c.Writer,
		c.Request.Body,
		maxKYCBodySize,
	)

	var input kyc.VerificationInput

	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&input); err != nil {
		var sizeErr *http.MaxBytesError

		if errors.As(err, &sizeErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{
				"error": "Request exceeds allowed size",
			})
			return
		}

		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid verification request",
		})
		return
	}

	if err := decoder.Decode(new(any)); err != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid JSON request",
		})
		return
	}

	if err := kyc.ValidateInput(input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Valid 11-digit NIN, BVN and Base64 image required",
		})
		return
	}

	ctx, cancel := context.WithTimeout(
		c.Request.Context(),
		100*time.Second,
	)
	defer cancel()

	result, err := h.service.Verify(ctx, userID, input)

	if err != nil {
		var dbErr *pgconn.PgError

		if errors.As(err, &dbErr) {
			log.Printf(
				"KYC database error: code=%s constraint=%s table=%s",
				dbErr.Code,
				dbErr.ConstraintName,
				dbErr.TableName,
			)
		} else {
			log.Printf("KYC verification error type: %T", err)
		}

		var pgErr *pgconn.PgError

		if errors.As(err, &pgErr) &&
			pgErr.Code == "23505" &&
			pgErr.ConstraintName == "idx_kyc_active_session" {

			c.JSON(http.StatusConflict, gin.H{
				"error": "A verification session is already active",
			})
			return
		}

		if errors.Is(err, kyc.ErrInvalidInput) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid verification input",
			})
			return
		}

		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "Unable to complete verification",
		})
		return
	}

	c.JSON(http.StatusCreated, result)
}

func (h *KYCHandler) Status(c *gin.Context) {
	userID, ok := kycUserID(c)

	if !ok {
		return
	}

	ctx := c.Request.Context()

	profile, err := h.queries.GetUserKYCStatus(
		ctx,
		userID,
	)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Unable to retrieve verification status",
		})
		return
	}

	session, err := h.queries.GetLatestKYCSession(
		ctx,
		db.GetLatestKYCSessionParams{
			UserID:      userID,
			Environment: kyc.Environment,
		},
	)

	eligibility, eligibilityErr := kyc.GetEligibility(
		ctx,
		h.queries,
		userID,
	)

	if eligibilityErr != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "Unable to determine financial eligibility",
		})
		return
	}

	response := gin.H{
		"sandbox_eligibility":       eligibility,
		"sandbox_kyc_tier":          eligibility.Tier,
		"kyc_status":                profile.KycStatus,
		"kyc_tier":                  profile.KycTier,
		"environment":               kyc.Environment,
		"sandbox_verified":          false,
		"live_disbursement_allowed": false,
	}

	if errors.Is(err, pgx.ErrNoRows) {
		response["sandbox_status"] = "pending"
		response["latest_session"] = nil

		c.JSON(http.StatusOK, response)
		return
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Unable to retrieve verification session",
		})
		return
	}

	response["sandbox_status"] = session.Status
	response["sandbox_verified"] = session.Status == "verified"
	response["latest_session"] = session

	c.JSON(http.StatusOK, response)
}

func (h *KYCHandler) ListSessions(c *gin.Context) {
	userID, ok := kycUserID(c)

	if !ok {
		return
	}

	sessions, err := h.queries.ListUserKYCSessions(
		c.Request.Context(),
		userID,
	)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Unable to retrieve verification history",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"sessions": sessions,
	})
}

func (h *KYCHandler) GetSession(c *gin.Context) {
	userID, ok := kycUserID(c)

	if !ok {
		return
	}

	var sessionID pgtype.UUID

	if err := sessionID.Scan(c.Param("id")); err != nil ||
		!sessionID.Valid {

		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid session ID",
		})
		return
	}

	ctx := c.Request.Context()

	session, err := h.queries.GetKYCSession(
		ctx,
		db.GetKYCSessionParams{
			ID:     sessionID,
			UserID: userID,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "Verification session not found",
		})
		return
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Unable to retrieve verification session",
		})
		return
	}

	checks, err := h.queries.ListKYCSessionVerifications(
		ctx,
		db.ListKYCSessionVerificationsParams{
			SessionID: sessionID,
			UserID:    userID,
		},
	)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Unable to retrieve verification results",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"session": session,
		"checks":  checks,
	})
}
