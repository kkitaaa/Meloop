package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/services/common/logging"
	"github.com/meloop/social-service/client"
	"github.com/meloop/social-service/config"
	"github.com/meloop/social-service/controllers"
	"github.com/meloop/social-service/messaging"
	"github.com/meloop/social-service/repositories"
	"github.com/meloop/social-service/routes"
	"github.com/meloop/social-service/services"
)

func main() {
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error {
	logger := logging.New("social-service")
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dbPool, err := repositories.InitDB(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database_connection_failed", "component", "postgres")
		return err
	}
	defer dbPool.Close()
	logger.Info("database_connected", "component", "postgres")

	repository := repositories.NewFriendshipRepository(dbPool, cfg.RedisURL)
	compatRepository := repositories.NewCompatibilityRepository(dbPool)
	publisher := messaging.NewPublisher(cfg.RabbitMQURL)
	outboxCtx, cancelOutbox := context.WithCancel(ctx)
	outboxDone := make(chan struct{})
	go func() {
		defer close(outboxDone)
		messaging.RunOutbox(outboxCtx, publisher, repositories.NewOutboxRepository(dbPool))
	}()
	service := services.NewFriendshipService(repository, publisher, compatRepository)
	mediaResolver := client.NewMediaClient(cfg.MediaServiceURL, cfg.MediaServiceInternalToken)
	controller := controllers.NewFriendshipController(service, mediaResolver)
	authClient := client.NewAuthClient(cfg.AuthServiceURL)
	router := gin.New()
	router.Use(logging.GinMiddleware(logger))
	router.Use(httpresponse.GinRecoveryWithLogger(logger))
	routes.SetupRoutes(router, controller, authClient)
	routes.SetupInternalRoutes(router, controller, cfg.InternalServiceToken)

	logger.Info("service_listening", "port", cfg.Port)
	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-serverErrors:
	}

	shutdownContext, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	if err := server.Shutdown(shutdownContext); err != nil && runErr == nil {
		runErr = err
	}
	cancelShutdown()
	cancelOutbox()
	<-outboxDone
	if runErr != nil {
		logger.Error("service_stopped", "component", "http", "error", runErr)
	}
	return runErr
}
