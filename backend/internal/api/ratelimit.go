package api

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type rateBucket struct {
	tokens     float64
	lastRefill time.Time
}

// RateLimiter implements a per-key token bucket rate limiter.
type RateLimiter struct {
	mu       sync.Mutex
	buckets  map[string]*rateBucket
	rate     float64 // tokens per second
	capacity float64
	now      func() time.Time
}

// NewRateLimiter creates a token-bucket rate limiter with refill rate and burst capacity.
func NewRateLimiter(refillPerSecond, capacity float64) *RateLimiter {
	return &RateLimiter{
		buckets:  make(map[string]*rateBucket),
		rate:     refillPerSecond,
		capacity: capacity,
		now:      time.Now,
	}
}

// Allow consumes one token for key, returning whether the request is permitted and retry wait seconds.
func (rl *RateLimiter) Allow(key string) (allowed bool, retryAfterSeconds int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	if len(rl.buckets) > 4096 {
		cutoff := now.Add(-10 * time.Minute)
		for k, b := range rl.buckets {
			if b.lastRefill.Before(cutoff) {
				delete(rl.buckets, k)
			}
		}
	}

	bucket, ok := rl.buckets[key]
	if !ok {
		bucket = &rateBucket{
			tokens:     rl.capacity,
			lastRefill: now,
		}
		rl.buckets[key] = bucket
	}

	elapsed := now.Sub(bucket.lastRefill).Seconds()
	if elapsed > 0 {
		bucket.tokens = min(rl.capacity, bucket.tokens+elapsed*rl.rate)
		bucket.lastRefill = now
	}

	if bucket.tokens >= 1.0 {
		bucket.tokens -= 1.0
		return true, 0
	}

	needed := 1.0 - bucket.tokens
	waitSec := int(math.Ceil(needed / rl.rate))
	if waitSec < 1 {
		waitSec = 1
	}
	return false, waitSec
}

// Middleware wraps selected paths with per-client-IP rate limiting.
func (rl *RateLimiter) Middleware(shouldLimit func(r *http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rl == nil || !shouldLimit(r) {
				next.ServeHTTP(w, r)
				return
			}

			key := GetRequestMeta(r.Context()).IPAddress
			if key == "" {
				key = r.RemoteAddr
			}

			if allowed, retryAfter := rl.Allow(key); !allowed {
				w.Header().Set("Content-Type", "application/problem+json")
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"title":  http.StatusText(http.StatusTooManyRequests),
					"status": http.StatusTooManyRequests,
					"detail": "Too many authentication attempts. Please try again later.",
				})
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
