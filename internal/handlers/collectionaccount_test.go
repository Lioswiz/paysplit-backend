package handlers

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/collectionaccount"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

type collectionAccountMock struct {
	account db.CollectionAccount
	err     error
	calls   int
	userID  string
}

func (m *collectionAccountMock) Get(
	ctx context.Context,
	userID string,
) (db.CollectionAccount, error) {
	m.calls++
	m.userID = userID
	return m.account, m.err
}

func (m *collectionAccountMock) Request(
	ctx context.Context,
	userID string,
) (db.CollectionAccount, error) {
	m.calls++
	m.userID = userID
	return m.account, m.err
}

func TestCollectionAccountHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)

	active := db.CollectionAccount{
		Provider:    "test-provider",
		Currency:    "NGN",
		Environment: "sandbox",
		Status:      "active",
		AccountNumber: pgtype.Text{
			String: "1234567890",
			Valid:  true,
		},
		ProviderReference: pgtype.Text{
			String: "INTERNAL-REFERENCE",
			Valid:  true,
		},
	}

	pending := active
	pending.Status = "pending"

	tests := []struct {
		name           string
		method         string
		authenticated  bool
		body           string
		account        db.CollectionAccount
		serviceErr     error
		expectedStatus int
		expectedCalls  int
		expectedText   string
		forbiddenText  string
	}{
		{
			name:           "unauthenticated GET",
			method:         "GET",
			expectedStatus: 401,
		},
		{
			name:           "unauthenticated POST",
			method:         "POST",
			expectedStatus: 401,
		},
		{
			name:           "get active account",
			method:         "GET",
			authenticated:  true,
			account:        active,
			expectedStatus: 200,
			expectedCalls:  1,
			expectedText:   "1234567890",
			forbiddenText:  "INTERNAL-REFERENCE",
		},
		{
			name:           "hide pending account bank details",
			method:         "GET",
			authenticated:  true,
			account:        pending,
			expectedStatus: 200,
			expectedCalls:  1,
			forbiddenText:  "1234567890",
		},
		{
			name:           "missing collection account",
			method:         "GET",
			authenticated:  true,
			serviceErr:     collectionaccount.ErrNotFound,
			expectedStatus: 404,
			expectedCalls:  1,
		},
		{
			name:           "KYC required",
			method:         "POST",
			authenticated:  true,
			serviceErr:     collectionaccount.ErrKYCRequired,
			expectedStatus: 403,
			expectedCalls:  1,
			expectedText:   "KYC_REQUIRED",
		},
		{
			name:           "provider unavailable",
			method:         "POST",
			authenticated:  true,
			serviceErr:     collectionaccount.ErrProviderUnavailable,
			expectedStatus: 503,
			expectedCalls:  1,
			expectedText:   "PROVIDER_UNAVAILABLE",
		},
		{
			name:           "reuse existing account",
			method:         "POST",
			authenticated:  true,
			body:           "{}",
			account:        active,
			expectedStatus: 200,
			expectedCalls:  1,
		},
		{
			name:           "reject supplied account number",
			method:         "POST",
			authenticated:  true,
			body:           `{"account_number":"1234567890"}`,
			expectedStatus: 400,
		},
		{
			name:           "reject supplied user ID",
			method:         "POST",
			authenticated:  true,
			body:           `{"user_id":"another-user"}`,
			expectedStatus: 400,
		},
		{
			name:           "reject supplied status",
			method:         "POST",
			authenticated:  true,
			body:           `{"status":"active"}`,
			expectedStatus: 400,
		},
		{
			name:           "inactive account conflict",
			method:         "POST",
			authenticated:  true,
			serviceErr:     collectionaccount.ErrAccountInactive,
			expectedStatus: 409,
			expectedCalls:  1,
		},
		{
			name:           "hide internal error",
			method:         "GET",
			authenticated:  true,
			serviceErr:     errors.New("internal-database-details"),
			expectedStatus: 500,
			expectedCalls:  1,
			forbiddenText:  "internal-database-details",
		},
		{
			name:           "reject oversized body",
			method:         "POST",
			authenticated:  true,
			body:           strings.Repeat("a", 4097),
			expectedStatus: 400,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &collectionAccountMock{
				account: tt.account,
				err:     tt.serviceErr,
			}

			handler := NewCollectionAccountHandler(mock)
			router := gin.New()

			group := router.Group("/collection-accounts")

			if tt.authenticated {
				group.Use(func(c *gin.Context) {
					c.Set("user_id", "authenticated-user")
					c.Next()
				})
			}

			handler.Register(group)

			request := httptest.NewRequest(
				tt.method,
				"/collection-accounts",
				strings.NewReader(tt.body),
			)

			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)

			if recorder.Code != tt.expectedStatus {
				t.Fatalf(
					"expected status %d, got %d: %s",
					tt.expectedStatus,
					recorder.Code,
					recorder.Body.String(),
				)
			}

			if mock.calls != tt.expectedCalls {
				t.Fatalf(
					"expected %d service calls, got %d",
					tt.expectedCalls,
					mock.calls,
				)
			}

			if mock.calls > 0 &&
				mock.userID != "authenticated-user" {
				t.Fatal("authenticated user ID was not forwarded")
			}

			if tt.expectedText != "" &&
				!strings.Contains(
					recorder.Body.String(),
					tt.expectedText,
				) {
				t.Fatal("expected response text missing")
			}

			if tt.forbiddenText != "" &&
				strings.Contains(
					recorder.Body.String(),
					tt.forbiddenText,
				) {
				t.Fatal("response exposed restricted information")
			}

			if recorder.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store cache policy")
			}
		})
	}
}
