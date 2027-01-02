package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"paysplit/internal/services/beneficiary"

	"github.com/gin-gonic/gin"
)

type concurrentVerificationMock struct {
	beneficiaryVerificationService
	calls atomic.Int64
}

func (m *concurrentVerificationMock) Verify(
	ctx context.Context,
	userID string,
	beneficiaryID string,
	requestID string,
) (beneficiary.VerificationResult, error) {

	m.calls.Add(1)

	return beneficiary.VerificationResult{},
		beneficiary.ErrBeneficiaryNotFound
}

func TestVerificationConcurrentHTTPRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mock := &concurrentVerificationMock{}

	handler := NewBeneficiaryVerificationHandler(
		mock,
		true,
	)

	router := gin.New()

	routes := router.Group("/api/v1/beneficiaries")

	routes.Use(func(c *gin.Context) {
		c.Set(
			"user_id",
			"00000000-0000-4000-8000-000000000001",
		)

		c.Next()
	})

	handler.Register(routes)

	const total = 100

	start := make(chan struct{})

	type result struct {
		status int
		retry  string
		cache  string
	}

	results := make(chan result, total)

	var wg sync.WaitGroup

	for i := 1; i <= total; i++ {
		wg.Add(1)

		go func(number int) {
			defer wg.Done()

			<-start

			request := httptest.NewRequest(
				http.MethodPost,
				"/api/v1/beneficiaries/00000000-0000-4000-8000-000000000002/verify",
				nil,
			)

			request.Header.Set(
				"Idempotency-Key",
				fmt.Sprintf(
					"10000000-0000-4000-8000-%012d",
					number,
				),
			)

			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			results <- result{
				status: response.Code,
				retry:  response.Header().Get("Retry-After"),
				cache:  response.Header().Get("Cache-Control"),
			}
		}(i)
	}

	close(start)

	wg.Wait()

	close(results)

	allowed := 0
	rejected := 0

	for response := range results {
		if response.cache != "no-store" {
			t.Fatal("Missing cache protection")
		}

		switch response.status {
		case http.StatusNotFound:
			allowed++

		case http.StatusTooManyRequests:
			rejected++

			seconds, err := strconv.Atoi(response.retry)

			if err != nil || seconds < 1 || seconds > 60 {
				t.Fatal("Invalid Retry-After header")
			}

		default:
			t.Fatalf(
				"Unexpected HTTP status: %d",
				response.status,
			)
		}
	}

	if allowed != 5 {
		t.Fatalf("Expected 5 admitted requests, got %d", allowed)
	}

	if rejected != 95 {
		t.Fatalf("Expected 95 blocked requests, got %d", rejected)
	}

	if mock.calls.Load() != 5 {
		t.Fatalf(
			"Expected 5 service calls, got %d",
			mock.calls.Load(),
		)
	}

	t.Log("PASS: 100 concurrent HTTP requests processed")
	t.Log("PASS: Exactly 5 requests admitted")
	t.Log("PASS: Exactly 95 requests rate limited")
	t.Log("PASS: Retry-After headers validated")
	t.Log("PASS: Cache protection preserved")
	t.Log("PASS: Mock service received exactly 5 calls")
}

func TestVerificationRateLimitUserIsolation(t *testing.T) {
	limiter := newVerificationRateLimiter()

	now := time.Date(
		2026, 12, 23, 9, 0, 0, 0, time.UTC,
	)

	for i := 0; i < 5; i++ {
		allowed, _ := limiter.allow("user-a", now)

		if !allowed {
			t.Fatal("User A blocked prematurely")
		}
	}

	allowed, retry := limiter.allow("user-a", now)

	if allowed || retry != 60 {
		t.Fatal("User A limit was not enforced")
	}

	for i := 0; i < 5; i++ {
		allowed, _ := limiter.allow("user-b", now)

		if !allowed {
			t.Fatal("User A affected User B")
		}
	}

	allowed, _ = limiter.allow("user-b", now)

	if allowed {
		t.Fatal("User B exceeded independent limit")
	}

	t.Log("PASS: Independent user limits enforced")
	t.Log("PASS: One user cannot exhaust another user's quota")
}

func TestVerificationRateLimitBoundary(t *testing.T) {
	limiter := newVerificationRateLimiter()

	now := time.Date(
		2026, 12, 23, 9, 0, 0, 0, time.UTC,
	)

	for i := 0; i < 5; i++ {
		allowed, _ := limiter.allow("user-a", now)

		if !allowed {
			t.Fatal("Request blocked before limit")
		}
	}

	allowed, retry := limiter.allow(
		"user-a",
		now.Add(59500*time.Millisecond),
	)

	if allowed || retry != 1 {
		t.Fatal("Incorrect final-second retry calculation")
	}

	allowed, retry = limiter.allow(
		"user-a",
		now.Add(time.Minute),
	)

	if !allowed || retry != 0 {
		t.Fatal("Quota did not reset at exact expiry")
	}

	for i := 0; i < 4; i++ {
		allowed, _ = limiter.allow(
			"user-a",
			now.Add(time.Minute),
		)

		if !allowed {
			t.Fatal("New quota was not fully restored")
		}
	}

	allowed, _ = limiter.allow(
		"user-a",
		now.Add(time.Minute),
	)

	if allowed {
		t.Fatal("New quota exceeded")
	}

	t.Log("PASS: Final-second retry correctly calculated")
	t.Log("PASS: Quota restored at exact expiry")
	t.Log("PASS: New quota correctly enforced")
}

func TestVerificationRateLimitCapacity(t *testing.T) {
	limiter := newVerificationRateLimiter()

	now := time.Date(
		2026, 12, 23, 9, 0, 0, 0, time.UTC,
	)

	for i := 0; i < 10000; i++ {
		user := fmt.Sprintf("user-%d", i)

		allowed, _ := limiter.allow(user, now)

		if !allowed {
			t.Fatalf("Premature capacity rejection at %d", i)
		}
	}

	allowed, retry := limiter.allow("overflow-user", now)

	if allowed || retry != 60 {
		t.Fatal("Limiter exceeded configured capacity")
	}

	if len(limiter.entries) != 10000 {
		t.Fatal("Unexpected limiter memory usage")
	}

	allowed, _ = limiter.allow("user-0", now)

	if !allowed {
		t.Fatal("Existing user incorrectly blocked at capacity")
	}

	allowed, _ = limiter.allow(
		"overflow-user",
		now.Add(time.Minute),
	)

	if !allowed {
		t.Fatal("Capacity was not recovered after expiry")
	}

	if len(limiter.entries) != 1 {
		t.Fatal("Expired entries were not removed")
	}

	t.Log("PASS: 10000-user capacity enforced")
	t.Log("PASS: Excess user rejected")
	t.Log("PASS: Existing user access preserved")
	t.Log("PASS: Expired entries cleaned")
	t.Log("PASS: Capacity recovered")
}
