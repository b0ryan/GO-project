package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/sirupsen/logrus"

	"bank-service/internal/config"
	"bank-service/internal/crypto"
	smtpclient "bank-service/internal/integration/smtp"
	"bank-service/internal/models"
	"bank-service/internal/repository"
)

type CardService struct {
	cards        *repository.CardRepository
	accounts     *repository.AccountRepository
	transactions *repository.TransactionRepository
	users        *repository.UserRepository
	pgpKey       string
	hmacSecret   []byte
	smtp         *smtpclient.Client
	log          *logrus.Logger
}

func NewCardService(
	cards *repository.CardRepository,
	accounts *repository.AccountRepository,
	transactions *repository.TransactionRepository,
	users *repository.UserRepository,
	cfg *config.Config,
	smtp *smtpclient.Client,
	log *logrus.Logger,
) *CardService {
	return &CardService{
		cards:        cards,
		accounts:     accounts,
		transactions: transactions,
		users:        users,
		pgpKey:       cfg.PGPPassphrase,
		hmacSecret:   []byte(cfg.HMACSecret),
		smtp:         smtp,
		log:          log,
	}
}

func (s *CardService) IssueCard(ctx context.Context, userID, accountID int) (*models.Card, error) {
	acc, err := s.accounts.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if acc.UserID != userID {
		return nil, ErrUnauthorized
	}

	number, err := crypto.GenerateCardNumber()
	if err != nil {
		return nil, err
	}
	if !crypto.ValidateLuhn(number) {
		return nil, errors.New("generated invalid card number")
	}

	cvv, err := crypto.GenerateCVV()
	if err != nil {
		return nil, err
	}
	expiry := crypto.GenerateExpiry()

	encNumber, err := crypto.EncryptPGP(number, s.pgpKey)
	if err != nil {
		return nil, err
	}
	encExpiry, err := crypto.EncryptPGP(expiry, s.pgpKey)
	if err != nil {
		return nil, err
	}
	cvvHash, err := crypto.HashCVV(cvv)
	if err != nil {
		return nil, err
	}

	hmacVal := crypto.ComputeHMAC(number+expiry, s.hmacSecret)

	cardDB := &models.CardDB{
		UserID:          userID,
		AccountID:       accountID,
		EncryptedNumber: encNumber,
		EncryptedExpiry: encExpiry,
		CVVHash:         cvvHash,
		HMAC:            hmacVal,
	}

	created, err := s.cards.Create(ctx, cardDB)
	if err != nil {
		return nil, err
	}

	s.log.WithFields(logrus.Fields{"user_id": userID, "card_id": created.ID}).Info("card issued")

	return &models.Card{
		ID:        created.ID,
		UserID:    created.UserID,
		AccountID: created.AccountID,
		Number:    maskCardNumber(number),
		Expiry:    expiry,
		CVV:       cvv,
		CreatedAt: created.CreatedAt,
	}, nil
}

func (s *CardService) GetUserCards(ctx context.Context, userID int) ([]models.Card, error) {
	cardsDB, err := s.cards.GetByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	var cards []models.Card
	for _, c := range cardsDB {
		number, err := crypto.DecryptPGP(c.EncryptedNumber, s.pgpKey)
		if err != nil {
			return nil, err
		}
		expiry, err := crypto.DecryptPGP(c.EncryptedExpiry, s.pgpKey)
		if err != nil {
			return nil, err
		}
		if crypto.ComputeHMAC(number+expiry, s.hmacSecret) != c.HMAC {
			return nil, ErrHMACMismatch
		}
		cards = append(cards, models.Card{
			ID:        c.ID,
			UserID:    c.UserID,
			AccountID: c.AccountID,
			Number:    maskCardNumber(number),
			Expiry:    expiry,
			CreatedAt: c.CreatedAt,
		})
	}
	return cards, nil
}

func (s *CardService) GetCard(ctx context.Context, userID, cardID int) (*models.Card, error) {
	c, err := s.cards.GetByID(ctx, cardID)
	if err != nil {
		return nil, err
	}
	if c.UserID != userID {
		return nil, ErrUnauthorized
	}

	number, err := crypto.DecryptPGP(c.EncryptedNumber, s.pgpKey)
	if err != nil {
		return nil, err
	}
	expiry, err := crypto.DecryptPGP(c.EncryptedExpiry, s.pgpKey)
	if err != nil {
		return nil, err
	}
	if crypto.ComputeHMAC(number+expiry, s.hmacSecret) != c.HMAC {
		return nil, ErrHMACMismatch
	}

	return &models.Card{
		ID:        c.ID,
		UserID:    c.UserID,
		AccountID: c.AccountID,
		Number:    number,
		Expiry:    expiry,
		CreatedAt: c.CreatedAt,
	}, nil
}

func (s *CardService) Pay(ctx context.Context, userID, cardID int, req *models.CardPaymentRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}

	c, err := s.cards.GetByID(ctx, cardID)
	if err != nil {
		return err
	}
	if c.UserID != userID {
		return ErrUnauthorized
	}

	if err := crypto.CheckCVV(c.CVVHash, req.CVV); err != nil {
		return fmt.Errorf("invalid CVV")
	}

	number, err := crypto.DecryptPGP(c.EncryptedNumber, s.pgpKey)
	if err != nil {
		return err
	}
	expiry, err := crypto.DecryptPGP(c.EncryptedExpiry, s.pgpKey)
	if err != nil {
		return err
	}
	if crypto.ComputeHMAC(number+expiry, s.hmacSecret) != c.HMAC {
		return ErrHMACMismatch
	}

	tx, err := s.accounts.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := s.accounts.UpdateBalanceTx(ctx, tx, c.AccountID, -req.Amount); err != nil {
		return err
	}

	t := &models.Transaction{
		AccountID:   c.AccountID,
		Type:        models.TxCardPayment,
		Amount:      req.Amount,
		Description: fmt.Sprintf("Card payment via card %d", cardID),
	}
	if err := s.transactions.CreateTx(ctx, tx, t); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	user, err := s.users.GetByID(ctx, userID)
	if err == nil {
		_ = s.smtp.SendPaymentNotification(user.Email, req.Amount)
	}
	s.log.WithFields(logrus.Fields{"card_id": cardID, "amount": req.Amount}).Info("card payment completed")
	return nil
}

func maskCardNumber(number string) string {
	if len(number) < 4 {
		return "****"
	}
	return "**** **** **** " + number[len(number)-4:]
}
