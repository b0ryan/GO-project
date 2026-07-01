package scheduler

import (
	"context"
	"time"

	"github.com/sirupsen/logrus"

	"bank-service/internal/service"
)

type Scheduler struct {
	creditService *service.CreditService
	interval      time.Duration
	log           *logrus.Logger
}

func New(creditService *service.CreditService, interval time.Duration, log *logrus.Logger) *Scheduler {
	return &Scheduler{
		creditService: creditService,
		interval:      interval,
		log:           log,
	}
}

func (s *Scheduler) Start(ctx context.Context) {
	s.log.Infof("Starting payment scheduler (interval: %s)", s.interval)
	s.run(ctx)

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			s.log.Info("Payment scheduler stopped")
			return
		case <-ticker.C:
			s.run(ctx)
		}
	}
}

func (s *Scheduler) run(ctx context.Context) {
	s.log.Info("Processing overdue credit payments")
	if err := s.creditService.ProcessOverduePayments(ctx); err != nil {
		s.log.WithError(err).Error("Failed to process overdue payments")
	}
}
