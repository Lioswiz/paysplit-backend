package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/beneficiary"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

type beneficiaryVerificationService interface {
	Verify(
		context.Context,
		string,
		string,
		string,
	) (beneficiary.VerificationResult, error)

	History(
		context.Context,
		string,
		string,
	) ([]db.BeneficiaryVerification, error)
}

var _ beneficiaryVerificationService = (*beneficiary.VerificationService)(nil)

type verificationRateEntry struct {
	count   int
	expires time.Time
}

type verificationRateLimiter struct {
	mu          sync.Mutex
	entries     map[string]verificationRateEntry
	nextCleanup time.Time
}

func newVerificationRateLimiter() *verificationRateLimiter {
	return &verificationRateLimiter{
		entries: make(map[string]verificationRateEntry),
	}
}

func (l *verificationRateLimiter) allow(
	userID string,
	now time.Time,
) (bool, int) {

	l.mu.Lock()
	defer l.mu.Unlock()

	if !now.Before(l.nextCleanup) {

		for key, entry := range l.entries {
			if !now.Before(entry.expires) {
				delete(l.entries, key)
			}
		}

		l.nextCleanup = now.Add(time.Minute)
	}

	entry, exists := l.entries[userID]

	if !exists || !now.Before(entry.expires) {

		if !exists && len(l.entries) >= 10000 {
			return false, 60
		}

		l.entries[userID] = verificationRateEntry{
			count:   1,
			expires: now.Add(time.Minute),
		}

		return true, 0
	}

	if entry.count >= 5 {

		remaining := entry.expires.Sub(now)

		seconds := int(
			(remaining + time.Second - 1) / time.Second,
		)

		if seconds < 1 {
			seconds = 1
		}

		return false, seconds
	}

	entry.count++
	l.entries[userID] = entry

	return true, 0
}

type BeneficiaryVerificationHandler struct {
	service beneficiaryVerificationService
	enabled bool
	limiter *verificationRateLimiter
}

func NewBeneficiaryVerificationHandler(
	service beneficiaryVerificationService,
	enabled bool,
) *BeneficiaryVerificationHandler {

	return &BeneficiaryVerificationHandler{
		service: service,
		enabled: enabled,
		limiter: newVerificationRateLimiter(),
	}
}

func (h *BeneficiaryVerificationHandler) Register(
	routes *gin.RouterGroup,
) {
	routes.POST("/:id/verify", h.Verify)
	routes.GET("/:id/verifications", h.History)
}

func validVerificationUUID(value string) bool {

	if len(value) != 36 {
		return false
	}

	if value[8] != '-' ||
		value[13] != '-' ||
		value[18] != '-' ||
		value[23] != '-' {
		return false
	}

	var id pgtype.UUID

	if err := id.Scan(value); err != nil {
		return false
	}

	return id.Valid && id.Bytes != ([16]byte{})
}

func beneficiaryVerificationResponse(
	record db.BeneficiaryVerification,
) gin.H {

	return gin.H{
		"id":             record.ID,
		"beneficiary_id": record.BeneficiaryID,
		"status":         record.Status,
		"name_matched":   record.NameMatched,
		"verified_at":    record.VerifiedAt,
		"created_at":     record.CreatedAt,
		"updated_at":     record.UpdatedAt,
	}
}

func beneficiaryVerificationError(
	c *gin.Context,
	err error,
) {

	status := http.StatusInternalServerError
	message := "beneficiary verification failed"

	switch {

	case errors.Is(err, beneficiary.ErrInvalidBeneficiary):
		status = http.StatusBadRequest
		message = "invalid beneficiary details"

	case errors.Is(err, beneficiary.ErrBeneficiaryNotFound):
		status = http.StatusNotFound
		message = "beneficiary not found"

	case errors.Is(err, beneficiary.ErrVerificationInProgress):
		status = http.StatusConflict
		message = "beneficiary verification in progress"

	case errors.Is(err, beneficiary.ErrVerificationConflict):
		status = http.StatusConflict
		message = "verification request conflict"

	case errors.Is(err, beneficiary.ErrVerificationNotAllowed):
		status = http.StatusUnprocessableEntity
		message = "beneficiary cannot be verified"

	case errors.Is(err, beneficiary.ErrVerificationUnavailable):
		status = http.StatusServiceUnavailable
		message = "verification service unavailable"

	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusGatewayTimeout
		message = "verification request timed out"

	case errors.Is(err, context.Canceled):
		status = http.StatusRequestTimeout
		message = "verification request cancelled"
	}

	c.JSON(status, gin.H{
		"error": message,
	})
}

func (h *BeneficiaryVerificationHandler) Verify(
	c *gin.Context,
) {

	c.Header("Cache-Control", "no-store")

	userID, ok := walletUserID(c)

	if !ok {
		return
	}

	if !validVerificationUUID(userID) {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "authentication required",
		})
		return
	}

	if !h.enabled || h.service == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "beneficiary verification unavailable",
		})
		return
	}

	beneficiaryID := c.Param("id")

	if !validVerificationUUID(beneficiaryID) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid beneficiary identifier",
		})
		return
	}

	keys := c.Request.Header.Values("Idempotency-Key")

	if len(keys) != 1 ||
		!validVerificationUUID(keys[0]) {

		c.JSON(http.StatusBadRequest, gin.H{
			"error": "a valid Idempotency-Key UUID is required",
		})
		return
	}

	// Account details must come from the stored beneficiary.
	if c.Request.ContentLength != 0 ||
		len(c.Request.TransferEncoding) != 0 {

		c.JSON(http.StatusBadRequest, gin.H{
			"error": "request body is not permitted",
		})
		return
	}

	allowed, retryAfter := h.limiter.allow(
		userID,
		time.Now(),
	)

	if !allowed {

		c.Header(
			"Retry-After",
			strconv.Itoa(retryAfter),
		)

		c.JSON(http.StatusTooManyRequests, gin.H{
			"error": "too many verification requests",
		})
		return
	}

	result, err := h.service.Verify(
		c.Request.Context(),
		userID,
		beneficiaryID,
		keys[0],
	)

	if err != nil {
		beneficiaryVerificationError(c, err)
		return
	}

	record := result.Verification

	response := gin.H{
		"verification": beneficiaryVerificationResponse(record),
		"replayed":     result.Replayed,
	}

	switch record.Status {

	case "verified":

		if !record.NameMatched.Valid ||
			!record.NameMatched.Bool ||
			!record.VerifiedAt.Valid ||
			record.FailureReason.Valid {

			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "invalid verification result",
			})
			return
		}

		response["message"] = "bank account verification successful"

		c.JSON(http.StatusOK, response)

	case "mismatch":

		response["error"] = "bank account name mismatch"

		c.JSON(http.StatusUnprocessableEntity, response)

	case "failed":

		switch record.FailureReason.String {

		case "invalid_bank_details", "account_mismatch":

			response["error"] = "bank account verification failed"

			c.JSON(http.StatusUnprocessableEntity, response)

		case "request_timeout":

			response["error"] = "bank verification timed out"

			c.JSON(http.StatusGatewayTimeout, response)

		case "verification_expired":

			response["error"] = "verification request expired"

			c.JSON(http.StatusConflict, response)

		default:

			response["error"] = "bank verification unavailable"

			c.JSON(http.StatusServiceUnavailable, response)
		}

	default:

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "unexpected verification result",
		})
	}
}

func (h *BeneficiaryVerificationHandler) History(
	c *gin.Context,
) {

	c.Header("Cache-Control", "no-store")

	userID, ok := walletUserID(c)

	if !ok {
		return
	}

	if !validVerificationUUID(userID) {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "authentication required",
		})
		return
	}

	if !h.enabled || h.service == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "beneficiary verification unavailable",
		})
		return
	}

	beneficiaryID := c.Param("id")

	if !validVerificationUUID(beneficiaryID) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid beneficiary identifier",
		})
		return
	}

	records, err := h.service.History(
		c.Request.Context(),
		userID,
		beneficiaryID,
	)

	if err != nil {
		beneficiaryVerificationError(c, err)
		return
	}

	items := make([]gin.H, 0, len(records))

	for _, record := range records {
		items = append(
			items,
			beneficiaryVerificationResponse(record),
		)
	}

	c.JSON(http.StatusOK, gin.H{
		"verifications": items,
		"count":         len(items),
	})
}
