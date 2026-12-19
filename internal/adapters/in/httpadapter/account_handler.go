package httpadapter

import (
	"net/http"
	"time"

	portin "github.com/guifami/pix-payments-api/internal/application/ports/in"
	"github.com/guifami/pix-payments-api/internal/domain/account"

	"github.com/gin-gonic/gin"
)

type createAccountRequest struct {
	OwnerName string `json:"owner_name" binding:"required,min=2,max=255"`
	CPF       string `json:"cpf"        binding:"required"`
}

type depositRequest struct {
	AmountCents int64 `json:"amount_cents" binding:"required,min=1"`
}

type accountResponse struct {
	ID           string `json:"id"`
	OwnerName    string `json:"owner_name"`
	CPF          string `json:"cpf"`
	BalanceCents int64  `json:"balance_cents"`
	Status       string `json:"status"`
	CreatedAt    string `json:"created_at"`
}

type balanceResponse struct {
	AccountID    string `json:"account_id"`
	BalanceCents int64  `json:"balance_cents"`
	Balance      string `json:"balance"`
}

// AccountHandler handles HTTP requests for account operations.
type AccountHandler struct {
	useCase portin.AccountUseCase
}

func NewAccountHandler(uc portin.AccountUseCase) *AccountHandler {
	return &AccountHandler{useCase: uc}
}

// Create godoc
// @Summary Create account
// @Description Creates a new bank account. Initial balance is zero; use the deposit endpoint to add funds.
// @Tags Accounts
// @Accept json
// @Produce json
// @Param account body createAccountRequest true "Account payload"
// @Success 201 {object} accountResponse
// @Failure 400 {object} ErrorResponse
// @Failure 409 {object} ErrorResponse
// @Failure 500 {object} ErrorResponse
// @Router /api/v1/accounts [post]
func (h *AccountHandler) Create(c *gin.Context) {
	var req createAccountRequest
	if !bind(c, &req) {
		return
	}
	acc, err := h.useCase.Create(c.Request.Context(), req.OwnerName, req.CPF)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toAccountResponse(acc))
}

// GetByID godoc
// @Summary Get account
// @Description Returns account details by ID
// @Tags Accounts
// @Produce json
// @Param id path string true "Account UUID"
// @Success 200 {object} accountResponse
// @Failure 404 {object} ErrorResponse
// @Router /api/v1/accounts/{id} [get]
func (h *AccountHandler) GetByID(c *gin.Context) {
	acc, err := h.useCase.GetByID(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAccountResponse(acc))
}

// GetBalance godoc
// @Summary Get account balance
// @Description Returns current balance in cents
// @Tags Accounts
// @Produce json
// @Param id path string true "Account UUID"
// @Success 200 {object} balanceResponse
// @Failure 404 {object} ErrorResponse
// @Router /api/v1/accounts/{id}/balance [get]
func (h *AccountHandler) GetBalance(c *gin.Context) {
	id := c.Param("id")
	balance, err := h.useCase.GetBalance(c.Request.Context(), id)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, balanceResponse{AccountID: id, BalanceCents: balance.Cents(), Balance: balance.String()})
}

// Deposit godoc
// @Summary Deposit to account
// @Description Adds funds to an account (simulation — no real banking involved)
// @Tags Accounts
// @Accept json
// @Produce json
// @Param id path string true "Account UUID"
// @Param body body depositRequest true "Deposit payload"
// @Success 200 {object} accountResponse
// @Failure 400 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /api/v1/accounts/{id}/deposit [post]
func (h *AccountHandler) Deposit(c *gin.Context) {
	var req depositRequest
	if !bind(c, &req) {
		return
	}
	acc, err := h.useCase.Deposit(c.Request.Context(), c.Param("id"), req.AmountCents)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAccountResponse(acc))
}

func toAccountResponse(acc *account.Account) accountResponse {
	return accountResponse{
		ID:           acc.ID,
		OwnerName:    acc.OwnerName,
		CPF:          acc.CPF.String(),
		BalanceCents: acc.Balance.Cents(),
		Status:       string(acc.Status),
		CreatedAt:    formatTime(acc.CreatedAt),
	}
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
