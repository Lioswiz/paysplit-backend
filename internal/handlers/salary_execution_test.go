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
	"paysplit/internal/services/salaryexecution"
	"paysplit/internal/services/splitengine"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

type mockSalaryExecutionService struct {
	result   salaryexecution.Result
	err      error
	calls    int
	userID   pgtype.UUID
	incomeID pgtype.UUID
	trigger  string
}

func (m *mockSalaryExecutionService) Execute(
	ctx context.Context,
	userID pgtype.UUID,
	incomeID pgtype.UUID,
	trigger string,
) (salaryexecution.Result, error) {

	m.calls++
	m.userID = userID
	m.incomeID = incomeID
	m.trigger = trigger

	return m.result, m.err
}

func TestSalaryExecutionHandler(t *testing.T) {

	gin.SetMode(gin.TestMode)

	const user = "11111111-1111-4111-8111-111111111111"
	const income = "22222222-2222-4222-8222-222222222222"

	parseID := func(value string) pgtype.UUID {
		var id pgtype.UUID

		if err := id.Scan(value); err != nil {
			t.Fatal(err)
		}

		return id
	}

	userID := parseID(user)
	incomeID := parseID(income)

	validResult := salaryexecution.Result{
		Execution: db.SplitExecution{
			ID: parseID(
				"33333333-3333-4333-8333-333333333333",
			),
			UserID:        userID,
			IncomeEventID: incomeID,
			PayCycleID: parseID(
				"44444444-4444-4444-8444-444444444444",
			),
			TriggerType:         "manual",
			Status:              "processing",
			TotalAmountKobo:     60000000,
			AllocatedAmountKobo: 22000000,
		},
	}

	tests := []struct {
		name            string
		unauthenticated bool
		disabled        bool
		invalidID       bool
		wrongResult     bool
		body            string
		serviceErr      error
		replayed        bool
		status          int
		calls           int
	}{
		{
			name:            "reject unauthenticated request",
			unauthenticated: true,
			status:          http.StatusUnauthorized,
		},
		{
			name:      "reject invalid income ID",
			invalidID: true,
			status:    http.StatusBadRequest,
		},
		{
			name:     "execution disabled",
			disabled: true,
			status:   http.StatusServiceUnavailable,
		},
		{
			name:   "reject supplied salary amount",
			body:   `{"amount_kobo":60000000}`,
			status: http.StatusBadRequest,
		},
		{
			name:   "reject supplied settlement status",
			body:   `{"settlement_status":"settled"}`,
			status: http.StatusBadRequest,
		},
		{
			name:   "reject supplied beneficiary allocation",
			body:   `{"allocated_amount_kobo":10000000}`,
			status: http.StatusBadRequest,
		},
		{
			name:   "reject oversized body",
			body:   strings.Repeat("x", 2048),
			status: http.StatusRequestEntityTooLarge,
		},
		{
			name:       "invalid execution request",
			serviceErr: salaryexecution.ErrInvalidRequest,
			status:     http.StatusBadRequest,
			calls:      1,
		},
		{
			name:       "income unavailable",
			serviceErr: salaryexecution.ErrIncomeUnavailable,
			status:     http.StatusNotFound,
			calls:      1,
		},
		{
			name:       "financial eligibility required",
			serviceErr: salaryexecution.ErrNotEligible,
			status:     http.StatusForbidden,
			calls:      1,
		},
		{
			name:       "pay cycle unavailable",
			serviceErr: salaryexecution.ErrCycleUnavailable,
			status:     http.StatusConflict,
			calls:      1,
		},
		{
			name:       "destination unavailable",
			serviceErr: salaryexecution.ErrDestinationUnavailable,
			status:     http.StatusConflict,
			calls:      1,
		},
		{
			name:       "execution conflict",
			serviceErr: salaryexecution.ErrExecutionConflict,
			status:     http.StatusConflict,
			calls:      1,
		},
		{
			name:       "invalid allocation",
			serviceErr: splitengine.ErrInsufficientIncome,
			status:     http.StatusConflict,
			calls:      1,
		},
		{
			name:       "hide internal database error",
			serviceErr: errors.New("private database details"),
			status:     http.StatusInternalServerError,
			calls:      1,
		},
		{
			name:   "successful manual execution",
			status: http.StatusOK,
			calls:  1,
		},
		{
			name:     "identical execution replay",
			replayed: true,
			status:   http.StatusOK,
			calls:    1,
		},
		{
			name:        "reject incorrect execution owner",
			wrongResult: true,
			status:      http.StatusInternalServerError,
			calls:       1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			service := &mockSalaryExecutionService{
				result: validResult,
				err:    tt.serviceErr,
			}

			service.result.Replayed = tt.replayed

			if tt.wrongResult {
				service.result.Execution.UserID.Bytes[0] ^= 1
			}

			handler := NewSalaryExecutionHandler(
				service,
				!tt.disabled,
			)

			router := gin.New()

			router.Use(func(c *gin.Context) {
				if !tt.unauthenticated {
					c.Set("user_id", user)
				}
				c.Next()
			})

			handler.Register(router.Group("/income-events"))

			id := income

			if tt.invalidID {
				id = "invalid-uuid"
			}

			request := httptest.NewRequest(
				http.MethodPost,
				"/income-events/"+id+"/execute",
				strings.NewReader(tt.body),
			)

			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != tt.status {
				t.Fatalf(
					"expected HTTP %d, got %d: %s",
					tt.status,
					response.Code,
					response.Body.String(),
				)
			}

			if service.calls != tt.calls {
				t.Fatalf(
					"expected %d execution calls, got %d",
					tt.calls,
					service.calls,
				)
			}

			if service.calls == 1 {
				if service.userID != userID ||
					service.incomeID != incomeID ||
					service.trigger != "manual" {
					t.Fatal("Incorrect execution arguments")
				}
			}

			if strings.Contains(
				response.Body.String(),
				"private database details",
			) {
				t.Fatal("Internal database details exposed")
			}

			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("Missing financial response cache protection")
			}

			if tt.status == http.StatusOK {

				var payload struct {
					Replayed    bool   `json:"replayed"`
					Remaining   int64  `json:"remaining_amount_kobo"`
					Status      string `json:"status"`
					Environment string `json:"environment"`
				}

				if err := json.Unmarshal(
					response.Body.Bytes(),
					&payload,
				); err != nil {
					t.Fatal(err)
				}

				if payload.Replayed != tt.replayed ||
					payload.Remaining != 38000000 ||
					payload.Status != "processing" ||
					payload.Environment != "sandbox" {
					t.Fatal("Incorrect execution response")
				}
			}
		})
	}
}
