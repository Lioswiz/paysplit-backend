package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	db "paysplit/internal/database/sqlc"
	"paysplit/internal/services/beneficiary"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

const verificationTestUser = "00000000-0000-4000-8000-000000000001"

const verificationTestID = "00000000-0000-4000-8000-000000000002"

const verificationTestKey = "00000000-0000-4000-8000-000000000003"

const verificationTestPath = "/api/v1/beneficiaries/" + verificationTestID + "/verify"

const verificationHistoryPath = "/api/v1/beneficiaries/" + verificationTestID + "/verifications"

type verificationHandlerMock struct {
	result       beneficiary.VerificationResult
	history      []db.BeneficiaryVerification
	err          error
	verifyCalls  int
	historyCalls int
	user         string
	id           string
	key          string
}

func (m *verificationHandlerMock) Verify(
	ctx context.Context,
	user string,
	id string,
	key string,
) (beneficiary.VerificationResult, error) {

	m.verifyCalls++
	m.user = user
	m.id = id
	m.key = key

	return m.result, m.err
}

func (m *verificationHandlerMock) History(
	ctx context.Context,
	user string,
	id string,
) ([]db.BeneficiaryVerification, error) {

	m.historyCalls++
	m.user = user
	m.id = id

	return m.history, m.err
}

func verificationHandlerRecord() db.BeneficiaryVerification {

	var id pgtype.UUID
	var uid pgtype.UUID
	var bid pgtype.UUID

	_ = id.Scan(verificationTestKey)
	_ = uid.Scan(verificationTestUser)
	_ = bid.Scan(verificationTestID)

	now := pgtype.Timestamptz{
		Time:  time.Now().UTC(),
		Valid: true,
	}

	return db.BeneficiaryVerification{
		DetailsFingerprint: []byte("0123456789abcdef0123456789abcdef"),
		AttemptOrder:       pgtype.Int8{Int64: 123456, Valid: true},
		ID:                 id,
		UserID:             uid,
		BeneficiaryID:      bid,
		Provider:           "squad",
		Environment:        "sandbox",
		BankCode:           "100004",
		Status:             "verified",
		NameMatched: pgtype.Bool{
			Bool:  true,
			Valid: true,
		},
		VerifiedAt: now,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

func verificationHandlerRouter(
	service beneficiaryVerificationService,
	enabled bool,
	user string,
) *gin.Engine {

	gin.SetMode(gin.TestMode)

	router := gin.New()

	if user != "" {
		router.Use(func(c *gin.Context) {
			c.Set("user_id", user)
			c.Next()
		})
	}

	handler := NewBeneficiaryVerificationHandler(
		service,
		enabled,
	)

	handler.Register(
		router.Group("/api/v1/beneficiaries"),
	)

	return router
}

func verificationHandlerRequest(
	router *gin.Engine,
	method string,
	path string,
	key string,
	body string,
) *httptest.ResponseRecorder {

	req := httptest.NewRequest(
		method,
		path,
		strings.NewReader(body),
	)

	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}

	response := httptest.NewRecorder()

	router.ServeHTTP(response, req)

	return response
}

func TestBeneficiaryVerificationAuthentication(t *testing.T) {

	cases := []struct {
		name   string
		method string
		path   string
		user   string
	}{
		{
			"unauthenticated_verification",
			"POST",
			verificationTestPath,
			"",
		},
		{
			"unauthenticated_history",
			"GET",
			verificationHistoryPath,
			"",
		},
		{
			"invalid_authenticated_user",
			"POST",
			verificationTestPath,
			"invalid-user",
		},
		{
			"invalid_history_user",
			"GET",
			verificationHistoryPath,
			"invalid-user",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			mock := &verificationHandlerMock{}

			router := verificationHandlerRouter(
				mock, true, tc.user,
			)

			response := verificationHandlerRequest(
				router,
				tc.method,
				tc.path,
				verificationTestKey,
				"",
			)

			if response.Code != http.StatusUnauthorized {
				t.Fatalf("Expected 401, got %d", response.Code)
			}

			if mock.verifyCalls != 0 || mock.historyCalls != 0 {
				t.Fatal("Unauthorized request reached service")
			}
		})
	}
}

func TestBeneficiaryVerificationDisabled(t *testing.T) {

	mock := &verificationHandlerMock{}

	router := verificationHandlerRouter(
		mock,
		false,
		verificationTestUser,
	)

	for _, request := range []struct {
		method string
		path   string
	}{
		{"POST", verificationTestPath},
		{"GET", verificationHistoryPath},
	} {

		response := verificationHandlerRequest(
			router,
			request.method,
			request.path,
			verificationTestKey,
			"",
		)

		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf("Expected 503, got %d", response.Code)
		}
	}

	if mock.verifyCalls != 0 || mock.historyCalls != 0 {
		t.Fatal("Disabled endpoint reached service")
	}
}

func TestBeneficiaryVerificationInvalidRequests(t *testing.T) {

	cases := []struct {
		name string
		path string
		key  string
		body string
	}{
		{
			"missing_idempotency_key",
			verificationTestPath,
			"",
			"",
		},
		{
			"invalid_idempotency_key",
			verificationTestPath,
			"invalid-key",
			"",
		},
		{
			"zero_uuid",
			verificationTestPath,
			"00000000-0000-0000-0000-000000000000",
			"",
		},
		{
			"invalid_beneficiary",
			"/api/v1/beneficiaries/invalid/verify",
			verificationTestKey,
			"",
		},
		{
			"account_number_injection",
			verificationTestPath,
			verificationTestKey,
			`{"account_number":"0123456789"}`,
		},
		{
			"account_name_injection",
			verificationTestPath,
			verificationTestKey,
			`{"account_name":"OTHER PERSON"}`,
		},
		{
			"owner_injection",
			verificationTestPath,
			verificationTestKey,
			`{"user_id":"another-user"}`,
		},
		{
			"self_verification_attempt",
			verificationTestPath,
			verificationTestKey,
			`{"is_verified":true}`,
		},
		{
			"recipient_code_injection",
			verificationTestPath,
			verificationTestKey,
			`{"recipient_code":"fake"}`,
		},
		{
			"empty_json_body",
			verificationTestPath,
			verificationTestKey,
			`{}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			mock := &verificationHandlerMock{}

			router := verificationHandlerRouter(
				mock, true, verificationTestUser,
			)

			response := verificationHandlerRequest(
				router,
				"POST",
				tc.path,
				tc.key,
				tc.body,
			)

			if response.Code != http.StatusBadRequest {
				t.Fatalf("Expected 400, got %d", response.Code)
			}

			if mock.verifyCalls != 0 {
				t.Fatal("Invalid request reached service")
			}
		})
	}
}

func TestBeneficiaryVerificationDuplicateHeaders(t *testing.T) {

	mock := &verificationHandlerMock{}

	router := verificationHandlerRouter(
		mock, true, verificationTestUser,
	)

	req := httptest.NewRequest(
		"POST",
		verificationTestPath,
		nil,
	)

	req.Header.Add("Idempotency-Key", verificationTestKey)
	req.Header.Add("Idempotency-Key", verificationTestKey)

	response := httptest.NewRecorder()

	router.ServeHTTP(response, req)

	if response.Code != http.StatusBadRequest ||
		mock.verifyCalls != 0 {
		t.Fatal("Duplicate idempotency headers accepted")
	}
}

func TestBeneficiaryVerificationSuccess(t *testing.T) {

	for _, replay := range []bool{false, true} {

		mock := &verificationHandlerMock{
			result: beneficiary.VerificationResult{
				Verification: verificationHandlerRecord(),
				Replayed:     replay,
			},
		}

		router := verificationHandlerRouter(
			mock, true, verificationTestUser,
		)

		response := verificationHandlerRequest(
			router,
			"POST",
			verificationTestPath,
			verificationTestKey,
			"",
		)

		if response.Code != http.StatusOK {
			t.Fatalf("Expected 200, got %d", response.Code)
		}

		if mock.verifyCalls != 1 ||
			mock.user != verificationTestUser ||
			mock.id != verificationTestID ||
			mock.key != verificationTestKey {
			t.Fatal("Incorrect verification service arguments")
		}

		if response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("Sensitive response caching permitted")
		}

		var result struct {
			Replayed     *bool `json:"replayed"`
			Verification struct {
				Status string `json:"status"`
			} `json:"verification"`
		}

		if err := json.Unmarshal(
			response.Body.Bytes(),
			&result,
		); err != nil {
			t.Fatal(err)
		}

		if result.Replayed == nil ||
			*result.Replayed != replay ||
			result.Verification.Status != "verified" {
			t.Fatal("Incorrect verification response")
		}

		assertVerificationPrivacy(t, response.Body.String())
	}
}

func assertVerificationPrivacy(
	t *testing.T,
	body string,
) {

	t.Helper()

	forbidden := []string{
		`"account_number"`,
		`"details_fingerprint"`,
		`"attempt_order"`,
		"0123456789abcdef0123456789abcdef",
		"MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
		`"account_name"`,
		`"recipient_code"`,
		`"bank_code"`,
		`"user_id"`,
		`"request_id"`,
		`"failure_reason"`,
		`"provider"`,
		`"environment"`,
		"PRIVATE_PROVIDER_INFORMATION",
		"0123456789",
	}

	for _, value := range forbidden {
		if strings.Contains(body, value) {
			t.Fatalf("Sensitive response field exposed: %s", value)
		}
	}
}

func TestBeneficiaryVerificationOutcomes(t *testing.T) {

	cases := []struct {
		name     string
		status   string
		reason   string
		expected int
	}{
		{"name_mismatch", "mismatch", "name_mismatch", 422},
		{"invalid_details", "failed", "invalid_bank_details", 422},
		{"account_mismatch", "failed", "account_mismatch", 422},
		{"provider_rejected", "failed", "provider_rejected", 503},
		{"provider_unavailable", "failed", "provider_unavailable", 503},
		{"timeout", "failed", "request_timeout", 504},
		{"expired", "failed", "verification_expired", 409},
		{"invalid_response", "failed", "invalid_response", 503},
		{"unexpected_status", "unknown", "", 500},
		{"pending_result", "pending", "", 500},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			record := verificationHandlerRecord()

			record.Status = tc.status
			record.DetailsFingerprint = nil
			record.VerifiedAt = pgtype.Timestamptz{}
			record.NameMatched = pgtype.Bool{
				Bool:  false,
				Valid: tc.status == "mismatch",
			}

			record.FailureReason = pgtype.Text{
				String: tc.reason,
				Valid:  tc.reason != "",
			}

			mock := &verificationHandlerMock{
				result: beneficiary.VerificationResult{
					Verification: record,
				},
			}

			router := verificationHandlerRouter(
				mock, true, verificationTestUser,
			)

			response := verificationHandlerRequest(
				router,
				"POST",
				verificationTestPath,
				verificationTestKey,
				"",
			)

			if response.Code != tc.expected {
				t.Fatalf(
					"Expected %d, got %d",
					tc.expected,
					response.Code,
				)
			}

			if mock.verifyCalls != 1 {
				t.Fatal("Incorrect verification call count")
			}

			assertVerificationPrivacy(t, response.Body.String())
		})
	}
}

func TestBeneficiaryVerificationInvalidSuccess(t *testing.T) {

	record := verificationHandlerRecord()

	record.NameMatched = pgtype.Bool{
		Bool:  false,
		Valid: true,
	}

	mock := &verificationHandlerMock{
		result: beneficiary.VerificationResult{
			Verification: record,
		},
	}

	router := verificationHandlerRouter(
		mock, true, verificationTestUser,
	)

	response := verificationHandlerRequest(
		router,
		"POST",
		verificationTestPath,
		verificationTestKey,
		"",
	)

	if response.Code != http.StatusInternalServerError {
		t.Fatal("Inconsistent successful verification accepted")
	}
}

func TestBeneficiaryVerificationServiceErrors(t *testing.T) {

	cases := []struct {
		name     string
		err      error
		expected int
	}{
		{"invalid", beneficiary.ErrInvalidBeneficiary, 400},
		{"not_found", beneficiary.ErrBeneficiaryNotFound, 404},
		{"in_progress", beneficiary.ErrVerificationInProgress, 409},
		{"conflict", beneficiary.ErrVerificationConflict, 409},
		{"not_allowed", beneficiary.ErrVerificationNotAllowed, 422},
		{"unavailable", beneficiary.ErrVerificationUnavailable, 503},
		{"deadline", context.DeadlineExceeded, 504},
		{"cancelled", context.Canceled, 408},
		{"unknown", errors.New("PRIVATE_PROVIDER_INFORMATION"), 500},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			mock := &verificationHandlerMock{err: tc.err}

			router := verificationHandlerRouter(
				mock, true, verificationTestUser,
			)

			response := verificationHandlerRequest(
				router,
				"POST",
				verificationTestPath,
				verificationTestKey,
				"",
			)

			if response.Code != tc.expected {
				t.Fatalf(
					"Expected %d, got %d",
					tc.expected,
					response.Code,
				)
			}

			assertVerificationPrivacy(t, response.Body.String())
		})
	}
}

func TestBeneficiaryVerificationHistory(t *testing.T) {

	mock := &verificationHandlerMock{
		history: []db.BeneficiaryVerification{
			verificationHandlerRecord(),
		},
	}

	router := verificationHandlerRouter(
		mock, true, verificationTestUser,
	)

	response := verificationHandlerRequest(
		router,
		"GET",
		verificationHistoryPath,
		"",
		"",
	)

	if response.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d", response.Code)
	}

	if mock.historyCalls != 1 ||
		mock.user != verificationTestUser ||
		mock.id != verificationTestID {
		t.Fatal("Incorrect history service arguments")
	}

	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("Verification history caching permitted")
	}

	var result struct {
		Count   int               `json:"count"`
		Records []json.RawMessage `json:"verifications"`
	}

	if err := json.Unmarshal(
		response.Body.Bytes(),
		&result,
	); err != nil {
		t.Fatal(err)
	}

	if result.Count != 1 || len(result.Records) != 1 {
		t.Fatal("Incorrect verification history")
	}

	assertVerificationPrivacy(t, response.Body.String())
}

func TestBeneficiaryVerificationEmptyHistory(t *testing.T) {

	mock := &verificationHandlerMock{}

	router := verificationHandlerRouter(
		mock, true, verificationTestUser,
	)

	response := verificationHandlerRequest(
		router,
		"GET",
		verificationHistoryPath,
		"",
		"",
	)

	if response.Code != 200 ||
		!strings.Contains(
			response.Body.String(),
			`"verifications":[]`,
		) {
		t.Fatal("Empty history must return an empty array")
	}
}

func TestBeneficiaryVerificationHistoryProtection(t *testing.T) {

	mock := &verificationHandlerMock{
		err: beneficiary.ErrBeneficiaryNotFound,
	}

	router := verificationHandlerRouter(
		mock, true, verificationTestUser,
	)

	response := verificationHandlerRequest(
		router,
		"GET",
		verificationHistoryPath,
		"",
		"",
	)

	if response.Code != 404 {
		t.Fatal("Missing or unauthorized beneficiary exposed")
	}

	response = verificationHandlerRequest(
		router,
		"GET",
		"/api/v1/beneficiaries/invalid/verifications",
		"",
		"",
	)

	if response.Code != 400 || mock.historyCalls != 1 {
		t.Fatal("Invalid history identifier accepted")
	}
}

func TestBeneficiaryVerificationRateLimit(t *testing.T) {

	mock := &verificationHandlerMock{
		result: beneficiary.VerificationResult{
			Verification: verificationHandlerRecord(),
		},
	}

	router := verificationHandlerRouter(
		mock, true, verificationTestUser,
	)

	for attempt := 1; attempt <= 5; attempt++ {

		response := verificationHandlerRequest(
			router,
			"POST",
			verificationTestPath,
			verificationTestKey,
			"",
		)

		if response.Code != 200 {
			t.Fatalf("Request %d unexpectedly blocked", attempt)
		}
	}

	response := verificationHandlerRequest(
		router,
		"POST",
		verificationTestPath,
		verificationTestKey,
		"",
	)

	if response.Code != http.StatusTooManyRequests {
		t.Fatal("Sixth verification request was not blocked")
	}

	if response.Header().Get("Retry-After") == "" {
		t.Fatal("Retry-After header missing")
	}

	if mock.verifyCalls != 5 {
		t.Fatal("Rate-limited request reached service")
	}

	t.Log("PASS: Five requests per minute enforced")
}

func TestBeneficiaryVerificationRateLimitRecovery(t *testing.T) {

	limiter := newVerificationRateLimiter()

	now := time.Date(
		2026, 12, 23, 8, 0, 0, 0, time.UTC,
	)

	for i := 0; i < 5; i++ {

		allowed, _ := limiter.allow("user-one", now)

		if !allowed {
			t.Fatal("Valid request blocked")
		}
	}

	allowed, retry := limiter.allow("user-one", now)

	if allowed || retry != 60 {
		t.Fatal("Incorrect rate limit enforcement")
	}

	allowed, _ = limiter.allow("user-two", now)

	if !allowed {
		t.Fatal("Another user was incorrectly blocked")
	}

	allowed, _ = limiter.allow(
		"user-one",
		now.Add(time.Minute),
	)

	if !allowed {
		t.Fatal("Expired rate limit was not released")
	}

	t.Log("PASS: Rate limit recovery confirmed")
	t.Log("PASS: Independent user limits confirmed")
}
