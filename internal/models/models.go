package models

import (
	"errors"
	"regexp"
	"time"
)

var (
	ErrInvalidEmail    = errors.New("invalid email format")
	ErrInvalidPassword = errors.New("password must be at least 8 characters")
	ErrInvalidUsername = errors.New("username must be 3-50 alphanumeric characters")
	ErrInvalidAmount   = errors.New("amount must be positive")
	ErrInvalidTerm     = errors.New("term months must be positive")
	ErrInvalidAccount  = errors.New("account id must be positive")
	ErrInvalidCVV      = errors.New("cvv must be 3 digits")
	ErrSameAccount     = errors.New("cannot transfer to the same account")
)

var emailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)
var usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9_]{3,50}$`)

type User struct {
	ID           int       `json:"id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

type RegisterRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type AuthResponse struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

func (r *RegisterRequest) Validate() error {
	if !usernameRegex.MatchString(r.Username) {
		return ErrInvalidUsername
	}
	if !emailRegex.MatchString(r.Email) {
		return ErrInvalidEmail
	}
	if len(r.Password) < 8 {
		return ErrInvalidPassword
	}
	return nil
}

func (r *LoginRequest) Validate() error {
	if r.Email == "" || r.Password == "" {
		return errors.New("email and password are required")
	}
	return nil
}

type Account struct {
	ID        int       `json:"id"`
	UserID    int       `json:"user_id"`
	Balance   float64   `json:"balance"`
	Currency  string    `json:"currency"`
	CreatedAt time.Time `json:"created_at"`
}

type Card struct {
	ID        int       `json:"id"`
	UserID    int       `json:"user_id"`
	AccountID int       `json:"account_id"`
	Number    string    `json:"number,omitempty"`
	Expiry    string    `json:"expiry,omitempty"`
	CVV       string    `json:"cvv,omitempty"` // returned only once on card issue
	HMAC      string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
}

type CardDB struct {
	ID               int
	UserID           int
	AccountID        int
	EncryptedNumber  []byte
	EncryptedExpiry  []byte
	CVVHash          string
	HMAC             string
	CreatedAt        time.Time
}

type Transaction struct {
	ID               int       `json:"id"`
	AccountID        int       `json:"account_id"`
	Type             string    `json:"type"`
	Amount           float64   `json:"amount"`
	Description      string    `json:"description,omitempty"`
	RelatedAccountID *int      `json:"related_account_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

const (
	TxDeposit      = "deposit"
	TxWithdraw     = "withdraw"
	TxTransferOut  = "transfer_out"
	TxTransferIn   = "transfer_in"
	TxCardPayment  = "card_payment"
	TxCreditPay    = "credit_payment"
	TxCreditIssue  = "credit_issue"
)

type Credit struct {
	ID               int       `json:"id"`
	UserID           int       `json:"user_id"`
	AccountID        int       `json:"account_id"`
	Principal        float64   `json:"principal"`
	InterestRate     float64   `json:"interest_rate"`
	TermMonths       int       `json:"term_months"`
	MonthlyPayment   float64   `json:"monthly_payment"`
	RemainingBalance float64   `json:"remaining_balance"`
	Status           string    `json:"status"`
	CreatedAt        time.Time `json:"created_at"`
}

type PaymentSchedule struct {
	ID       int        `json:"id"`
	CreditID int        `json:"credit_id"`
	DueDate  time.Time  `json:"due_date"`
	Amount   float64    `json:"amount"`
	Penalty  float64    `json:"penalty"`
	Status   string     `json:"status"`
	PaidAt   *time.Time `json:"paid_at,omitempty"`
}

type TransferRequest struct {
	FromAccountID int     `json:"from_account_id"`
	ToAccountID   int     `json:"to_account_id"`
	Amount        float64 `json:"amount"`
}

func (r *TransferRequest) Validate() error {
	if r.FromAccountID <= 0 || r.ToAccountID <= 0 {
		return ErrInvalidAccount
	}
	if r.FromAccountID == r.ToAccountID {
		return ErrSameAccount
	}
	if r.Amount <= 0 {
		return ErrInvalidAmount
	}
	return nil
}

type DepositRequest struct {
	Amount float64 `json:"amount"`
}

func (r *DepositRequest) Validate() error {
	if r.Amount <= 0 {
		return ErrInvalidAmount
	}
	return nil
}

type WithdrawRequest struct {
	Amount float64 `json:"amount"`
}

func (r *WithdrawRequest) Validate() error {
	if r.Amount <= 0 {
		return ErrInvalidAmount
	}
	return nil
}

type IssueCardRequest struct {
	AccountID int `json:"account_id"`
}

func (r *IssueCardRequest) Validate() error {
	if r.AccountID <= 0 {
		return ErrInvalidAccount
	}
	return nil
}

type CardPaymentRequest struct {
	Amount float64 `json:"amount"`
	CVV    string  `json:"cvv"`
}

func (r *CardPaymentRequest) Validate() error {
	if r.Amount <= 0 {
		return ErrInvalidAmount
	}
	if len(r.CVV) != 3 {
		return ErrInvalidCVV
	}
	for _, c := range r.CVV {
		if c < '0' || c > '9' {
			return ErrInvalidCVV
		}
	}
	return nil
}

type CreditRequest struct {
	AccountID  int     `json:"account_id"`
	Principal  float64 `json:"principal"`
	TermMonths int     `json:"term_months"`
}

func (r *CreditRequest) Validate() error {
	if r.AccountID <= 0 {
		return ErrInvalidAccount
	}
	if r.Principal <= 0 {
		return ErrInvalidAmount
	}
	if r.TermMonths <= 0 {
		return ErrInvalidTerm
	}
	return nil
}

type AnalyticsResponse struct {
	MonthlyIncome       float64 `json:"monthly_income"`
	MonthlyExpenses     float64 `json:"monthly_expenses"`
	CreditLoad          float64 `json:"credit_load"`
	ActiveCredits       int     `json:"active_credits"`
	TotalMonthlyPayment float64 `json:"total_monthly_payment"`
}

type BalancePrediction struct {
	AccountID int                `json:"account_id"`
	Days      int                `json:"days"`
	Predictions []DailyBalance   `json:"predictions"`
}

type DailyBalance struct {
	Date    string  `json:"date"`
	Balance float64 `json:"balance"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type MessageResponse struct {
	Message string `json:"message"`
}
