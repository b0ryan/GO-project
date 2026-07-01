package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	DatabaseURL            string
	JWTSecret              string
	PGPPassphrase          string
	HMACSecret             string
	ServerPort             string
	LogLevel               string
	SMTPHost               string
	SMTPPort               int
	SMTPUser               string
	SMTPPass               string
	SchedulerInterval      time.Duration
	BankMarginPercent      float64
	MaxPredictDays         int
}

func Load() *Config {
	smtpPort, _ := strconv.Atoi(getEnv("SMTP_PORT", "587"))
	schedulerHours, _ := strconv.Atoi(getEnv("SCHEDULER_INTERVAL_HOURS", "12"))
	margin, _ := strconv.ParseFloat(getEnv("BANK_MARGIN_PERCENT", "5"), 64)

	return &Config{
		DatabaseURL:       getEnv("DATABASE_URL", "postgres://bank:bankpass@localhost:5432/bankdb?sslmode=disable"),
		JWTSecret:         getEnv("JWT_SECRET", "change-me-to-a-long-random-secret"),
		PGPPassphrase:     getEnv("PGP_PASSPHRASE", "change-me-pgp-passphrase"),
		HMACSecret:        getEnv("HMAC_SECRET", "change-me-hmac-secret"),
		ServerPort:        getEnv("SERVER_PORT", "8080"),
		LogLevel:          getEnv("LOG_LEVEL", "info"),
		SMTPHost:          getEnv("SMTP_HOST", "smtp.example.com"),
		SMTPPort:          smtpPort,
		SMTPUser:          getEnv("SMTP_USER", "noreply@example.com"),
		SMTPPass:          getEnv("SMTP_PASS", ""),
		SchedulerInterval: time.Duration(schedulerHours) * time.Hour,
		BankMarginPercent: margin,
		MaxPredictDays:    365,
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
