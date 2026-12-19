package httpadapter

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/guifami/pix-payments-api/internal/logger"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// RequestLogger records each request. It logs the route and not the address, because a PIX key
// in the address may be a CPF, a phone or an e-mail.
func RequestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		log := zap.L().With(
			zap.String("request_id", uuid.NewString()),
			zap.String("method", c.Request.Method),
			zap.String("route", c.FullPath()),
		)
		c.Request = c.Request.WithContext(logger.WithContext(c.Request.Context(), log))

		c.Next()

		log.Info("request completed", zap.Int("status", c.Writer.Status()), zap.Duration("latency", time.Since(start)))
	}
}

// Recovery turns a panic into a 500 without stopping the server.
func Recovery() gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, cause any) {
		logger.FromContext(c.Request.Context()).Error("panic recovered", zap.Any("cause", cause), zap.Stack("stack"))
		c.AbortWithStatusJSON(http.StatusInternalServerError, ErrorResponse{Message: "internal server error"})
	})
}

// SecurityHeaders forbids browsers from running anything in the answers. Only the Swagger page,
// which is served by this application, may run its own scripts.
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Cache-Control", "no-store")

		policy := "default-src 'none'"
		if strings.HasPrefix(c.Request.URL.Path, "/swagger/") {
			policy = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:"
		}
		c.Header("Content-Security-Policy", policy)
		c.Next()
	}
}

// CORS lets pages of the allowed origins call the API. "*" allows every origin.
func CORS(allowedOrigins []string) gin.HandlerFunc {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[strings.ToLower(origin)] = true
	}

	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			c.Next()
			return
		}

		c.Header("Vary", "Origin")
		if allowed["*"] || allowed[strings.ToLower(origin)] {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Methods", "GET,POST,DELETE,OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type,X-API-Key,X-Idempotency-Key")
			c.Header("Access-Control-Expose-Headers", replayedHeader)
			c.Header("Access-Control-Max-Age", "86400")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// APIKeyAuth requires one of the keys in X-API-Key. Without any key configured, it lets everyone in.
func APIKeyAuth(validKeys []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if len(validKeys) > 0 && !contains(validKeys, c.GetHeader("X-API-Key")) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, ErrorResponse{Message: "invalid or missing API key"})
			return
		}
		c.Next()
	}
}

// contains compares in constant time, so that the delay does not reveal part of a key.
func contains(validKeys []string, key string) bool {
	found := 0
	for _, valid := range validKeys {
		found |= subtle.ConstantTimeCompare([]byte(valid), []byte(key))
	}
	return found == 1
}

// RequestTimeout gives the request a deadline. The queries stop when it is reached.
func RequestTimeout(d time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), d)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// RequireUUID refuses an :id that is not a UUID before it reaches the database.
func RequireUUID() gin.HandlerFunc {
	return func(c *gin.Context) {
		if id, ok := c.Params.Get("id"); ok && uuid.Validate(id) != nil {
			c.AbortWithStatusJSON(http.StatusBadRequest, ErrorResponse{Message: "id must be a UUID"})
			return
		}
		c.Next()
	}
}
