package main

import (
	"context"
	"log"

	"github.com/gin-gonic/gin"
	"github.com/meloop/services/common/httpresponse"
	"github.com/meloop/services/common/logging"
	"github.com/meloop/services/common/musictrack"
	"github.com/meloop/user-service/config"
	"github.com/meloop/user-service/controllers"
	"github.com/meloop/user-service/repositories"
	"github.com/meloop/user-service/services"
)

func main() {
	logger := logging.New("user-service")
	logger.Info("service_started", "port", 8082)

	ctx := context.Background()
	cfg := config.Load()

	dbPool, err := repositories.InitDB(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Warn("database_connection_failed", "error", err, "url", cfg.DatabaseURL)
	} else {
		defer dbPool.Close()
		logger.Info("database_connected", "url", cfg.DatabaseURL)
	}

	userRepo := repositories.NewUserRepository(dbPool)
	privacyRepo := repositories.NewPrivacyRepository(dbPool)
	notifRepo := repositories.NewNotificationConfigRepository(dbPool)
	inventoryRepo := repositories.NewInventoryRepository(dbPool)
	profileRepo := repositories.NewProfileRepository(dbPool)

	mediaVerifier := services.NewHTTPMediaVerifier(cfg.MediaServiceURL)

	userSrv := services.NewUserService(userRepo)
	privacySrv := services.NewPrivacyService(privacyRepo, userRepo)
	notifSrv := services.NewNotificationConfigService(notifRepo, userRepo)
	inventorySrv := services.NewInventoryService(inventoryRepo, userRepo)
	profileSrv := services.NewProfileService(profileRepo, userRepo, mediaVerifier, privacyRepo)

	accountCtrl := controllers.NewAccountController(userSrv)
	adminCtrl := controllers.NewAdminController(userSrv)
	privacyCtrl := controllers.NewPrivacyController(privacySrv)
	notifCtrl := controllers.NewNotificationController(notifSrv)
	inventoryCtrl := controllers.NewInventoryController(inventorySrv)
	profileCtrl := controllers.NewProfileController(profileSrv)
	musicPreferencesSrv := services.NewMusicPreferencesService(
		repositories.NewMusicPreferencesRepository(dbPool),
		musictrack.NewClient(cfg.MusicServiceURL),
	)
	musicPreferencesCtrl := controllers.NewMusicPreferencesController(musicPreferencesSrv)
	sessionValidator := services.NewHTTPSessionValidator(cfg.AuthServiceURL)

	router := gin.New()
	router.Use(logging.GinMiddleware(logger))
	router.Use(httpresponse.GinRecoveryWithLogger(logger))

	authMiddleware := controllers.AuthRequiredWithSessionValidation(sessionValidator)

	musicPreferences := router.Group("/v1/music/preferences")
	musicPreferences.Use(authMiddleware)
	{
		musicPreferences.GET("", musicPreferencesCtrl.Get)
		musicPreferences.POST("", musicPreferencesCtrl.Add)
		musicPreferences.DELETE("/:type/:item_id", musicPreferencesCtrl.Remove)
	}

	// Rutas existentes de dominio de usuarios
	router.GET("/users", controllers.GetUsers)
	router.POST("/users", controllers.CreateUser)

	// Rutas protegidas de gestión de cuenta (RF-05, RF-08, RF-09)
	protected := router.Group("/users")
	protected.Use(authMiddleware)
	{
		adminRoutes := protected.Group("/admin")
		adminRoutes.Use(controllers.AdminRequiredWithRoleProvider(userRepo))
		{
			adminRoutes.GET("/users", adminCtrl.ListUsers)
			adminRoutes.PATCH("/users/:id/suspend", adminCtrl.SuspendUser)
			adminRoutes.PATCH("/users/:id/reactivate", adminCtrl.ReactivateUser)
			adminRoutes.PATCH("/users/:id/moderation", adminCtrl.UpdateModeratorRole)
		}

		// Gestión de inventario y equipamiento (RF-08 / RF-09 / RN-12)
		protected.GET("/me/inventory", inventoryCtrl.GetInventory)
		protected.PUT("/me/inventory/:id/equip", inventoryCtrl.EquipReward)
		protected.PUT("/me/inventory/:id/unequip", inventoryCtrl.UnequipReward)

		// Datos básicos de cuenta
		protected.GET("/me", accountCtrl.GetAccount)
		protected.PATCH("/me/username", accountCtrl.UpdateUsername)
		protected.POST("/me/email", accountCtrl.RequestEmailChange)

		// Consulta y edición de perfil (RF-06, RF-07)
		protected.GET("/search", profileCtrl.SearchUsers)
		protected.GET("/me/profile", profileCtrl.GetOwnProfile)
		protected.GET("/me/perfil", profileCtrl.GetOwnProfile)
		protected.GET("/:id/profile", profileCtrl.GetUserProfile)
		protected.GET("/:id/perfil", profileCtrl.GetUserProfile)
		protected.PUT("/me/profile", profileCtrl.UpdateProfile)
		protected.PUT("/me/perfil", profileCtrl.UpdateProfile)

		// Configuración de Privacidad (RF-05 / RF-55)
		protected.GET("/me/privacy", privacyCtrl.GetPrivacy)
		protected.PATCH("/me/privacy", privacyCtrl.UpdatePrivacy)
		protected.PUT("/me/privacy", privacyCtrl.UpdatePrivacy)
		protected.GET("/me/privacidad", privacyCtrl.GetPrivacy)
		protected.PATCH("/me/privacidad", privacyCtrl.UpdatePrivacy)

		// Configuración de Notificaciones (RF-05 / RF-52)
		protected.GET("/me/notifications/settings", notifCtrl.GetNotificationSettings)
		protected.PATCH("/me/notifications/settings", notifCtrl.UpdateNotificationSettings)
		protected.PUT("/me/notifications/settings", notifCtrl.UpdateNotificationSettings)
		protected.PATCH("/me/notifications/settings/:tipo", notifCtrl.UpdateSingleSetting)
		protected.GET("/me/notifications", notifCtrl.GetNotificationSettings)
		protected.PATCH("/me/notifications", notifCtrl.UpdateNotificationSettings)
		protected.GET("/me/notificaciones", notifCtrl.GetNotificationSettings)
		protected.PATCH("/me/notificaciones", notifCtrl.UpdateNotificationSettings)
	}

	// Rutas protegidas versionadas v1 bajo /v1/users (RF-07, RF-08, RF-09)
	v1Protected := router.Group("/v1/users")
	v1Protected.Use(authMiddleware)
	{
		// Consulta y edición de perfil (RF-06, RF-07)
		v1Protected.GET("/search", profileCtrl.SearchUsers)
		v1Protected.GET("/me/profile", profileCtrl.GetOwnProfile)
		v1Protected.GET("/me/perfil", profileCtrl.GetOwnProfile)
		v1Protected.GET("/:id/profile", profileCtrl.GetUserProfile)
		v1Protected.GET("/:id/perfil", profileCtrl.GetUserProfile)
		v1Protected.PUT("/me/profile", profileCtrl.UpdateProfile)
		v1Protected.PUT("/me/perfil", profileCtrl.UpdateProfile)

		// Gestión de inventario y equipamiento (RF-08 / RF-09 / RN-12)
		v1Protected.GET("/me/inventory", inventoryCtrl.GetInventory)
		v1Protected.PUT("/me/inventory/:id/equip", inventoryCtrl.EquipReward)
		v1Protected.PUT("/me/inventory/:id/unequip", inventoryCtrl.UnequipReward)
	}

	// Búsqueda real de usuarios bajo /v1/search/users
	v1Search := router.Group("/v1/search")
	v1Search.Use(authMiddleware)
	{
		v1Search.GET("/users", profileCtrl.SearchUsers)
	}

	logger.Info("service_listening", "port", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		logger.Error("service_stopped", "error", err)
		log.Fatal(err)
	}
}
