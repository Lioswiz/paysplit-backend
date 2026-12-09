package main

import (
	"context"
	"log"
	"time"

	"paysplit/internal/config"
	"paysplit/internal/database"
)

func main() {
	cfg := config.Load()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)
	defer cancel()

	db, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	var result int

	err = db.QueryRow(ctx, "SELECT 1").Scan(&result)
	if err != nil {
		log.Fatal("Database query failed")
	}

	log.Println("PostgreSQL connected successfully")
	log.Println("Database query result:", result)
}
