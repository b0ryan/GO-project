package service

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/sirupsen/logrus"

	"bank-service/internal/integration/cbr"
	smtpclient "bank-service/internal/integration/smtp"
	"bank-service/internal/models"
	"bank-service/internal/repository"
)

const penaltyRate = 0.10

type CreditService struct {
	credits      *repository.CreditRepository
	schedules    *repository.PaymentScheduleRepository
	accounts     *repository.AccountRepository
	transactions *repository.TransactionRepository
	users        *repository.UserRepository
	cbr          *cbr.Client
	smtp         *smtpclient.Client
	log          *logrus.Logger
}

func NewCreditService(
	credits *repository.CreditRepository,
	schedules *repository.PaymentScheduleRepository,
	accounts *repository.AccountRepository,
	transactions *repository.TransactionRepository,
	users *repository.UserRepository,
	cbrClient *cbr.Client,
	smtp *smtpclient.Client,
	log *logrus.Logger,
) *CreditService {
	return &CreditService{
		credits:      credits,
		schedules:    schedules,
		accounts:     accounts,
		transactions: transactions,
		users:        users,
		cbr:          cbrClient,
		smtp:         smtp,
		log:          log,
	}
}

func (s *CreditService) GetKeyRate() (float64, error) {
	return s.cbr.GetKeyRate()
}

func (s *CreditService) ApplyCredit(ctx context.Context, userID int, req *models.CreditRequest) (*models.Credit, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}

	acc, err := s.accounts.GetByID(ctx, req.AccountID)
	if err != nil {
		return nil, err
	}
	if acc.UserID != userID {
		return nil, ErrUnauthorized
	}

	annualRate, err := s.cbr.GetKeyRate()
	if err != nil {
		s.log.WithError(err).Warn("CBR rate fetch failed, using default 20%")
		annualRate = 20.0
	}

	monthlyRate := annualRate / 100 / 12
	monthlyPayment := annuityPayment(req.Principal, monthlyRate, req.TermMonths)

	credit := &models.Credit{
		UserID:           userID,
		AccountID:        req.AccountID,
		Principal:        req.Principal,
		InterestRate:     annualRate,
		TermMonths:       req.TermMonths,
		MonthlyPayment:   monthlyPayment,
		RemainingBalance: req.Principal,
		Status:           "active",
	}

	tx, err := s.accounts.BeginTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if err := s.credits.CreateTx(ctx, tx, credit); err != nil {
		return nil, err
	}

	if err := s.accounts.UpdateBalanceTx(ctx, tx, req.AccountID, req.Principal); err != nil {
		return nil, err
	}

	issueTx := &models.Transaction{
		AccountID:   req.AccountID,
		Type:        models.TxCreditIssue,
		Amount:      req.Principal,
		Description: fmt.Sprintf("Credit #%d issued", credit.ID),
	}
	if err := s.transactions.CreateTx(ctx, tx, issueTx); err != nil {
		return nil, err
	}

	schedules := buildSchedule(credit.ID, monthlyPayment, req.TermMonths)
	if err := s.schedules.CreateBatchTx(ctx, tx, schedules); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.log.WithFields(logrus.Fields{"credit_id": credit.ID, "principal": req.Principal}).Info("credit issued")
	return credit, nil
}

func (s *CreditService) GetUserCredits(ctx context.Context, userID int) ([]models.Credit, error) {
	return s.credits.GetByUserID(ctx, userID)
}

func (s *CreditService) GetSchedule(ctx context.Context, userID, creditID int) ([]models.PaymentSchedule, error) {
	credit, err := s.credits.GetByID(ctx, creditID)
	if err != nil {
		return nil, err
	}
	if credit.UserID != userID {
		return nil, ErrUnauthorized
	}
	return s.schedules.GetByCreditID(ctx, creditID)
}

func (s *CreditService) ProcessOverduePayments(ctx context.Context) error {
	overdue, err := s.schedules.GetOverduePending(ctx)
	if err != nil {
		return err
	}

	for _, ps := range overdue {
		if err := s.processPayment(ctx, ps); err != nil {
			s.log.WithError(err).WithField("schedule_id", ps.ID).Error("failed to process payment")
		}
	}
	return nil
}

func (s *CreditService) processPayment(ctx context.Context, ps models.PaymentSchedule) error {
	credit, err := s.credits.GetByID(ctx, ps.CreditID)
	if err != nil {
		return err
	}

	totalDue := ps.Amount + ps.Penalty
	acc, err := s.accounts.GetByID(ctx, credit.AccountID)
	if err != nil {
		return err
	}

	tx, err := s.accounts.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if acc.Balance >= totalDue {
		if err := s.accounts.UpdateBalanceTx(ctx, tx, credit.AccountID, -totalDue); err != nil {
			return err
		}

		payTx := &models.Transaction{
			AccountID:   credit.AccountID,
			Type:        models.TxCreditPay,
			Amount:      totalDue,
			Description: fmt.Sprintf("Credit payment #%d", ps.ID),
		}
		if err := s.transactions.CreateTx(ctx, tx, payTx); err != nil {
			return err
		}

		if err := s.schedules.MarkPaidTx(ctx, tx, ps.ID); err != nil {
			return err
		}

		newRemaining := credit.RemainingBalance - ps.Amount
		if newRemaining < 0 {
			newRemaining = 0
		}
		status := "active"
		if newRemaining <= 0 {
			status = "paid"
			newRemaining = 0
		}
		if err := s.credits.UpdateRemainingBalanceTx(ctx, tx, credit.ID, newRemaining, status); err != nil {
			return err
		}

		if err := tx.Commit(); err != nil {
			return err
		}

		user, err := s.users.GetByID(ctx, credit.UserID)
		if err == nil {
			_ = s.smtp.SendPaymentNotification(user.Email, totalDue)
		}
		return nil
	}

	penalty := ps.Amount * penaltyRate
	if err := s.schedules.ApplyPenaltyTx(ctx, tx, ps.ID, penalty); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	user, err := s.users.GetByID(ctx, credit.UserID)
	if err == nil {
		_ = s.smtp.SendOverdueNotification(user.Email, ps.Amount, penalty)
	}
	return nil
}

func annuityPayment(principal, monthlyRate float64, termMonths int) float64 {
	if monthlyRate == 0 {
		return principal / float64(termMonths)
	}
	factor := math.Pow(1+monthlyRate, float64(termMonths))
	return principal * monthlyRate * factor / (factor - 1)
}

func buildSchedule(creditID int, monthlyPayment float64, termMonths int) []models.PaymentSchedule {
	schedules := make([]models.PaymentSchedule, termMonths)
	now := time.Now()
	for i := 0; i < termMonths; i++ {
		schedules[i] = models.PaymentSchedule{
			CreditID: creditID,
			DueDate:  now.AddDate(0, i+1, 0),
			Amount:   math.Round(monthlyPayment*100) / 100,
			Status:   "pending",
		}
	}
	return schedules
}

type AnalyticsService struct {
	transactions *repository.TransactionRepository
	credits      *repository.CreditRepository
	accounts     *repository.AccountRepository
	schedules    *repository.PaymentScheduleRepository
	maxDays      int
	log          *logrus.Logger
}

func NewAnalyticsService(
	transactions *repository.TransactionRepository,
	credits *repository.CreditRepository,
	accounts *repository.AccountRepository,
	schedules *repository.PaymentScheduleRepository,
	maxDays int,
	log *logrus.Logger,
) *AnalyticsService {
	return &AnalyticsService{
		transactions: transactions,
		credits:      credits,
		accounts:     accounts,
		schedules:    schedules,
		maxDays:      maxDays,
		log:          log,
	}
}

func (s *AnalyticsService) GetAnalytics(ctx context.Context, userID int) (*models.AnalyticsResponse, error) {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	end := start.AddDate(0, 1, 0)

	txs, err := s.transactions.GetMonthlyByUserID(ctx, userID, start.Format(time.RFC3339), end.Format(time.RFC3339))
	if err != nil {
		return nil, err
	}

	var income, expenses float64
	for _, t := range txs {
		switch t.Type {
		case models.TxDeposit, models.TxTransferIn, models.TxCreditIssue:
			income += t.Amount
		case models.TxWithdraw, models.TxTransferOut, models.TxCardPayment, models.TxCreditPay:
			expenses += t.Amount
		}
	}

	userCredits, err := s.credits.GetByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	var activeCredits int
	var totalMonthly float64
	var totalRemaining float64
	for _, c := range userCredits {
		if c.Status == "active" {
			activeCredits++
			totalMonthly += c.MonthlyPayment
			totalRemaining += c.RemainingBalance
		}
	}

	accounts, err := s.accounts.GetByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	var totalBalance float64
	for _, a := range accounts {
		totalBalance += a.Balance
	}

	creditLoad := 0.0
	if totalBalance > 0 {
		creditLoad = totalRemaining / totalBalance * 100
	}

	return &models.AnalyticsResponse{
		MonthlyIncome:       math.Round(income*100) / 100,
		MonthlyExpenses:     math.Round(expenses*100) / 100,
		CreditLoad:          math.Round(creditLoad*100) / 100,
		ActiveCredits:       activeCredits,
		TotalMonthlyPayment: math.Round(totalMonthly*100) / 100,
	}, nil
}

func (s *AnalyticsService) PredictBalance(ctx context.Context, userID, accountID, days int) (*models.BalancePrediction, error) {
	if days < 1 || days > s.maxDays {
		return nil, ErrInvalidDays
	}

	acc, err := s.accounts.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if acc.UserID != userID {
		return nil, ErrUnauthorized
	}

	until := time.Now().AddDate(0, 0, days).Format("2006-01-02")
	upcoming, err := s.schedules.GetUpcomingByAccountID(ctx, accountID, until)
	if err != nil {
		return nil, err
	}

	paymentsByDate := make(map[string]float64)
	for _, p := range upcoming {
		key := p.DueDate.Format("2006-01-02")
		paymentsByDate[key] += p.Amount
	}

	balance := acc.Balance
	now := time.Now()
	predictions := make([]models.DailyBalance, days+1)

	for i := 0; i <= days; i++ {
		date := now.AddDate(0, 0, i)
		dateKey := date.Format("2006-01-02")
		if payment, ok := paymentsByDate[dateKey]; ok {
			balance -= payment
			if balance < 0 {
				balance = 0
			}
		}
		predictions[i] = models.DailyBalance{
			Date:    dateKey,
			Balance: math.Round(balance*100) / 100,
		}
	}

	return &models.BalancePrediction{
		AccountID:   accountID,
		Days:        days,
		Predictions: predictions,
	}, nil
}
