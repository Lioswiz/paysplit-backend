package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"paysplit/internal/config"
	"paysplit/internal/database"
	sqlc "paysplit/internal/database/sqlc"
	"paysplit/internal/handlers"
	"paysplit/internal/integrations/prembly"
	"paysplit/internal/integrations/supabase"
	"paysplit/internal/middleware"
	"paysplit/internal/services/auth"
	"paysplit/internal/services/beneficiary"
	"paysplit/internal/services/collectionaccount"
	"paysplit/internal/services/kyc"
	"paysplit/internal/services/salaryexecution"
	"paysplit/internal/services/splitrule"
	"paysplit/internal/services/wallet"
	"paysplit/internal/services/webhook"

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
		log.Fatalf("Database startup failed: %s", database.DiagnosticError(err))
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

	premblyClient, err := prembly.NewClient(
		cfg.PremblyBaseURL,
		cfg.PremblySecretKey,
		cfg.PremblyMode,
	)

	if err != nil {
		log.Fatal("Invalid Prembly sandbox configuration")
	}

	kycService := kyc.NewService(db, premblyClient)

	kycHandler := handlers.NewKYCHandler(
		kycService,
		sqlc.New(db),
	)

	walletService := wallet.NewService(db)
	walletHandler := handlers.NewWalletHandler(walletService)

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

	kycRoutes := api.Group("/kyc")
	kycRoutes.Use(middleware.RequireAuth(authService))
	kycRoutes.Use(middleware.EnsureProfile(sqlc.New(db)))
	{
		kycRoutes.POST("/verify", kycHandler.Verify)
		kycRoutes.GET("/status", kycHandler.Status)
		kycRoutes.GET("/sessions", kycHandler.ListSessions)
		kycRoutes.GET("/sessions/:id", kycHandler.GetSession)
	}

	walletRoutes := api.Group("/wallets")
	walletRoutes.Use(middleware.RequireAuth(authService))
	walletRoutes.Use(middleware.EnsureProfile(sqlc.New(db)))
	walletHandler.Register(walletRoutes)

	beneficiaryService := beneficiary.NewService(db)
	beneficiaryHandler := handlers.NewBeneficiaryHandler(beneficiaryService)

	beneficiaryRoutes := api.Group("/beneficiaries")
	beneficiaryRoutes.Use(middleware.RequireAuth(authService))
	beneficiaryRoutes.Use(middleware.EnsureProfile(sqlc.New(db)))
	beneficiaryHandler.Register(beneficiaryRoutes)

	registerBeneficiaryVerification(
		beneficiaryRoutes,
		db,
	)

	splitRuleService := splitrule.NewService(db)
	splitRuleHandler := handlers.NewSplitRuleHandler(splitRuleService)

	splitRuleRoutes := api.Group("/split-rules")
	splitRuleRoutes.Use(middleware.RequireAuth(authService))
	splitRuleRoutes.Use(middleware.EnsureProfile(sqlc.New(db)))
	splitRuleHandler.Register(splitRuleRoutes)
	collectionAccountService := collectionaccount.NewService(
		sqlc.New(db),
	)

	collectionAccountHandler := handlers.NewCollectionAccountHandler(
		collectionAccountService,
	)

	collectionAccountRoutes := api.Group("/collection-accounts")

	collectionAccountRoutes.Use(
		middleware.RequireAuth(authService),
	)

	collectionAccountRoutes.Use(
		middleware.EnsureProfile(sqlc.New(db)),
	)

	collectionAccountHandler.Register(collectionAccountRoutes)

	salaryExecutionService := salaryexecution.NewService(db)

	salaryExecutionHandler := handlers.NewSalaryExecutionHandler(
		salaryExecutionService,
		os.Getenv("ENABLE_SANDBOX_SALARY_EXECUTION") == "1",
	)

	incomeRoutes := api.Group("/income-events")

	incomeRoutes.Use(
		middleware.RequireAuth(authService),
	)

	incomeRoutes.Use(
		middleware.EnsureProfile(sqlc.New(db)),
	)

	salaryExecutionHandler.Register(incomeRoutes)

	var squadWebhookService *webhook.Service

	if os.Getenv("ENABLE_SQUAD_WEBHOOKS") == "1" {

		if os.Getenv("SQUAD_MODE") != "sandbox" ||
			os.Getenv("SQUAD_WEBHOOK_VERSION") != "v2" {

			log.Println(
				"Squad webhook disabled: unsupported configuration",
			)

		} else {

			authenticate, err := webhook.NewSquadV2Authenticator(
				os.Getenv("SQUAD_SECRET_KEY"),
			)

			if err != nil {
				log.Println(
					"Squad webhook disabled: invalid sandbox credentials",
				)
			} else {
				squadWebhookService = webhook.NewService(
					sqlc.New(db),
					authenticate,
				)
			}
		}
	}

	squadWebhookHandler := handlers.NewSquadWebhookHandler(
		squadWebhookService,
		squadWebhookService != nil,
	)

	api.POST("/webhooks/squad", squadWebhookHandler.Receive)

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      130 * time.Second,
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
