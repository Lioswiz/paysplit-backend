package config

import (
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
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
