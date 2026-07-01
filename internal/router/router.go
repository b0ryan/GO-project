package router

import (
	"net/http"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"bank-service/internal/handler"
	"bank-service/internal/middleware"
)

func New(h *handler.Handler, jwtSecret string, log *logrus.Logger) http.Handler {
	r := mux.NewRouter()
	r.Use(middleware.LoggingMiddleware(log))
	r.HandleFunc("/register", h.Register).Methods("POST")
	r.HandleFunc("/login", h.Login).Methods("POST")

	authRouter := r.PathPrefix("/").Subrouter()
	authRouter.Use(middleware.AuthMiddleware(jwtSecret))

	authRouter.HandleFunc("/accounts", h.CreateAccount).Methods("POST")
	authRouter.HandleFunc("/accounts", h.GetUserAccounts).Methods("GET")
	authRouter.HandleFunc("/accounts/{accountId}", h.GetAccount).Methods("GET")
	authRouter.HandleFunc("/accounts/{accountId}/deposit", h.Deposit).Methods("POST")
	authRouter.HandleFunc("/accounts/{accountId}/withdraw", h.Withdraw).Methods("POST")
	authRouter.HandleFunc("/accounts/{accountId}/predict", h.PredictBalance).Methods("GET")

	authRouter.HandleFunc("/transfer", h.Transfer).Methods("POST")

	authRouter.HandleFunc("/cards", h.IssueCard).Methods("POST")
	authRouter.HandleFunc("/cards", h.GetCards).Methods("GET")
	authRouter.HandleFunc("/cards/{cardId}", h.GetCard).Methods("GET")
	authRouter.HandleFunc("/cards/{cardId}/pay", h.CardPay).Methods("POST")

	authRouter.HandleFunc("/credits", h.ApplyCredit).Methods("POST")
	authRouter.HandleFunc("/credits", h.GetCredits).Methods("GET")
	authRouter.HandleFunc("/credits/{creditId}/schedule", h.GetCreditSchedule).Methods("GET")

	authRouter.HandleFunc("/analytics", h.GetAnalytics).Methods("GET")
	authRouter.HandleFunc("/key-rate", h.GetKeyRate).Methods("GET")

	return r
}
