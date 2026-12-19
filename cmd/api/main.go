package main

// @title           PIX Payments API
// @version         2.0
// @description     Contas, chaves e pagamentos PIX, com processamento assíncrono pelo Kafka
// @host            localhost:8000
// @BasePath        /

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/guifami/pix-payments-api/docs"
	"github.com/guifami/pix-payments-api/internal/adapters/events"
	"github.com/guifami/pix-payments-api/internal/adapters/in/httpadapter"
	kafkain "github.com/guifami/pix-payments-api/internal/adapters/in/kafka"
	kafkaout "github.com/guifami/pix-payments-api/internal/adapters/out/kafka"
	"github.com/guifami/pix-payments-api/internal/adapters/out/postgres"
	"github.com/guifami/pix-payments-api/internal/application/usecase"
	"github.com/guifami/pix-payments-api/internal/infrastructure/config"
	"github.com/guifami/pix-payments-api/internal/infrastructure/database"
	infrakafka "github.com/guifami/pix-payments-api/internal/infrastructure/kafka"

	"github.com/joho/godotenv"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

const (
	relayInterval   = 200 * time.Millisecond
	consumerBackoff = 500 * time.Millisecond
	shutdownTimeout = 10 * time.Second
)

func main() {
	_ = godotenv.Load() // The file is optional. In Docker the settings come from the environment.

	log := zap.Must(zap.NewProduction())
	zap.ReplaceGlobals(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	err := run(ctx)
	stop()
	if err != nil {
		log.Error("application stopped", zap.Error(err))
	}
	_ = log.Sync()
	if err != nil {
		os.Exit(1)
	}
}

// run puts the parts together and works until the context is canceled.
func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx, cfg)
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer pool.Close()
	if err := infrakafka.EnsureTopics(ctx, cfg.KafkaBroker, events.Topics); err != nil {
		return err
	}

	db := postgres.NewDB(pool)
	accounts, keys := postgres.NewAccountRepository(db), postgres.NewPixKeyRepository(db)
	payments, outbox := postgres.NewTransactionRepository(db), postgres.NewOutbox(db)

	paymentUC := usecase.NewPaymentService(db, payments, accounts, keys, outbox)
	router, err := httpadapter.NewRouter(
		httpadapter.RouterConfig{APIKeys: cfg.APIKeys, AllowedOrigins: cfg.AllowedOrigins, RateLimitRPS: cfg.RateLimitRPS},
		usecase.NewAccountService(db, accounts), usecase.NewPixKeyService(db, keys, accounts), paymentUC, pool,
	)
	if err != nil {
		return err
	}
	server := &http.Server{Addr: ":" + cfg.AppPort, Handler: router, ReadHeaderTimeout: 5 * time.Second}

	group, ctx := errgroup.WithContext(ctx)

	writer := kafkaout.NewWriter(cfg.KafkaBroker)
	defer writer.Close()
	group.Go(func() error {
		kafkaout.NewRelay(outbox, writer, relayInterval).Run(ctx)
		return nil
	})

	consume := func(topic, groupID string, handle kafkain.Handler) {
		group.Go(func() error {
			reader := infrakafka.NewReader(cfg.KafkaBroker, topic, groupID)
			defer reader.Close()
			kafkain.NewConsumer(reader, handle, consumerBackoff).Run(ctx)
			return nil
		})
	}
	consume(events.TopicPaymentInitiated, cfg.KafkaGroupID, kafkain.ProcessPayment(paymentUC))
	consume(events.TopicPaymentCompleted, cfg.KafkaGroupID+"-logger", kafkain.LogResult)
	consume(events.TopicPaymentFailed, cfg.KafkaGroupID+"-logger", kafkain.LogResult)

	group.Go(func() error {
		zap.L().Info("listening", zap.String("port", cfg.AppPort))
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	group.Go(func() error {
		<-ctx.Done()
		// The parent is already canceled, and the open requests still need time to finish.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		return server.Shutdown(ctx)
	})
	return group.Wait()
}
