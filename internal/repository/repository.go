package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"bank-service/internal/models"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrDuplicate     = errors.New("duplicate entry")
	ErrInsufficient  = errors.New("insufficient funds")
)

type UserRepository struct {
	db *sql.DB
}

func NewUserRepository(db *sql.DB) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) Create(ctx context.Context, username, email, passwordHash string) (*models.User, error) {
	user := &models.User{}
	err := r.db.QueryRowContext(ctx,
		`INSERT INTO users (username, email, password_hash) VALUES ($1, $2, $3)
		 RETURNING id, username, email, created_at`,
		username, email, passwordHash,
	).Scan(&user.ID, &user.Username, &user.Email, &user.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrDuplicate
		}
		return nil, err
	}
	return user, nil
}

func (r *UserRepository) GetByEmail(ctx context.Context, email string) (*models.User, error) {
	user := &models.User{}
	err := r.db.QueryRowContext(ctx,
		`SELECT id, username, email, password_hash, created_at FROM users WHERE email = $1`,
		email,
	).Scan(&user.ID, &user.Username, &user.Email, &user.PasswordHash, &user.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return user, nil
}

func (r *UserRepository) GetByID(ctx context.Context, id int) (*models.User, error) {
	user := &models.User{}
	err := r.db.QueryRowContext(ctx,
		`SELECT id, username, email, created_at FROM users WHERE id = $1`,
		id,
	).Scan(&user.ID, &user.Username, &user.Email, &user.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return user, nil
}

type AccountRepository struct {
	db *sql.DB
}

func NewAccountRepository(db *sql.DB) *AccountRepository {
	return &AccountRepository{db: db}
}

func (r *AccountRepository) Create(ctx context.Context, userID int) (*models.Account, error) {
	acc := &models.Account{}
	err := r.db.QueryRowContext(ctx,
		`INSERT INTO accounts (user_id, currency) VALUES ($1, 'RUB')
		 RETURNING id, user_id, balance, currency, created_at`,
		userID,
	).Scan(&acc.ID, &acc.UserID, &acc.Balance, &acc.Currency, &acc.CreatedAt)
	if err != nil {
		return nil, err
	}
	return acc, nil
}

func (r *AccountRepository) GetByID(ctx context.Context, id int) (*models.Account, error) {
	acc := &models.Account{}
	err := r.db.QueryRowContext(ctx,
		`SELECT id, user_id, balance, currency, created_at FROM accounts WHERE id = $1`,
		id,
	).Scan(&acc.ID, &acc.UserID, &acc.Balance, &acc.Currency, &acc.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return acc, nil
}

func (r *AccountRepository) GetByUserID(ctx context.Context, userID int) ([]models.Account, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, user_id, balance, currency, created_at FROM accounts WHERE user_id = $1 ORDER BY id`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var accounts []models.Account
	for rows.Next() {
		var acc models.Account
		if err := rows.Scan(&acc.ID, &acc.UserID, &acc.Balance, &acc.Currency, &acc.CreatedAt); err != nil {
			return nil, err
		}
		accounts = append(accounts, acc)
	}
	return accounts, rows.Err()
}

func (r *AccountRepository) UpdateBalanceTx(ctx context.Context, tx *sql.Tx, accountID int, delta float64) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE accounts SET balance = balance + $1 WHERE id = $2 AND balance + $1 >= 0`,
		delta, accountID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var balance float64
		err := tx.QueryRowContext(ctx, `SELECT balance FROM accounts WHERE id = $1`, accountID).Scan(&balance)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return ErrInsufficient
	}
	return nil
}

func (r *AccountRepository) BeginTx(ctx context.Context) (*sql.Tx, error) {
	return r.db.BeginTx(ctx, nil)
}

type TransactionRepository struct {
	db *sql.DB
}

func NewTransactionRepository(db *sql.DB) *TransactionRepository {
	return &TransactionRepository{db: db}
}

func (r *TransactionRepository) CreateTx(ctx context.Context, tx *sql.Tx, t *models.Transaction) error {
	return tx.QueryRowContext(ctx,
		`INSERT INTO transactions (account_id, type, amount, description, related_account_id)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, created_at`,
		t.AccountID, t.Type, t.Amount, t.Description, t.RelatedAccountID,
	).Scan(&t.ID, &t.CreatedAt)
}

func (r *TransactionRepository) GetByAccountID(ctx context.Context, accountID int, since, until string) ([]models.Transaction, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, account_id, type, amount, description, related_account_id, created_at
		 FROM transactions WHERE account_id = $1 AND created_at >= $2 AND created_at < $3
		 ORDER BY created_at DESC`,
		accountID, since, until,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var txs []models.Transaction
	for rows.Next() {
		var t models.Transaction
		var related sql.NullInt64
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Type, &t.Amount, &t.Description, &related, &t.CreatedAt); err != nil {
			return nil, err
		}
		if related.Valid {
			v := int(related.Int64)
			t.RelatedAccountID = &v
		}
		txs = append(txs, t)
	}
	return txs, rows.Err()
}

func (r *TransactionRepository) GetMonthlyByUserID(ctx context.Context, userID int, since, until string) ([]models.Transaction, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT t.id, t.account_id, t.type, t.amount, t.description, t.related_account_id, t.created_at
		 FROM transactions t
		 JOIN accounts a ON a.id = t.account_id
		 WHERE a.user_id = $1 AND t.created_at >= $2 AND t.created_at < $3
		 ORDER BY t.created_at DESC`,
		userID, since, until,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var txs []models.Transaction
	for rows.Next() {
		var t models.Transaction
		var related sql.NullInt64
		if err := rows.Scan(&t.ID, &t.AccountID, &t.Type, &t.Amount, &t.Description, &related, &t.CreatedAt); err != nil {
			return nil, err
		}
		if related.Valid {
			v := int(related.Int64)
			t.RelatedAccountID = &v
		}
		txs = append(txs, t)
	}
	return txs, rows.Err()
}

type CardRepository struct {
	db *sql.DB
}

func NewCardRepository(db *sql.DB) *CardRepository {
	return &CardRepository{db: db}
}

func (r *CardRepository) Create(ctx context.Context, card *models.CardDB) (*models.CardDB, error) {
	err := r.db.QueryRowContext(ctx,
		`INSERT INTO cards (user_id, account_id, encrypted_number, encrypted_expiry, cvv_hash, hmac)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 RETURNING id, created_at`,
		card.UserID, card.AccountID, card.EncryptedNumber, card.EncryptedExpiry, card.CVVHash, card.HMAC,
	).Scan(&card.ID, &card.CreatedAt)
	if err != nil {
		return nil, err
	}
	return card, nil
}

func (r *CardRepository) GetByID(ctx context.Context, id int) (*models.CardDB, error) {
	card := &models.CardDB{}
	err := r.db.QueryRowContext(ctx,
		`SELECT id, user_id, account_id, encrypted_number, encrypted_expiry, cvv_hash, hmac, created_at
		 FROM cards WHERE id = $1`,
		id,
	).Scan(&card.ID, &card.UserID, &card.AccountID, &card.EncryptedNumber, &card.EncryptedExpiry,
		&card.CVVHash, &card.HMAC, &card.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return card, nil
}

func (r *CardRepository) GetByUserID(ctx context.Context, userID int) ([]models.CardDB, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, user_id, account_id, encrypted_number, encrypted_expiry, cvv_hash, hmac, created_at
		 FROM cards WHERE user_id = $1 ORDER BY id`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cards []models.CardDB
	for rows.Next() {
		var c models.CardDB
		if err := rows.Scan(&c.ID, &c.UserID, &c.AccountID, &c.EncryptedNumber, &c.EncryptedExpiry,
			&c.CVVHash, &c.HMAC, &c.CreatedAt); err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	return cards, rows.Err()
}

type CreditRepository struct {
	db *sql.DB
}

func NewCreditRepository(db *sql.DB) *CreditRepository {
	return &CreditRepository{db: db}
}

func (r *CreditRepository) CreateTx(ctx context.Context, tx *sql.Tx, credit *models.Credit) error {
	return tx.QueryRowContext(ctx,
		`INSERT INTO credits (user_id, account_id, principal, interest_rate, term_months, monthly_payment, remaining_balance, status)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, 'active')
		 RETURNING id, created_at`,
		credit.UserID, credit.AccountID, credit.Principal, credit.InterestRate,
		credit.TermMonths, credit.MonthlyPayment, credit.RemainingBalance,
	).Scan(&credit.ID, &credit.CreatedAt)
}

func (r *CreditRepository) GetByID(ctx context.Context, id int) (*models.Credit, error) {
	c := &models.Credit{}
	err := r.db.QueryRowContext(ctx,
		`SELECT id, user_id, account_id, principal, interest_rate, term_months, monthly_payment, remaining_balance, status, created_at
		 FROM credits WHERE id = $1`,
		id,
	).Scan(&c.ID, &c.UserID, &c.AccountID, &c.Principal, &c.InterestRate, &c.TermMonths,
		&c.MonthlyPayment, &c.RemainingBalance, &c.Status, &c.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

func (r *CreditRepository) GetByUserID(ctx context.Context, userID int) ([]models.Credit, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, user_id, account_id, principal, interest_rate, term_months, monthly_payment, remaining_balance, status, created_at
		 FROM credits WHERE user_id = $1 ORDER BY id`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var credits []models.Credit
	for rows.Next() {
		var c models.Credit
		if err := rows.Scan(&c.ID, &c.UserID, &c.AccountID, &c.Principal, &c.InterestRate, &c.TermMonths,
			&c.MonthlyPayment, &c.RemainingBalance, &c.Status, &c.CreatedAt); err != nil {
			return nil, err
		}
		credits = append(credits, c)
	}
	return credits, rows.Err()
}

func (r *CreditRepository) GetActive(ctx context.Context) ([]models.Credit, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, user_id, account_id, principal, interest_rate, term_months, monthly_payment, remaining_balance, status, created_at
		 FROM credits WHERE status = 'active' ORDER BY id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var credits []models.Credit
	for rows.Next() {
		var c models.Credit
		if err := rows.Scan(&c.ID, &c.UserID, &c.AccountID, &c.Principal, &c.InterestRate, &c.TermMonths,
			&c.MonthlyPayment, &c.RemainingBalance, &c.Status, &c.CreatedAt); err != nil {
			return nil, err
		}
		credits = append(credits, c)
	}
	return credits, rows.Err()
}

func (r *CreditRepository) UpdateRemainingBalanceTx(ctx context.Context, tx *sql.Tx, creditID int, remaining float64, status string) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE credits SET remaining_balance = $1, status = $2 WHERE id = $3`,
		remaining, status, creditID,
	)
	return err
}

type PaymentScheduleRepository struct {
	db *sql.DB
}

func NewPaymentScheduleRepository(db *sql.DB) *PaymentScheduleRepository {
	return &PaymentScheduleRepository{db: db}
}

func (r *PaymentScheduleRepository) CreateBatchTx(ctx context.Context, tx *sql.Tx, schedules []models.PaymentSchedule) error {
	for i := range schedules {
		err := tx.QueryRowContext(ctx,
			`INSERT INTO payment_schedules (credit_id, due_date, amount, status)
			 VALUES ($1, $2, $3, 'pending')
			 RETURNING id`,
			schedules[i].CreditID, schedules[i].DueDate, schedules[i].Amount,
		).Scan(&schedules[i].ID)
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *PaymentScheduleRepository) GetByCreditID(ctx context.Context, creditID int) ([]models.PaymentSchedule, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, credit_id, due_date, amount, penalty, status, paid_at
		 FROM payment_schedules WHERE credit_id = $1 ORDER BY due_date`,
		creditID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var schedules []models.PaymentSchedule
	for rows.Next() {
		var s models.PaymentSchedule
		var paidAt sql.NullTime
		if err := rows.Scan(&s.ID, &s.CreditID, &s.DueDate, &s.Amount, &s.Penalty, &s.Status, &paidAt); err != nil {
			return nil, err
		}
		if paidAt.Valid {
			s.PaidAt = &paidAt.Time
		}
		schedules = append(schedules, s)
	}
	return schedules, rows.Err()
}

func (r *PaymentScheduleRepository) GetOverduePending(ctx context.Context) ([]models.PaymentSchedule, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT ps.id, ps.credit_id, ps.due_date, ps.amount, ps.penalty, ps.status, ps.paid_at
		 FROM payment_schedules ps
		 JOIN credits c ON c.id = ps.credit_id
		 WHERE ps.status IN ('pending', 'overdue') AND ps.due_date <= CURRENT_DATE AND c.status = 'active'
		 ORDER BY ps.due_date`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var schedules []models.PaymentSchedule
	for rows.Next() {
		var s models.PaymentSchedule
		var paidAt sql.NullTime
		if err := rows.Scan(&s.ID, &s.CreditID, &s.DueDate, &s.Amount, &s.Penalty, &s.Status, &paidAt); err != nil {
			return nil, err
		}
		if paidAt.Valid {
			s.PaidAt = &paidAt.Time
		}
		schedules = append(schedules, s)
	}
	return schedules, rows.Err()
}

func (r *PaymentScheduleRepository) GetUpcomingByAccountID(ctx context.Context, accountID int, until string) ([]models.PaymentSchedule, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT ps.id, ps.credit_id, ps.due_date, ps.amount + ps.penalty, ps.penalty, ps.status, ps.paid_at
		 FROM payment_schedules ps
		 JOIN credits c ON c.id = ps.credit_id
		 WHERE c.account_id = $1 AND ps.status IN ('pending', 'overdue') AND ps.due_date <= $2::date
		 ORDER BY ps.due_date`,
		accountID, until,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var schedules []models.PaymentSchedule
	for rows.Next() {
		var s models.PaymentSchedule
		var paidAt sql.NullTime
		var totalAmount float64
		if err := rows.Scan(&s.ID, &s.CreditID, &s.DueDate, &totalAmount, &s.Penalty, &s.Status, &paidAt); err != nil {
			return nil, err
		}
		s.Amount = totalAmount
		if paidAt.Valid {
			s.PaidAt = &paidAt.Time
		}
		schedules = append(schedules, s)
	}
	return schedules, rows.Err()
}

func (r *PaymentScheduleRepository) MarkPaidTx(ctx context.Context, tx *sql.Tx, scheduleID int) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE payment_schedules SET status = 'paid', paid_at = NOW() WHERE id = $1`,
		scheduleID,
	)
	return err
}

func (r *PaymentScheduleRepository) ApplyPenaltyTx(ctx context.Context, tx *sql.Tx, scheduleID int, penalty float64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE payment_schedules SET status = 'overdue', penalty = penalty + $1 WHERE id = $2`,
		penalty, scheduleID,
	)
	return err
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")
}
