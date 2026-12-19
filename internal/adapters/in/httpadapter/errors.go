package httpadapter

import (
	"context"
	"errors"
	"net/http"

	"github.com/guifami/pix-payments-api/internal/domain/account"
	"github.com/guifami/pix-payments-api/internal/domain/pixkey"
	"github.com/guifami/pix-payments-api/internal/domain/transaction"
	"github.com/guifami/pix-payments-api/internal/logger"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// ErrorResponse is the body of every error.
type ErrorResponse struct {
	Message string `json:"message"`
}

// statusByError is the only place that knows how a business error looks in HTTP.
var statusByError = map[error]int{
	account.ErrInvalidCPF:        http.StatusBadRequest,
	account.ErrInvalidName:       http.StatusBadRequest,
	account.ErrInvalidAmount:     http.StatusBadRequest,
	pixkey.ErrInvalidKeyType:     http.StatusBadRequest,
	pixkey.ErrInvalidKeyValue:    http.StatusBadRequest,
	transaction.ErrInvalidAmount: http.StatusBadRequest,
	transaction.ErrSameAccount:   http.StatusBadRequest,

	pixkey.ErrUnauthorized: http.StatusForbidden,

	account.ErrAccountNotFound:         http.StatusNotFound,
	pixkey.ErrKeyNotFound:              http.StatusNotFound,
	transaction.ErrTransactionNotFound: http.StatusNotFound,

	account.ErrCPFAlreadyInUse: http.StatusConflict,
	pixkey.ErrKeyAlreadyExists: http.StatusConflict,

	account.ErrAccountInactive:   http.StatusUnprocessableEntity,
	account.ErrInsufficientFunds: http.StatusUnprocessableEntity,
	pixkey.ErrKeyLimitReached:    http.StatusUnprocessableEntity,
}

// writeError answers with the status of a business error. Anything else is logged and hidden.
func writeError(c *gin.Context, err error) {
	for known, status := range statusByError {
		if errors.Is(err, known) {
			c.JSON(status, ErrorResponse{Message: err.Error()})
			return
		}
	}

	logger.FromContext(c.Request.Context()).Error("request failed", zap.Error(err))
	if errors.Is(err, context.DeadlineExceeded) {
		c.JSON(http.StatusGatewayTimeout, ErrorResponse{Message: "request timeout"})
		return
	}
	c.JSON(http.StatusInternalServerError, ErrorResponse{Message: "internal server error"})
}

// bind reads the body, and answers 400 when it is not valid.
func bind(c *gin.Context, body any) bool {
	if err := c.ShouldBindJSON(body); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Message: err.Error()})
		return false
	}
	return true
}
