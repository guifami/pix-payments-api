// Package httpadapter exposes the use cases as a REST API.
package httpadapter

import (
	"time"

	portin "github.com/guifami/pix-payments-api/internal/application/ports/in"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

const (
	requestTimeout = 30 * time.Second
	idempotencyTTL = 24 * time.Hour
)

// RouterConfig holds the security settings of the API.
type RouterConfig struct {
	APIKeys        []string // Empty disables the authentication.
	AllowedOrigins []string
	RateLimitRPS   int // Requests per second of each IP. Zero disables the limit.
}

func NewRouter(
	cfg RouterConfig,
	accountUC portin.AccountUseCase,
	pixKeyUC portin.PixKeyUseCase,
	paymentUC portin.PaymentUseCase,
	db Pinger,
) (*gin.Engine, error) {
	router := gin.New()
	// Without this, anyone could pass the rate limit by sending a different X-Forwarded-For.
	if err := router.SetTrustedProxies(nil); err != nil {
		return nil, err
	}

	router.Use(RequestLogger(), Recovery(), SecurityHeaders(), CORS(cfg.AllowedOrigins))
	if cfg.RateLimitRPS > 0 {
		router.Use(NewRateLimiter(cfg.RateLimitRPS).Middleware())
	}

	router.GET("/health", HealthHandler(db))
	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	accounts, keys, payments := NewAccountHandler(accountUC), NewPixKeyHandler(pixKeyUC), NewPaymentHandler(paymentUC)
	idempotent := Idempotency(NewIdempotencyStore(idempotencyTTL))

	v1 := router.Group("/api/v1", APIKeyAuth(cfg.APIKeys), RequestTimeout(requestTimeout), RequireUUID())
	v1.POST("/accounts", accounts.Create)
	v1.GET("/accounts/:id", accounts.GetByID)
	v1.GET("/accounts/:id/balance", accounts.GetBalance)
	v1.POST("/accounts/:id/deposit", idempotent, accounts.Deposit)
	v1.GET("/accounts/:id/pix/keys", keys.ListByAccount)
	v1.GET("/accounts/:id/pix/payments", payments.ListByAccount)

	v1.POST("/pix/keys", keys.Register)
	v1.GET("/pix/keys/:key", keys.GetByValue)
	v1.DELETE("/pix/keys/:key", keys.Delete)

	v1.POST("/pix/payments", idempotent, payments.Initiate)
	v1.GET("/pix/payments/:id", payments.GetByID)
	return router, nil
}
