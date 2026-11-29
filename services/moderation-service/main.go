package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/moderation-service/client"
	"github.com/meloop/moderation-service/config"
	"github.com/meloop/moderation-service/controllers"
	"github.com/meloop/moderation-service/messaging"
	"github.com/meloop/moderation-service/repositories"
	"github.com/meloop/moderation-service/routes"
	"github.com/meloop/moderation-service/services"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/services/common/logging"
)

func main() {
	logger := logging.New("moderation-service")
	if err := run(logger); err != nil {
		logger.Error("service_stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger interface {
	Info(string, ...any)
	Error(string, ...any)
}) error {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := repositories.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer db.Close()

	reportRepository := repositories.NewReportRepository(db)
	publisher := messaging.NewPublisher(cfg.RabbitMQURL)
	escalationService := services.NewReportEscalationService(reportRepository, publisher, nil)
	go escalationService.Run(ctx, cfg.EscalationInterval, func(err error) { logger.Error("escalate_overdue_reports_failed", "error", err) })
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				jobCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				events, e := reportRepository.PendingEvents(jobCtx, 50)
				if e == nil {
					for _, event := range events {
						if e = publisher.PublishEvent(jobCtx, event.Type, event.Payload); e != nil {
							break
						}
						if e = reportRepository.MarkEventPublished(jobCtx, event.ID); e != nil {
							break
						}
					}
				}
				if e != nil {
					logger.Error("moderation_outbox_dispatch_failed", "error", e)
				}
				cancel()
			}
		}
	}()
	detector, err := services.NewTermDetector(cfg.BannedTermsPath)
	if err != nil {
		return fmt.Errorf("load banned terms: %w", err)
	}
	automaticReports := services.NewAutomaticReportService(db, detector)
	go func() {
		if err := messaging.Run(ctx, cfg.RabbitMQURL, automaticReports); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("moderation_content_consumer_stopped", "error", err)
		}
	}()
	reportService := services.NewReportActionService(reportRepository, reportRepository, client.NewActionEffects(cfg.PostServiceURL, cfg.UserServiceURL, cfg.InternalServiceToken))
	controller := controllers.NewReportController(reportService)
	reportSubmission := controllers.NewReportSubmissionController(services.NewReportCreationService(reportRepository))
	sanctionRepository := repositories.NewSanctionRepository(db)
	sanctionService := services.NewSanctionService(sanctionRepository, cfg.TempRestrictionDuration)
	sanctionController := controllers.NewSanctionController(sanctionService, cfg.UserServiceURL)
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				jobCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				if err := sanctionService.ClearExpiredRestrictions(jobCtx); err != nil {
					logger.Error("clear_expired_sanctions_failed", "error", err)
				}
				cancel()
			}
		}
	}()
	router := gin.New()
	router.Use(logging.GinMiddleware(logging.New("moderation-service")))
	router.Use(httpresponse.GinRecoveryWithLogger(logging.New("moderation-service")))
	routes.SetupRoutes(router, controller, client.NewAuthClient(cfg.AuthServiceURL), reportSubmission, sanctionController)

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.ListenAndServe()
	}()
	logger.Info("service_started", "port", cfg.Port)

	var runErr error
	select {
	case <-ctx.Done():
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			runErr = fmt.Errorf("HTTP server stopped: %w", err)
		}
	}

	stop()
	shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownContext); err != nil && runErr == nil {
		runErr = fmt.Errorf("shut down HTTP server: %w", err)
	}
	return runErr
}
