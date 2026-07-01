package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/sirupsen/logrus"

	"bank-service/internal/config"
	"bank-service/internal/database"
	"bank-service/internal/handler"
	"bank-service/internal/integration/cbr"
	smtpclient "bank-service/internal/integration/smtp"
	"bank-service/internal/repository"
	"bank-service/internal/router"
	"bank-service/internal/scheduler"
	"bank-service/internal/service"
)

func main() {
	_ = godotenv.Load()

	cfg := config.Load()

	log := logrus.New()
	level, err := logrus.ParseLevel(cfg.LogLevel)
	if err != nil {
		level = logrus.InfoLevel
	}
	log.SetLevel(level)
	log.SetFormatter(&logrus.JSONFormatter{})

	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		log.WithError(err).Fatal("failed to connect to database")
	}
	defer db.Close()

	repos := &service.Repositories{
		User:            repository.NewUserRepository(db),
		Account:         repository.NewAccountRepository(db),
		Transaction:     repository.NewTransactionRepository(db),
		Card:            repository.NewCardRepository(db),
		Credit:          repository.NewCreditRepository(db),
		PaymentSchedule: repository.NewPaymentScheduleRepository(db),
	}

	cbrClient := cbr.NewClient(cfg.BankMarginPercent)
	smtpClient := smtpclient.NewClient(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUser, cfg.SMTPPass, log)

	services := service.NewServices(cfg, repos, cbrClient, smtpClient, log)
	h := handler.NewHandler(services, log)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sched := scheduler.New(services.Credit, cfg.SchedulerInterval, log)
	go sched.Start(ctx)

	srv := &http.Server{
		Addr:         ":" + cfg.ServerPort,
		Handler:      router.New(h, cfg.JWTSecret, log),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Infof("Server starting on port %s", cfg.ServerPort)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.WithError(err).Fatal("server error")
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info("Shutting down server...")
	cancel()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.WithError(err).Fatal("server shutdown error")
	}
}
