package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sirupsen/logrus"

	"bank-service/internal/config"
	"bank-service/internal/crypto"
	"bank-service/internal/integration/cbr"
	smtpclient "bank-service/internal/integration/smtp"
	"bank-service/internal/models"
	"bank-service/internal/repository"
)

var (
	ErrUnauthorized   = errors.New("unauthorized access")
	ErrInvalidAmount  = errors.New("amount must be positive")
	ErrInvalidTerm    = errors.New("term must be positive")
	ErrInvalidDays    = errors.New("prediction days must be between 1 and 365")
	ErrHMACMismatch   = errors.New("card data integrity check failed")
)

type Services struct {
	Auth      *AuthService
	Account   *AccountService
	Card      *CardService
	Credit    *CreditService
	Analytics *AnalyticsService
}

func NewServices(
	cfg *config.Config,
	repos *Repositories,
	cbrClient *cbr.Client,
	smtpClient *smtpclient.Client,
	log *logrus.Logger,
) *Services {
	return &Services{
		Auth:      NewAuthService(repos.User, cfg.JWTSecret, log),
		Account:   NewAccountService(repos.Account, repos.Transaction, log),
		Card:      NewCardService(repos.Card, repos.Account, repos.Transaction, repos.User, cfg, smtpClient, log),
		Credit:    NewCreditService(repos.Credit, repos.PaymentSchedule, repos.Account, repos.Transaction, repos.User, cbrClient, smtpClient, log),
		Analytics: NewAnalyticsService(repos.Transaction, repos.Credit, repos.Account, repos.PaymentSchedule, cfg.MaxPredictDays, log),
	}
}

type Repositories struct {
	User            *repository.UserRepository
	Account         *repository.AccountRepository
	Transaction     *repository.TransactionRepository
	Card            *repository.CardRepository
	Credit          *repository.CreditRepository
	PaymentSchedule *repository.PaymentScheduleRepository
}

type AuthService struct {
	users     *repository.UserRepository
	jwtSecret string
	log       *logrus.Logger
}

func NewAuthService(users *repository.UserRepository, jwtSecret string, log *logrus.Logger) *AuthService {
	return &AuthService{users: users, jwtSecret: jwtSecret, log: log}
}

func (s *AuthService) Register(ctx context.Context, req *models.RegisterRequest) (*models.AuthResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}

	hash, err := crypto.HashPassword(req.Password)
	if err != nil {
		return nil, err
	}

	user, err := s.users.Create(ctx, req.Username, req.Email, hash)
	if err != nil {
		if errors.Is(err, repository.ErrDuplicate) {
			return nil, fmt.Errorf("email or username already exists")
		}
		return nil, err
	}

	s.log.WithFields(logrus.Fields{"user_id": user.ID, "email": user.Email}).Info("user registered")

	token, err := s.generateToken(user.ID)
	if err != nil {
		return nil, err
	}

	return &models.AuthResponse{Token: token, User: *user}, nil
}

func (s *AuthService) Login(ctx context.Context, req *models.LoginRequest) (*models.AuthResponse, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}

	user, err := s.users.GetByEmail(ctx, req.Email)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("invalid credentials")
		}
		return nil, err
	}

	if err := crypto.CheckPassword(user.PasswordHash, req.Password); err != nil {
		return nil, fmt.Errorf("invalid credentials")
	}

	token, err := s.generateToken(user.ID)
	if err != nil {
		return nil, err
	}

	user.PasswordHash = ""
	s.log.WithField("user_id", user.ID).Info("user logged in")
	return &models.AuthResponse{Token: token, User: *user}, nil
}

func (s *AuthService) generateToken(userID int) (string, error) {
	claims := jwt.RegisteredClaims{
		Subject:   fmt.Sprintf("%d", userID),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
		IssuedAt:  jwt.NewNumericDate(time.Now()),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(s.jwtSecret))
}

type AccountService struct {
	accounts     *repository.AccountRepository
	transactions *repository.TransactionRepository
	log          *logrus.Logger
}

func NewAccountService(accounts *repository.AccountRepository, transactions *repository.TransactionRepository, log *logrus.Logger) *AccountService {
	return &AccountService{accounts: accounts, transactions: transactions, log: log}
}

func (s *AccountService) CreateAccount(ctx context.Context, userID int) (*models.Account, error) {
	acc, err := s.accounts.Create(ctx, userID)
	if err != nil {
		return nil, err
	}
	s.log.WithFields(logrus.Fields{"user_id": userID, "account_id": acc.ID}).Info("account created")
	return acc, nil
}

func (s *AccountService) GetUserAccounts(ctx context.Context, userID int) ([]models.Account, error) {
	return s.accounts.GetByUserID(ctx, userID)
}

func (s *AccountService) GetAccount(ctx context.Context, userID, accountID int) (*models.Account, error) {
	acc, err := s.accounts.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if acc.UserID != userID {
		return nil, ErrUnauthorized
	}
	return acc, nil
}

func (s *AccountService) Deposit(ctx context.Context, userID, accountID int, req *models.DepositRequest) (*models.Account, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if err := s.checkOwnership(ctx, userID, accountID); err != nil {
		return nil, err
	}

	tx, err := s.accounts.BeginTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if err := s.accounts.UpdateBalanceTx(ctx, tx, accountID, req.Amount); err != nil {
		return nil, err
	}

	t := &models.Transaction{
		AccountID:   accountID,
		Type:        models.TxDeposit,
		Amount:      req.Amount,
		Description: "Balance deposit",
	}
	if err := s.transactions.CreateTx(ctx, tx, t); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.log.WithFields(logrus.Fields{"account_id": accountID, "amount": req.Amount}).Info("account deposited")
	return s.accounts.GetByID(ctx, accountID)
}

func (s *AccountService) Withdraw(ctx context.Context, userID, accountID int, req *models.WithdrawRequest) (*models.Account, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if err := s.checkOwnership(ctx, userID, accountID); err != nil {
		return nil, err
	}

	tx, err := s.accounts.BeginTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if err := s.accounts.UpdateBalanceTx(ctx, tx, accountID, -req.Amount); err != nil {
		return nil, err
	}

	t := &models.Transaction{
		AccountID:   accountID,
		Type:        models.TxWithdraw,
		Amount:      req.Amount,
		Description: "Balance withdrawal",
	}
	if err := s.transactions.CreateTx(ctx, tx, t); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.log.WithFields(logrus.Fields{"account_id": accountID, "amount": req.Amount}).Info("account withdrawn")
	return s.accounts.GetByID(ctx, accountID)
}

func (s *AccountService) Transfer(ctx context.Context, userID int, req *models.TransferRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}

	from, err := s.accounts.GetByID(ctx, req.FromAccountID)
	if err != nil {
		return err
	}
	if from.UserID != userID {
		return ErrUnauthorized
	}

	to, err := s.accounts.GetByID(ctx, req.ToAccountID)
	if err != nil {
		return err
	}

	tx, err := s.accounts.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := s.accounts.UpdateBalanceTx(ctx, tx, req.FromAccountID, -req.Amount); err != nil {
		return err
	}
	if err := s.accounts.UpdateBalanceTx(ctx, tx, req.ToAccountID, req.Amount); err != nil {
		return err
	}

	relatedFrom := req.ToAccountID
	relatedTo := req.FromAccountID

	outTx := &models.Transaction{
		AccountID:        req.FromAccountID,
		Type:             models.TxTransferOut,
		Amount:           req.Amount,
		Description:      fmt.Sprintf("Transfer to account %d", req.ToAccountID),
		RelatedAccountID: &relatedFrom,
	}
	if err := s.transactions.CreateTx(ctx, tx, outTx); err != nil {
		return err
	}

	inTx := &models.Transaction{
		AccountID:        req.ToAccountID,
		Type:             models.TxTransferIn,
		Amount:           req.Amount,
		Description:      fmt.Sprintf("Transfer from account %d", req.FromAccountID),
		RelatedAccountID: &relatedTo,
	}
	if err := s.transactions.CreateTx(ctx, tx, inTx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	s.log.WithFields(logrus.Fields{
		"from": req.FromAccountID, "to": req.ToAccountID, "amount": req.Amount,
	}).Info("transfer completed")
	_ = to
	return nil
}

func (s *AccountService) checkOwnership(ctx context.Context, userID, accountID int) error {
	acc, err := s.accounts.GetByID(ctx, accountID)
	if err != nil {
		return err
	}
	if acc.UserID != userID {
		return ErrUnauthorized
	}
	return nil
}
