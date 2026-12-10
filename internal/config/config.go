package config

import (
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	KYCProvider      string
	PremblyMode      string
	PremblyBaseURL   string
	PremblySecretKey string

	AppName                string
	AppEnv                 string
	Port                   string
	DatabaseURL            string
	SupabaseURL            string
	SupabasePublishableKey string
}

func Load() Config {
	_ = godotenv.Load()

	return Config{
		KYCProvider:      getEnv("KYC_PROVIDER", "prembly"),
		PremblyMode:      getEnv("PREMBLY_MODE", "sandbox"),
		PremblyBaseURL:   getEnv("PREMBLY_BASE_URL", "https://api.prembly.com"),
		PremblySecretKey: os.Getenv("PREMBLY_SECRET_KEY"),

		AppName:     getEnv("APP_NAME", "PaySplit"),
		AppEnv:      getEnv("APP_ENV", "development"),
		Port:        getEnv("PORT", "8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		SupabaseURL: os.Getenv("SUPABASE_URL"),
		SupabasePublishableKey: os.Getenv(
			"SUPABASE_PUBLISHABLE_KEY",
		),
	}
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
