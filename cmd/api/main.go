package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"

	"salon-saas/internal/admin"
	"salon-saas/internal/analytics"
	"salon-saas/internal/appointment"
	"salon-saas/internal/audit"
	"salon-saas/internal/auth"
	"salon-saas/internal/config"
	"salon-saas/internal/crypto"
	"salon-saas/internal/database"
	"salon-saas/internal/docs"
	"salon-saas/internal/finance"
	"salon-saas/internal/httpx"
	"salon-saas/internal/middleware"
	"salon-saas/internal/notification/email"
	"salon-saas/internal/notification/whatsapp"
	"salon-saas/internal/observability"
	"salon-saas/internal/salon"
	"salon-saas/internal/worker"
	"salon-saas/migrations"
	"salon-saas/web"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("failed to load config", "error", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))
	slog.SetDefault(logger)

	rootCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	// Optional automated schema migration using admin connection string.
	if cfg.RunMigrations {
		migURL := cfg.MigrationDatabaseURL
		if migURL == "" {
			migURL = cfg.DatabaseURL
		}
		migDB, err := database.New(rootCtx, database.Config{URL: migURL, MaxConns: 2, MinConns: 1})
		if err != nil {
			logger.Error("connect migration db failed", "error", err)
			os.Exit(1)
		}
		if err := database.RunMigrations(rootCtx, migDB, migrations.Files); err != nil {
			migDB.Close()
			logger.Error("run migrations failed", "error", err)
			os.Exit(1)
		}
		migDB.Close()
		logger.Info("database_migrations_applied")
	}

	// Runtime pgx/v5 connection pool (should use non-superuser role 'salon_app' so RLS is enforced).
	db, err := database.New(rootCtx, database.Config{
		URL:             cfg.DatabaseURL,
		MaxConns:        cfg.DBMaxConns,
		MinConns:        cfg.DBMinConns,
		MaxConnLifetime: cfg.DBMaxConnLifetime,
		MaxConnIdleTime: cfg.DBMaxConnIdleTime,
	})
	if err != nil {
		logger.Error("connect database failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	encryptor, err := crypto.NewEncryptor(cfg.TokenEncryptionKey)
	if err != nil {
		logger.Error("init aes-256-gcm encryptor failed", "error", err)
		os.Exit(1)
	}

	emailSender, err := email.NewSender(email.Config{
		Provider:     cfg.EmailProvider,
		FromName:     cfg.EmailFromName,
		FromAddress:  cfg.EmailFromAddress,
		SMTPHost:     cfg.SMTPHost,
		SMTPPort:     cfg.SMTPPort,
		SMTPUsername: cfg.SMTPUsername,
		SMTPPassword: cfg.SMTPPassword,
		SMTPUseTLS:   cfg.SMTPUseTLS,
		RESTEndpoint: cfg.EmailRESTEndpoint,
		RESTAPIKey:   cfg.EmailRESTAPIKey,
	}, logger)
	if err != nil {
		logger.Error("init email sender failed", "error", err)
		os.Exit(1)
	}

	waClient := whatsapp.NewClient(
		cfg.WhatsAppAPIBaseURL,
		cfg.WhatsAppAPIVersion,
		cfg.WhatsAppTemplateName,
		cfg.WhatsAppTemplateLang,
		cfg.WhatsAppHTTPTimeout,
	)

	// Domain services & handlers.
	tokenManager := auth.NewTokenManager(cfg.JWTSecret, cfg.JWTTTL)
	authHandler := auth.NewHandler(db, tokenManager, logger).
		WithRegistrationPolicy(cfg.AllowPublicRegistration, cfg.RegistrationInviteCode).
		WithSecureCookies(cfg.CookieSecure)
	adminHandler := admin.NewHandler(db, cfg.SuperAdminKey, cfg.JWTSecret, cfg.CookieSecure, logger)
	salonHandler := salon.NewHandler(db, encryptor, logger)
	appointmentSvc := appointment.NewService(db)
	appointmentHandler := appointment.NewHandler(appointmentSvc, logger)
	analyticsHandler := analytics.NewHandler(db, logger)
	financeSvc := finance.NewService(db)
	financeHandler := finance.NewHandler(financeSvc, logger)

	// Durable PostgreSQL job queue, workers, and 5-minute reminder scheduler.
	jobQueue := worker.NewQueue(db)
	workerPool := worker.NewPool(db, jobQueue, encryptor, waClient, emailSender, worker.PoolConfig{
		Concurrency:  cfg.WorkerConcurrency,
		PollInterval: cfg.WorkerPollInterval,
		LockTimeout:  cfg.WorkerLockTimeout,
	}, logger)
	reminderScheduler := worker.NewReminderScheduler(db, jobQueue, cfg.ReminderPollInterval, logger)
	workerAdminHandler := worker.NewAdminHandler(db, logger)
	metricsCollector := observability.NewMetrics(db, cfg.MetricsToken).WithRequireToken(strings.EqualFold(cfg.AppEnv, "production"))

	waWebhookHandler := whatsapp.NewWebhookHandler(
		db,
		appointmentSvc,
		jobQueue,
		cfg.WhatsAppWebhookVerifyToken,
		cfg.WhatsAppAppSecret,
		logger,
	)

	trustedProxies, err := middleware.ParseTrustedProxies(cfg.TrustedProxies)
	if err != nil {
		logger.Error("invalid TRUSTED_PROXIES config", "error", err)
		os.Exit(1)
	}

	// Rate limiters (trusted-proxy-aware per-IP, strict per-IP auth, and per-tenant authenticated).
	ipRateLimiter := middleware.NewRateLimiter(cfg.RateLimitRPS, cfg.RateLimitBurst).WithTrustedProxies(trustedProxies)
	defer ipRateLimiter.Close()
	authRateLimiter := middleware.NewRateLimiter(cfg.AuthRateLimitRPS, cfg.AuthRateLimitBurst).WithTrustedProxies(trustedProxies)
	defer authRateLimiter.Close()
	tenantRateLimiter := middleware.NewRateLimiter(cfg.RateLimitRPS, cfg.RateLimitBurst)
	defer tenantRateLimiter.Close()

	router := buildRouter(db, tokenManager, authHandler, authHandler.ValidateSession, adminHandler, salonHandler, appointmentHandler, analyticsHandler, financeHandler, workerAdminHandler, waWebhookHandler, ipRateLimiter, authRateLimiter, tenantRateLimiter, trustedProxies, metricsCollector, cfg.EnableDocs, logger)

	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Start modular-monolith background workers & scheduler in goroutines.
	var bgWG sync.WaitGroup
	bgWG.Add(2)
	go func() {
		defer bgWG.Done()
		workerPool.Start(rootCtx)
	}()
	go func() {
		defer bgWG.Done()
		reminderScheduler.Run(rootCtx)
	}()

	// Start HTTP server.
	serverErrCh := make(chan error, 1)
	go func() {
		logger.Info("http_server_started", "addr", cfg.HTTPAddr, "env", cfg.AppEnv)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrCh <- err
		}
		close(serverErrCh)
	}()

	select {
	case err := <-serverErrCh:
		if err != nil {
			logger.Error("http server crashed", "error", err)
			stopSignals()
		}
	case <-rootCtx.Done():
		logger.Info("shutdown_signal_received")
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancelShutdown()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("http server graceful shutdown error", "error", err)
	}

	// Wait for background workers and scheduler to drain in-flight jobs.
	bgWG.Wait()
	logger.Info("application_shutdown_complete")
}

func buildRouter(
	db *database.DB,
	tokenManager *auth.TokenManager,
	authHandler *auth.Handler,
	sessionValidator auth.SessionValidator,
	adminHandler *admin.Handler,
	salonHandler *salon.Handler,
	appointmentHandler *appointment.Handler,
	analyticsHandler *analytics.Handler,
	financeHandler *finance.Handler,
	workerAdminHandler *worker.AdminHandler,
	waWebhookHandler *whatsapp.WebhookHandler,
	ipRateLimiter *middleware.RateLimiter,
	authRateLimiter *middleware.RateLimiter,
	tenantRateLimiter *middleware.RateLimiter,
	trustedProxies *middleware.TrustedProxyMatcher,
	metrics *observability.Metrics,
	enableDocs bool,
	logger *slog.Logger,
) http.Handler {
	r := chi.NewRouter()

	r.Use(chiMiddleware.RequestID)
	r.Use(middleware.SecurityHeaders)
	r.Use(middleware.Recoverer(logger))
	r.Use(metrics.Middleware)
	r.Use(middleware.StructuredLoggerWithProxies(logger, trustedProxies))
	r.Use(ipRateLimiter.Middleware)
	r.Use(chiMiddleware.Timeout(30 * time.Second))

	// Liveness / readiness & Prometheus metrics endpoints.
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.HealthCheck(ctx); err != nil {
			httpx.WriteError(w, http.StatusServiceUnavailable, "db_unhealthy", "database unavailable")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/metrics", metrics.Handler)

	// OpenAPI 3.1 spec & interactive Swagger UI (disabled by default in production).
	if enableDocs {
		r.Get("/openapi.yaml", docs.ServeSpec)
		r.Get("/docs", docs.ServeSwaggerUI)
	} else {
		r.Get("/openapi.yaml", http.NotFound)
		r.Get("/docs", http.NotFound)
	}

	// Meta WhatsApp Business Cloud API Webhooks (HMAC-SHA256 verified, no JWT).
	r.Route("/webhooks/whatsapp", func(r chi.Router) {
		r.Get("/", waWebhookHandler.Verify)
		r.Post("/", waWebhookHandler.Receive)
	})

	// REST API v1.
	r.Route("/api/v1", func(r chi.Router) {
		// Public auth config (tells SPA whether public self-registration tab is enabled).
		r.Get("/auth/config", authHandler.PublicConfig)

		// Public auth endpoints with dedicated brute-force rate limiting.
		r.Group(func(r chi.Router) {
			r.Use(authRateLimiter.Middleware)
			r.Post("/auth/register-tenant", authHandler.RegisterTenant)
			r.Post("/auth/login", authHandler.Login)
			if adminHandler != nil {
				r.Post("/admin/login", adminHandler.Login)
			}
		})

		// Platform Super Admin API (protected by SUPER_ADMIN_KEY / isolated HttpOnly cookie).
		if adminHandler != nil {
			r.Route("/admin", func(r chi.Router) {
				r.Post("/logout", adminHandler.Logout)
				r.Group(func(r chi.Router) {
					r.Use(adminHandler.RequireAdmin)
					r.Get("/me", adminHandler.Me)
					r.Get("/tenants", adminHandler.ListTenants)
					r.Post("/tenants", adminHandler.CreateTenant)
					r.Patch("/tenants/{id}", adminHandler.UpdateTenant)
					r.Delete("/tenants/{id}", adminHandler.DeleteTenant)
					r.Patch("/tenants/{id}/status", adminHandler.SetTenantStatus)
					r.Get("/tenants/{id}/users", adminHandler.ListTenantUsers)
					r.Post("/tenants/{id}/users", adminHandler.CreateTenantUser)
					r.Post("/tenants/{id}/users/{userId}/reset-password", adminHandler.ResetUserPassword)
					r.Patch("/tenants/{id}/users/{userId}/status", adminHandler.SetUserStatus)
					r.Delete("/tenants/{id}/users/{userId}", adminHandler.DeleteTenantUser)
				})
			})
		}

		// Tenant-authenticated routes (JWT -> tenant_id + role in context -> instant revocation check -> per-tenant rate limit -> audit log -> PostgreSQL RLS).
		var auditHandler *audit.Handler
		if db != nil {
			auditHandler = audit.NewHandler(db, logger)
		}
		r.Group(func(r chi.Router) {
			r.Use(auth.AuthenticateWithValidator(tokenManager, sessionValidator))
			r.Use(tenantRateLimiter.TenantMiddleware)
			if auditHandler != nil {
				r.Use(auditHandler.Middleware)
			}

			r.Get("/auth/me", authHandler.Me)
			r.Post("/auth/logout-all", authHandler.LogoutAll)

			// Owner-only administration.
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireRoles(auth.RoleSalonOwner))
				if auditHandler != nil {
					r.Get("/audit-logs", auditHandler.List)
				}
				r.Get("/users", authHandler.ListUsers)
				r.Post("/users", authHandler.CreateUser)
				r.Post("/users/{id}/revoke", authHandler.RevokeUser)
				r.Post("/users/{id}/activate", authHandler.ActivateUser)
				r.Post("/customers/{id}/anonymize", salonHandler.AnonymizeCustomer)
				r.Put("/settings/whatsapp", salonHandler.UpsertWhatsAppConfig)
				r.Get("/settings/whatsapp", salonHandler.GetWhatsAppConfig)
				r.Put("/settings/profile", salonHandler.UpsertTenantProfile)
				r.Put("/settings/working-hours", appointmentHandler.UpsertWorkingHours)
				r.Put("/services/{id}/resources", salonHandler.UpdateServiceResources)
				r.Delete("/services/{id}", salonHandler.DeleteService)
				r.Post("/zones", salonHandler.CreateZone)
				r.Post("/zones/seed-defaults", salonHandler.SeedDefaultZones)
				r.Delete("/zones/{id}", salonHandler.DeleteZone)
			})

			// Owner + Reception write & reporting endpoints.
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireRoles(auth.RoleSalonOwner, auth.RoleReception))
				r.Post("/resources", salonHandler.CreateResource)
				r.Delete("/resources/{id}", salonHandler.DeleteResource)
				r.Post("/services", salonHandler.CreateService)
				r.Patch("/services/{id}", salonHandler.UpdateService)
				r.Post("/products", salonHandler.CreateProduct)
				r.Patch("/products/{id}", salonHandler.UpdateProduct)
				r.Delete("/products/{id}", salonHandler.DeleteProduct)
				r.Get("/customers/retention", salonHandler.GetRetentionOverview)
				r.Post("/customers", salonHandler.CreateCustomer)
				r.Patch("/customers/{id}", salonHandler.UpdateCustomer)
				r.Delete("/customers/{id}", salonHandler.DeleteCustomer)
				r.Patch("/customers/{id}/blacklist", salonHandler.UpdateCustomerBlacklist)
				r.Post("/customers/{id}/consents", salonHandler.RecordCustomerConsent)
				r.Post("/customers/{id}/forms", salonHandler.CreateCustomerForm)
				r.Put("/customers/{id}/forms/{formId}", salonHandler.UpdateCustomerForm)
				r.Delete("/customers/{id}/forms/{formId}", salonHandler.DeleteCustomerForm)
				r.Patch("/customers/{id}/sessions/{eventId}", salonHandler.UpdateCustomerSession)
				r.Delete("/customers/{id}/sessions/{eventId}", salonHandler.DeleteCustomerSession)
				r.Get("/customers/{id}/report", salonHandler.GetCustomerReport)
				r.Post("/packages", salonHandler.CreatePackage)
				r.Put("/packages/bundles/{bundleId}", salonHandler.UpdateBundle)
				r.Delete("/packages/bundles/{bundleId}", salonHandler.DeleteBundle)
				r.Patch("/packages/{id}", salonHandler.UpdatePackage)
				r.Delete("/packages/{id}", salonHandler.DeletePackage)
				r.Post("/packages/{id}/freeze", salonHandler.FreezePackage)
				r.Post("/packages/{id}/unfreeze", salonHandler.UnfreezePackage)
				r.Post("/packages/{id}/transfer", salonHandler.TransferPackage)
				r.Post("/appointments", appointmentHandler.Create)
				r.Patch("/appointments/{id}", appointmentHandler.Reschedule)
				r.Delete("/appointments/{id}", appointmentHandler.Delete)
				r.Get("/reports/summary", analyticsHandler.Summary)

				// Cash register, cari receivables, split payments & package cancellation settlements.
				r.Post("/finance/package-sales", financeHandler.CreatePackageSale)
				r.Post("/finance/receivables", financeHandler.CreateReceivable)
				r.Get("/finance/receivables", financeHandler.ListReceivables)
				r.Get("/finance/installments", financeHandler.ListInstallments)
				r.Delete("/finance/receivables/{id}", financeHandler.DeleteReceivable)
				r.Patch("/finance/installments/{id}", financeHandler.UpdateInstallment)
				r.Delete("/finance/installments/{id}", financeHandler.DeleteInstallment)
				r.Post("/finance/payments", financeHandler.RecordPayment)
				r.Delete("/finance/payments/{id}", financeHandler.DeletePayment)
				r.Post("/finance/payments/{id}/refund", financeHandler.RefundPayment)
				r.Get("/finance/payments/{id}/receipt", financeHandler.GetPaymentReceipt)
				r.Put("/finance/payments/{id}/receipt", financeHandler.PutPaymentReceipt)
				r.Delete("/finance/payments/{id}/receipt", financeHandler.DeletePaymentReceipt)
				r.Get("/finance/customers/{id}/ledger", financeHandler.GetCustomerLedger)
				r.Get("/finance/cash-register", financeHandler.GetCashRegisterReport)
				r.Get("/packages/{id}/settlement-preview", financeHandler.PreviewPackageSettlement)
				r.Post("/packages/{id}/settle-cancel", financeHandler.SettleCancelPackage)
				r.Get("/packages/bundles/{bundleId}/settlement-preview", financeHandler.PreviewBundleSettlement)
				r.Post("/packages/bundles/{bundleId}/settle-cancel", financeHandler.SettleCancelBundle)

				// Notification logs & dead-letter job monitoring/retry.
				r.Get("/notifications/logs", workerAdminHandler.ListNotificationLogs)
				r.Get("/notifications/jobs", workerAdminHandler.ListJobs)
				r.Post("/notifications/jobs/{id}/retry", workerAdminHandler.RetryJob)
			})

			// Shared read & status update endpoints (salon_owner, reception, specialist).
			r.Get("/dashboard/summary", salonHandler.DashboardSummary)
			r.Get("/settings/profile", salonHandler.GetTenantProfile)
			r.Get("/settings/working-hours", appointmentHandler.GetWorkingHours)
			r.Get("/availability", appointmentHandler.GetAvailability)
			r.Get("/customers", salonHandler.ListCustomers)
			r.Get("/customers/{id}", salonHandler.GetCustomer)
			r.Get("/customers/{id}/sessions", salonHandler.ListCustomerSessions)
			r.Get("/customers/{id}/consents", salonHandler.ListCustomerConsents)
			r.Get("/customers/{id}/forms", salonHandler.ListCustomerForms)
			r.Get("/services", salonHandler.ListServices)
			r.Get("/products", salonHandler.ListProducts)
			r.Get("/zones", salonHandler.ListZones)
			r.Get("/resources", salonHandler.ListResources)
			r.Get("/packages", salonHandler.ListPackages)
			r.Get("/packages/archived", salonHandler.ListArchivedPackages)
			r.Get("/packages/{id}/events", salonHandler.ListPackageEvents)
			r.Post("/packages/{id}/use-session", salonHandler.UsePackageSession)
			r.Patch("/packages/{id}/next-session", salonHandler.ScheduleNextSession)
			r.Get("/sessions/upcoming", salonHandler.ListUpcomingSessions)
			r.Get("/sessions/completed", salonHandler.ListCompletedSessions)
			r.Get("/sessions/conflicts", salonHandler.CheckSessionConflicts)
			r.Get("/appointments", appointmentHandler.List)
			r.Get("/appointments/{id}", appointmentHandler.Get)
			r.Get("/appointments/{id}/slip", appointmentHandler.GetSlip)
			r.Patch("/appointments/{id}/status", appointmentHandler.UpdateStatus)
		})
	})

	// Platform Super Admin console (standalone, unlinked from public salon login).
	r.Get("/admin", web.AdminPageHandler())
	r.Get("/admin/", web.AdminPageHandler())

	// Embedded salon management frontend panel (single binary SPA).
	r.Handle("/*", web.Handler())

	return r
}
