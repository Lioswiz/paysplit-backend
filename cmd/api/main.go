package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"paysplit/internal/config"
	"paysplit/internal/database"
	sqlc "paysplit/internal/database/sqlc"
	"paysplit/internal/handlers"
	"paysplit/internal/integrations/prembly"
	"paysplit/internal/integrations/supabase"
	"paysplit/internal/middleware"
	"paysplit/internal/services/adminauth"
	"paysplit/internal/services/audit"
	"paysplit/internal/services/auth"
	"paysplit/internal/services/beneficiary"
	"paysplit/internal/services/collectionaccount"
	"paysplit/internal/services/kyc"
	"paysplit/internal/services/notification"
	"paysplit/internal/services/payout"
	"paysplit/internal/services/salaryexecution"
	"paysplit/internal/services/splitrule"
	"paysplit/internal/services/wallet"
	"paysplit/internal/services/webhook"

	"github.com/gin-gonic/gin"
)

func main() {
	cfg := config.Load()

	if cfg.SupabaseURL == "" || cfg.SupabasePublishableKey == "" {
		log.Fatal("Supabase authentication configuration is missing")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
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

	queries := sqlc.New(db)
	auditService := audit.NewService(queries)
	notificationService := notification.NewService(queries, nil)
	payoutService := payout.NewService(db, payout.NewDisabledProvider("squad"))
	adminAuthService := adminauth.NewService(queries)

	supabaseClient := supabase.NewClient(cfg.SupabaseURL, cfg.SupabasePublishableKey)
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
	kycHandler := handlers.NewKYCHandler(kycService, queries)

	walletService := wallet.NewService(db)
	walletHandler := handlers.NewWalletHandler(walletService)
	walletExtHandler := handlers.NewWalletExtendedHandler(queries, walletService, auditService)

	beneficiaryService := beneficiary.NewService(db)
	beneficiaryHandler := handlers.NewBeneficiaryHandler(beneficiaryService)
	beneficiaryExtHandler := handlers.NewBeneficiaryExtendedHandler(queries, auditService)

	splitRuleService := splitrule.NewService(db)
	splitRuleHandler := handlers.NewSplitRuleHandler(splitRuleService)
	splitRuleExtHandler := handlers.NewSplitRuleExtendedHandler(queries, auditService)

	collectionAccountService := collectionaccount.NewService(queries)
	collectionAccountHandler := handlers.NewCollectionAccountHandler(collectionAccountService)

	salaryExecutionEnabled := os.Getenv("ENABLE_SANDBOX_SALARY_EXECUTION") == "1"
	salaryExecutionService := salaryexecution.NewService(db)
	salaryExecutionHandler := handlers.NewSalaryExecutionHandler(salaryExecutionService, salaryExecutionEnabled)

	onboardingHandler := handlers.NewOnboardingSettingsHandler(queries, authService, auditService)
	notificationHandler := handlers.NewNotificationHandler(queries, notificationService)
	reportingHandler := handlers.NewReportingHandler(queries, salaryExecutionService, payoutService, auditService, salaryExecutionEnabled)
	adminHandler := handlers.NewAdminHandler(queries, adminAuthService, auditService)

	// Rate limiters for abuse protection (Phase 13 / FR-01 / FR-26)
	authLimiter := middleware.NewRateLimiter(20, time.Minute)
	resendLimiter := middleware.NewRateLimiter(5, time.Minute)
	kycLimiter := middleware.NewRateLimiter(10, time.Minute)
	adminAuthLimiter := middleware.NewRateLimiter(10, time.Minute)

	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(middleware.RequestID())
	router.Use(middleware.SecurityHeaders())
	router.Use(middleware.StructuredLogger())
	_ = router.SetTrustedProxies(nil)

	api := router.Group("/api/v1")

	// Health & Readiness
	api.GET("/health", handlers.Health)
	api.GET("/ready", func(c *gin.Context) {
		pingCtx, pingCancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer pingCancel()
		if err := db.Ping(pingCtx); err != nil {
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
	api.GET("/meta/countries", onboardingHandler.ListCountries)

	// Customer Auth
	authRoutes := api.Group("/auth")
	authRoutes.Use(authLimiter.Middleware("auth"))
	{
		authRoutes.POST("/register", authHandler.Register)
		authRoutes.POST("/register-full", onboardingHandler.RegisterExtended)
		authRoutes.POST("/resend-verification", resendLimiter.Middleware("resend"), onboardingHandler.ResendVerification)
		authRoutes.POST("/login", authHandler.Login)
		authRoutes.POST("/reset-password", authHandler.ResetPassword)
		authRoutes.POST("/forgot-password", authHandler.ForgotPassword)
		authRoutes.POST("/refresh", authHandler.Refresh)
		authRoutes.POST("/logout", authHandler.Logout)
	}

	requireCustomer := []gin.HandlerFunc{
		middleware.RequireAuth(authService),
		middleware.EnsureProfile(queries),
	}

	// Users, Profile, Onboarding, Privacy
	protected := api.Group("/users", requireCustomer...)
	{
		protected.GET("/me", handlers.GetCurrentUser)
		protected.PATCH("/me", handlers.NewProfileHandler(queries).UpdateProfile)
		protected.PUT("/me/country", onboardingHandler.UpdateCountryAndPhone)
		protected.GET("/me/onboarding", onboardingHandler.GetOnboarding)
		protected.GET("/me/export", onboardingHandler.ExportData)
		protected.POST("/me/close", onboardingHandler.CloseAccount)
	}

	// Settings / Expected Salary Schedule (FR-08)
	settingsRoutes := api.Group("/settings", requireCustomer...)
	{
		settingsRoutes.GET("/salary-schedule", onboardingHandler.GetSalarySchedule)
		settingsRoutes.PUT("/salary-schedule", onboardingHandler.UpdateSalarySchedule)
	}

	// KYC
	kycRoutes := api.Group("/kyc", requireCustomer...)
	kycRoutes.Use(kycLimiter.Middleware("kyc"))
	{
		kycRoutes.POST("/verify", kycHandler.Verify)
		kycRoutes.GET("/status", kycHandler.Status)
		kycRoutes.GET("/sessions", kycHandler.ListSessions)
		kycRoutes.GET("/sessions/:id", kycHandler.GetSession)
	}

	// Wallets (FR-09, FR-10, FR-11)
	walletRoutes := api.Group("/wallets", requireCustomer...)
	walletHandler.Register(walletRoutes)
	walletExtHandler.Register(walletRoutes)

	// Beneficiaries (FR-12, FR-13)
	beneficiaryRoutes := api.Group("/beneficiaries", requireCustomer...)
	beneficiaryHandler.Register(beneficiaryRoutes)
	beneficiaryExtHandler.Register(beneficiaryRoutes)
	registerBeneficiaryVerification(beneficiaryRoutes, db)

	// Split Rules (FR-14, FR-15, FR-16, FR-17)
	splitRuleRoutes := api.Group("/split-rules", requireCustomer...)
	splitRuleHandler.Register(splitRuleRoutes)
	splitRuleExtHandler.Register(splitRuleRoutes)

	// Collection Accounts (FR-07)
	collectionAccountRoutes := api.Group("/collection-accounts", requireCustomer...)
	collectionAccountHandler.Register(collectionAccountRoutes)

	// Income Events & Manual Execute (FR-07, FR-18)
	incomeRoutes := api.Group("/income-events", requireCustomer...)
	salaryExecutionHandler.Register(incomeRoutes)
	incomeRoutes.GET("", reportingHandler.ListIncomeEvents)
	incomeRoutes.GET("/:id", reportingHandler.GetIncomeEvent)

	// Dashboard, Executions, Transactions, Receipts, Statements, Transfers (FR-18..FR-23, FR-28)
	api.GET("/dashboard", append(requireCustomer, reportingHandler.Dashboard)...)

	execRoutes := api.Group("/executions", requireCustomer...)
	{
		execRoutes.GET("", reportingHandler.ListExecutions)
		execRoutes.GET("/:id", reportingHandler.GetExecution)
		execRoutes.POST("/run-now/review", reportingHandler.ReviewRunNow)
		execRoutes.POST("/run-now", reportingHandler.RunNow)
	}

	txRoutes := api.Group("/transactions", requireCustomer...)
	{
		txRoutes.GET("", reportingHandler.ListTransactions)
		txRoutes.GET("/:id/receipt", reportingHandler.GetReceipt)
	}

	api.GET("/statements", append(requireCustomer, reportingHandler.DownloadStatement)...)

	transferRoutes := api.Group("/transfers", requireCustomer...)
	{
		transferRoutes.GET("/:id", reportingHandler.GetTransfer)
		transferRoutes.POST("/:id/requery", reportingHandler.RequeryTransfer)
	}

	// Notifications & Preferences (FR-24)
	notifRoutes := api.Group("/notifications", requireCustomer...)
	notificationHandler.Register(notifRoutes)

	// Squad Webhook
	var squadWebhookService *webhook.Service
	if os.Getenv("ENABLE_SQUAD_WEBHOOKS") == "1" {
		if os.Getenv("SQUAD_MODE") != "sandbox" || os.Getenv("SQUAD_WEBHOOK_VERSION") != "v2" {
			log.Println("Squad webhook disabled: unsupported configuration")
		} else {
			authenticate, err := webhook.NewSquadV2Authenticator(os.Getenv("SQUAD_SECRET_KEY"))
			if err != nil {
				log.Println("Squad webhook disabled: invalid sandbox credentials")
			} else {
				squadWebhookService = webhook.NewService(queries, authenticate)
			}
		}
	}
	squadWebhookHandler := handlers.NewSquadWebhookHandler(squadWebhookService, squadWebhookService != nil)
	api.POST("/webhooks/squad", squadWebhookHandler.Receive)

	// Admin API (FR-29..FR-33: strictly isolated from customer authentication)
	adminAuthRoutes := api.Group("/admin/auth")
	adminAuthRoutes.Use(adminAuthLimiter.Middleware("admin_auth"))
	{
		adminAuthRoutes.POST("/login", adminHandler.Login)
		adminAuthRoutes.POST("/forgot-password", adminHandler.ForgotPassword)
		adminAuthRoutes.POST("/reset-password", adminHandler.ResetPassword)
	}

	adminProtected := api.Group("/admin")
	adminProtected.Use(handlers.RequireAdmin(adminAuthService))
	{
		adminProtected.POST("/auth/logout", adminHandler.Logout)
		adminProtected.GET("/me", adminHandler.GetMe)
		adminProtected.PATCH("/me", adminHandler.UpdateMe)
		adminProtected.POST("/me/change-password", adminHandler.ChangePassword)

		adminProtected.GET("/overview", adminHandler.Overview)
		adminProtected.GET("/users", adminHandler.ListUsers)
		adminProtected.GET("/users/:id", adminHandler.GetUserDetail)
		adminProtected.GET("/salary-transactions", adminHandler.ListSalaryTransactions)
		adminProtected.POST("/test-payins", adminHandler.InitiateTestPayin)
		adminProtected.GET("/test-payins", adminHandler.ListTestPayins)
		adminProtected.GET("/audit-logs", adminHandler.ListAuditLogs)
	}

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      130 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("%s API running on port %s", cfg.AppName, cfg.Port)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-sigCtx.Done()
	log.Println("Shutting down API server gracefully...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("Graceful shutdown error: %v", err)
	}
}
