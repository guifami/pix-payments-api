package usecase

import (
	"context"

	portin "github.com/guifami/pix-payments-api/internal/application/ports/in"
	portout "github.com/guifami/pix-payments-api/internal/application/ports/out"
	"github.com/guifami/pix-payments-api/internal/domain/account"
	"github.com/guifami/pix-payments-api/internal/domain/pixkey"
	"github.com/guifami/pix-payments-api/internal/logger"

	"go.uber.org/zap"
)

type PixKeyService struct {
	db       portout.Transactor
	keys     portout.PixKeyRepository
	accounts portout.AccountRepository
}

func NewPixKeyService(
	db portout.Transactor,
	keys portout.PixKeyRepository,
	accounts portout.AccountRepository,
) portin.PixKeyUseCase {
	return &PixKeyService{db: db, keys: keys, accounts: accounts}
}

// Register locks the account, so that two requests at the same moment cannot pass the key limit.
func (s *PixKeyService) Register(ctx context.Context, accountID, keyType, keyValue string) (*pixkey.PixKey, error) {
	key, err := pixkey.NewPixKey(accountID, keyType, keyValue)
	if err != nil {
		return nil, err
	}

	err = s.db.WithinTransaction(ctx, func(ctx context.Context) error {
		locked, err := s.accounts.FindByIDsForUpdate(ctx, accountID)
		if err != nil {
			return err
		}
		owner := locked[accountID]
		if owner == nil {
			return account.ErrAccountNotFound
		}
		if !owner.IsActive() {
			return account.ErrAccountInactive
		}

		count, err := s.keys.CountByAccountID(ctx, accountID)
		if err != nil {
			return err
		}
		if count >= pixkey.MaxPerAccount {
			return pixkey.ErrKeyLimitReached
		}
		return s.keys.Create(ctx, key)
	})
	if err != nil {
		return nil, err
	}

	logger.FromContext(ctx).Info("pix key registered",
		zap.String("key_id", key.ID), zap.String("key_type", string(key.Type)))
	return key, nil
}

func (s *PixKeyService) GetByValue(ctx context.Context, keyValue string) (*pixkey.PixKey, error) {
	return s.keys.FindByValue(ctx, keyValue)
}

func (s *PixKeyService) Delete(ctx context.Context, keyValue, accountID string) error {
	key, err := s.keys.FindByValue(ctx, keyValue)
	if err != nil {
		return err
	}
	if !key.BelongsTo(accountID) {
		return pixkey.ErrUnauthorized
	}
	if err := s.keys.Delete(ctx, keyValue); err != nil {
		return err
	}

	logger.FromContext(ctx).Info("pix key deleted", zap.String("key_id", key.ID))
	return nil
}

func (s *PixKeyService) ListByAccount(ctx context.Context, accountID string) ([]pixkey.PixKey, error) {
	return s.keys.FindByAccountID(ctx, accountID)
}
