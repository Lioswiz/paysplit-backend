package handlers

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"

	"paysplit/internal/services/webhook"
)

const maxSquadWebhookBody = 1024 * 1024

type squadWebhookAcceptor interface {
	Accept(
		context.Context,
		[]byte,
		string,
	) (webhook.Result, error)
}

type SquadWebhookHandler struct {
	service squadWebhookAcceptor
	enabled bool
}

func NewSquadWebhookHandler(
	service squadWebhookAcceptor,
	enabled bool,
) *SquadWebhookHandler {

	return &SquadWebhookHandler{
		service: service,
		enabled: enabled,
	}
}

func (h *SquadWebhookHandler) Receive(
	c *gin.Context,
) {

	c.Header("Cache-Control", "no-store")

	if !h.enabled || h.service == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":  "SQUAD_WEBHOOK_DISABLED",
			"error": "Squad webhook processing is unavailable",
		})
		return
	}

	signatures := c.Request.Header.Values(
		"X-Squad-Signature",
	)

	if len(signatures) != 1 ||
		len(signatures[0]) != 128 {

		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Invalid webhook signature",
		})
		return
	}

	signature := signatures[0]

	if _, err := hex.DecodeString(signature); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Invalid webhook signature",
		})
		return
	}

	mediaType, _, err := mime.ParseMediaType(
		c.GetHeader("Content-Type"),
	)

	if err != nil || mediaType != "application/json" {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{
			"error": "Content-Type must be application/json",
		})
		return
	}

	encoding := c.GetHeader("Content-Encoding")

	if encoding != "" && encoding != "identity" {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{
			"error": "Unsupported content encoding",
		})
		return
	}

	if c.Request.Body == nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Webhook payload is required",
		})
		return
	}

	c.Request.Body = http.MaxBytesReader(
		c.Writer,
		c.Request.Body,
		maxSquadWebhookBody,
	)

	defer c.Request.Body.Close()

	payload, err := io.ReadAll(c.Request.Body)

	if err != nil {
		var sizeErr *http.MaxBytesError

		if errors.As(err, &sizeErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{
				"error": "Webhook payload exceeds size limit",
			})
			return
		}

		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Unable to read webhook payload",
		})
		return
	}

	if len(payload) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Webhook payload is required",
		})
		return
	}

	result, err := h.service.Accept(
		c.Request.Context(),
		payload,
		signature,
	)

	if err != nil {
		switch {
		case errors.Is(
			err,
			webhook.ErrAuthenticationFailed,
		):

			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "Webhook authentication failed",
			})

		case errors.Is(
			err,
			webhook.ErrInvalidEvent,
		):

			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid webhook event",
			})

		case errors.Is(
			err,
			webhook.ErrReferenceConflict,
		):

			c.JSON(http.StatusConflict, gin.H{
				"error": "Conflicting webhook reference",
			})

		default:

			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "Unable to persist webhook event",
			})
		}

		return
	}

	event := result.Event

	if !event.ID.Valid ||
		event.ID.Bytes == ([16]byte{}) ||
		!event.SignatureVerified ||
		event.Provider != "squad" ||
		event.EventType !=
			webhook.SquadVirtualAccountNotification ||
		event.EventReference == "" ||
		(!result.Replayed && event.Status != "pending") {

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Invalid persisted webhook record",
		})
		return
	}

	switch event.Status {
	case "pending", "processing", "processed", "failed", "ignored":
	default:
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Invalid webhook processing status",
		})
		return
	}

	// Acknowledge durable receipt, not financial completion.
	c.JSON(http.StatusOK, gin.H{
		"response_code":         200,
		"transaction_reference": event.EventReference,
		"response_description":  "Success",
	})
}
