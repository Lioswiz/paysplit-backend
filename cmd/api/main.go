package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"paysplit/internal/config"
	"paysplit/internal/database"
	sqlc "paysplit/internal/database/sqlc"
	"paysplit/internal/handlers"
	"paysplit/internal/integrations/supabase"
	"paysplit/internal/middleware"
	"paysplit/internal/services/auth"

	"github.com/gin-gonic/gin"
)

func main() {
	cfg := config.Load()

	if cfg.SupabaseURL == "" ||
		cfg.SupabasePublishableKey == "" {
		log.Fatal("Supabase authentication configuration is missing")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)

	db, err := database.Connect(ctx, cfg.DatabaseURL)
	cancel()

	if err != nil {
		log.Fatal("Database connection failed")
	}

	defer db.Close()

	log.Println("PostgreSQL connected successfully")

	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	supabaseClient := supabase.NewClient(
		cfg.SupabaseURL,
		cfg.SupabasePublishableKey,
	)

	authService := auth.NewService(supabaseClient)
	authHandler := handlers.NewAuthHandler(authService)

	router := gin.Default()
	router.SetTrustedProxies(nil)

	api := router.Group("/api/v1")

	api.GET("/health", handlers.Health)

	api.GET("/ready", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(
			c.Request.Context(),
			3*time.Second,
		)
		defer cancel()

		if err := db.Ping(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status":   "unavailable",
				"database": "disconnected",
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"status":   "ready",
			"database": "connected",
		})
	})

	authRoutes := api.Group("/auth")
	{
		authRoutes.POST("/register", authHandler.Register)
		authRoutes.POST("/login", authHandler.Login)
		authRoutes.POST("/reset-password", authHandler.ResetPassword)
		authRoutes.POST("/forgot-password", authHandler.ForgotPassword)
		authRoutes.POST("/refresh", authHandler.Refresh)
		authRoutes.POST("/logout", authHandler.Logout)

	}

	protected := api.Group("/users")
	protected.Use(middleware.RequireAuth(authService))
	protected.Use(middleware.EnsureProfile(sqlc.New(db)))
	{
		protected.GET("/me", handlers.GetCurrentUser)
		protected.PATCH(
			"/me",
			handlers.NewProfileHandler(sqlc.New(db)).UpdateProfile,
		)

	}

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf(
		"%s API running on port %s",
		cfg.AppName,
		cfg.Port,
	)

	if err := server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
