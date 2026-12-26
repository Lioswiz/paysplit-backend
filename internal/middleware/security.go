package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("X-XSS-Protection", "0")
		c.Header("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		c.Next()
	}
}

func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if id == "" || len(id) > 64 {
			var buf [12]byte
			_, _ = rand.Read(buf[:])
			id = hex.EncodeToString(buf[:])
		}
		c.Set("request_id", id)
		c.Header("X-Request-ID", id)
		c.Next()
	}
}

func StructuredLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		slog.Info("http_request",
			"request_id", c.GetString("request_id"),
			"method", c.Request.Method,
			"path", c.FullPath(),
			"status", c.Writer.Status(),
			"latency_ms", time.Since(start).Milliseconds(),
		)
	}
}

type rateBucket struct {
	count   int
	expires time.Time
}

type RateLimiter struct {
	mu          sync.Mutex
	maxRequests int
	window      time.Duration
	maxEntries  int
	buckets     map[string]rateBucket
	nextCleanup time.Time
}

func NewRateLimiter(maxRequests int, window time.Duration) *RateLimiter {
	if maxRequests <= 0 {
		maxRequests = 60
	}
	if window <= 0 {
		window = time.Minute
	}
	return &RateLimiter{
		maxRequests: maxRequests,
		window:      window,
		maxEntries:  20000,
		buckets:     make(map[string]rateBucket),
	}
}

func (rl *RateLimiter) Allow(key string, now time.Time) (bool, int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if !now.Before(rl.nextCleanup) {
		for k, v := range rl.buckets {
			if !now.Before(v.expires) {
				delete(rl.buckets, k)
			}
		}
		rl.nextCleanup = now.Add(rl.window)
	}

	b, exists := rl.buckets[key]
	if !exists || !now.Before(b.expires) {
		if !exists && len(rl.buckets) >= rl.maxEntries {
			return false, int(rl.window.Seconds())
		}
		rl.buckets[key] = rateBucket{count: 1, expires: now.Add(rl.window)}
		return true, 0
	}

	if b.count >= rl.maxRequests {
		rem := b.expires.Sub(now)
		secs := int((rem + time.Second - 1) / time.Second)
		if secs < 1 {
			secs = 1
		}
		return false, secs
	}

	b.count++
	rl.buckets[key] = b
	return true, 0
}

func (rl *RateLimiter) Middleware(keyPrefix string) gin.HandlerFunc {
	return func(c *gin.Context) {
		identity := c.ClientIP()
		if uid := c.GetString("user_id"); uid != "" {
			identity = "user:" + uid
		}
		allowed, retryAfter := rl.Allow(keyPrefix+":"+identity, time.Now())
		if !allowed {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"code":        "RATE_LIMITED",
				"error":       "Too many requests. Please try again shortly.",
				"retry_after": retryAfter,
			})
			return
		}
		c.Next()
	}
}
