package httpadapter

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

const idleClient = 10 * time.Minute

type client struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// RateLimiter gives each IP a bucket of requests that refills with time.
type RateLimiter struct {
	mu          sync.Mutex
	clients     map[string]*client
	rps         rate.Limit
	burst       int
	now         func() time.Time
	lastCleanup time.Time
}

func NewRateLimiter(rps int) *RateLimiter {
	return &RateLimiter{
		clients:     make(map[string]*client),
		rps:         rate.Limit(rps),
		burst:       rps * 2,
		now:         time.Now,
		lastCleanup: time.Now(),
	}
}

func (l *RateLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if now.Sub(l.lastCleanup) > idleClient {
		for ip, client := range l.clients {
			if now.Sub(client.lastSeen) > idleClient {
				delete(l.clients, ip)
			}
		}
		l.lastCleanup = now
	}

	entry, ok := l.clients[ip]
	if !ok {
		entry = &client{limiter: rate.NewLimiter(l.rps, l.burst)}
		l.clients[ip] = entry
	}
	entry.lastSeen = now
	return entry.limiter.AllowN(now, 1)
}

func (l *RateLimiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !l.allow(c.ClientIP()) {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, ErrorResponse{Message: "rate limit exceeded"})
			return
		}
		c.Next()
	}
}
