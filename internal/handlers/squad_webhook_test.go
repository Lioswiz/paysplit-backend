package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/webhook"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

type squadWebhookAcceptFunc func(
	context.Context,
	[]byte,
	string,
) (webhook.Result, error)

func (f squadWebhookAcceptFunc) Accept(
	ctx context.Context,
	payload []byte,
	signature string,
) (webhook.Result, error) {

	return f(ctx, payload, signature)
}

func TestSquadWebhookHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)

	signature := strings.Repeat("a", 128)

	const payload = `{"transaction_reference":"REF-TEST-001"}`

	validEvent := db.WebhookEvent{
		ID: pgtype.UUID{
			Bytes: [16]byte{1},
			Valid: true,
		},
		Provider:          "squad",
		EventType:         webhook.SquadVirtualAccountNotification,
		EventReference:    "REF-TEST-001",
		SignatureVerified: true,
		Status:            "pending",
	}

	tests := []struct {
		name          string
		disabled      bool
		changeRequest func(*http.Request)
		body          string
		emptyBody     bool
		serviceErr    error
		changeEvent   func(*db.WebhookEvent)
		replayed      bool
		status        int
		wantCalls     int
	}{
		{
			name:     "endpoint disabled",
			disabled: true,
			status:   http.StatusServiceUnavailable,
		},
		{
			name: "missing signature",
			changeRequest: func(r *http.Request) {
				r.Header.Del("X-Squad-Signature")
			},
			status: http.StatusUnauthorized,
		},
		{
			name: "duplicate signature headers",
			changeRequest: func(r *http.Request) {
				r.Header.Add(
					"X-Squad-Signature",
					signature,
				)
			},
			status: http.StatusUnauthorized,
		},
		{
			name: "invalid signature length",
			changeRequest: func(r *http.Request) {
				r.Header.Set("X-Squad-Signature", "abc")
			},
			status: http.StatusUnauthorized,
		},
		{
			name: "non hexadecimal signature",
			changeRequest: func(r *http.Request) {
				r.Header.Set(
					"X-Squad-Signature",
					strings.Repeat("z", 128),
				)
			},
			status: http.StatusUnauthorized,
		},
		{
			name: "unsupported content type",
			changeRequest: func(r *http.Request) {
				r.Header.Set("Content-Type", "text/plain")
			},
			status: http.StatusUnsupportedMediaType,
		},
		{
			name: "unsupported content encoding",
			changeRequest: func(r *http.Request) {
				r.Header.Set("Content-Encoding", "gzip")
			},
			status: http.StatusUnsupportedMediaType,
		},
		{
			name:      "empty payload",
			emptyBody: true,
			status:    http.StatusBadRequest,
		},
		{
			name: "oversized payload",
			body: strings.Repeat(
				"a",
				maxSquadWebhookBody+1,
			),
			status: http.StatusRequestEntityTooLarge,
		},
		{
			name:       "authentication failure",
			serviceErr: webhook.ErrAuthenticationFailed,
			status:     http.StatusUnauthorized,
			wantCalls:  1,
		},
		{
			name:       "invalid webhook event",
			serviceErr: webhook.ErrInvalidEvent,
			status:     http.StatusBadRequest,
			wantCalls:  1,
		},
		{
			name:       "conflicting event reference",
			serviceErr: webhook.ErrReferenceConflict,
			status:     http.StatusConflict,
			wantCalls:  1,
		},
		{
			name: "database persistence failure",
			serviceErr: errors.New(
				"synthetic confidential database error",
			),
			status:    http.StatusInternalServerError,
			wantCalls: 1,
		},
		{
			name:      "authenticated event accepted",
			status:    http.StatusOK,
			wantCalls: 1,
		},
		{
			name:     "identical processed replay",
			replayed: true,
			changeEvent: func(e *db.WebhookEvent) {
				e.Status = "processed"
			},
			status:    http.StatusOK,
			wantCalls: 1,
		},
		{
			name: "reject unverified stored record",
			changeEvent: func(e *db.WebhookEvent) {
				e.SignatureVerified = false
			},
			status:    http.StatusInternalServerError,
			wantCalls: 1,
		},
		{
			name: "reject incorrect provider",
			changeEvent: func(e *db.WebhookEvent) {
				e.Provider = "another-provider"
			},
			status:    http.StatusInternalServerError,
			wantCalls: 1,
		},
		{
			name: "reject premature processed state",
			changeEvent: func(e *db.WebhookEvent) {
				e.Status = "processed"
			},
			status:    http.StatusInternalServerError,
			wantCalls: 1,
		},
		{
			name:     "reject invalid processing status",
			replayed: true,
			changeEvent: func(e *db.WebhookEvent) {
				e.Status = "unknown"
			},
			status:    http.StatusInternalServerError,
			wantCalls: 1,
		},
		{
			name: "reject invalid record identifier",
			changeEvent: func(e *db.WebhookEvent) {
				e.ID.Valid = false
			},
			status:    http.StatusInternalServerError,
			wantCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0

			body := payload

			if tt.body != "" {
				body = tt.body
			}

			if tt.emptyBody {
				body = ""
			}

			service := squadWebhookAcceptFunc(
				func(
					ctx context.Context,
					received []byte,
					receivedSignature string,
				) (webhook.Result, error) {

					calls++

					if string(received) != body ||
						receivedSignature != signature {

						t.Fatal(
							"Original request modified",
						)
					}

					if tt.serviceErr != nil {
						return webhook.Result{},
							tt.serviceErr
					}

					event := validEvent

					if tt.changeEvent != nil {
						tt.changeEvent(&event)
					}

					return webhook.Result{
						Event:    event,
						Replayed: tt.replayed,
					}, nil
				},
			)

			handler := NewSquadWebhookHandler(
				service,
				!tt.disabled,
			)

			router := gin.New()

			router.POST(
				"/api/v1/webhooks/squad",
				handler.Receive,
			)

			req := httptest.NewRequest(
				http.MethodPost,
				"/api/v1/webhooks/squad",
				strings.NewReader(body),
			)

			req.Header.Set(
				"Content-Type",
				"application/json",
			)

			req.Header.Set(
				"X-Squad-Signature",
				signature,
			)

			if tt.changeRequest != nil {
				tt.changeRequest(req)
			}

			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, req)

			if recorder.Code != tt.status {
				t.Fatalf(
					"Expected %d, got %d: %s",
					tt.status,
					recorder.Code,
					recorder.Body.String(),
				)
			}

			if calls != tt.wantCalls {
				t.Fatalf(
					"Expected %d service calls, got %d",
					tt.wantCalls,
					calls,
				)
			}

			if recorder.Header().Get(
				"Cache-Control",
			) != "no-store" {

				t.Fatal("Missing cache protection")
			}

			if strings.Contains(
				recorder.Body.String(),
				"synthetic confidential database error",
			) {

				t.Fatal("Internal error details exposed")
			}

			if tt.status == http.StatusOK {
				var response struct {
					Code        int    `json:"response_code"`
					Reference   string `json:"transaction_reference"`
					Description string `json:"response_description"`
				}

				if err := json.Unmarshal(
					recorder.Body.Bytes(),
					&response,
				); err != nil {
					t.Fatal(err)
				}

				if response.Code != 200 ||
					response.Reference != "REF-TEST-001" ||
					response.Description != "Success" {

					t.Fatal("Incorrect acknowledgment")
				}
			}
		})
	}
}
