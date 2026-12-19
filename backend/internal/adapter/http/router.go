package http

import (
	"memoria/internal/adapter/billing"
	"memoria/internal/domain/model"
	"net/http"
	"net/url"
	"strings"

	"memoria/internal/adapter/http/handler"
	customMiddleware "memoria/internal/adapter/http/middleware"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

func RegisterRoutes(
	e *echo.Echo,
	billingHandler billing.Handler,
	userHandler *handler.UserHandler,
	groupHandler *handler.GroupHandler,
	authHandler *handler.AuthHandler,
	inviteHandler *handler.InviteHandler,
	albumHandler *handler.AlbumHandler,
	photoHandler *handler.PhotoHandler,
	postHandler *handler.PostHandler,
	tripHandler *handler.TripHandler,
	groupDataHandler *handler.GroupDataHandler,
	authMiddleware *customMiddleware.AuthMiddleware,
	frontendBaseURL string,
	allowedOriginsRaw string,
	allowedOriginSuffixesRaw string,
	appEnv string,
) {
	// Middleware
	e.Use(middleware.Logger())
	e.Use(middleware.Recover())
	allowedOrigins := []string{
		"http://localhost:3000",
		"http://127.0.0.1:3000",
	}
	if frontendBaseURL != "" {
		allowedOrigins = append(allowedOrigins, strings.TrimRight(frontendBaseURL, "/"))
	}
	if allowedOriginsRaw != "" {
		for _, origin := range strings.Split(allowedOriginsRaw, ",") {
			trimmed := strings.TrimSpace(origin)
			if trimmed != "" {
				allowedOrigins = append(allowedOrigins, strings.TrimRight(trimmed, "/"))
			}
		}
	}
	allowedOriginSuffixes := []string{}
	if allowedOriginSuffixesRaw != "" {
		for _, suffix := range strings.Split(allowedOriginSuffixesRaw, ",") {
			trimmed := strings.TrimSpace(suffix)
			if trimmed == "" {
				continue
			}
			if !strings.HasPrefix(trimmed, ".") {
				trimmed = "." + trimmed
			}
			allowedOriginSuffixes = append(allowedOriginSuffixes, trimmed)
		}
	}
	allowedOriginSet := map[string]struct{}{}
	for _, origin := range allowedOrigins {
		allowedOriginSet[strings.TrimRight(origin, "/")] = struct{}{}
	}
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOriginFunc: func(origin string) (bool, error) {
			if origin == "" {
				return false, nil
			}
			trimmed := strings.TrimRight(origin, "/")
			if _, ok := allowedOriginSet["*"]; ok {
				return true, nil
			}
			_, ok := allowedOriginSet[trimmed]
			if ok {
				return true, nil
			}

			parsed, err := url.Parse(trimmed)
			if err != nil || parsed.Host == "" {
				return false, nil
			}
			host := parsed.Hostname()
			if host == "" {
				return false, nil
			}
			for _, suffix := range allowedOriginSuffixes {
				if suffix == "" {
					continue
				}
				if host == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(host, suffix) {
					return true, nil
				}
			}
			return false, nil
		},
		AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions},
		AllowHeaders:     []string{echo.HeaderOrigin, echo.HeaderContentType, echo.HeaderAccept, echo.HeaderAuthorization, "X-Group-ID"},
		ExposeHeaders:    []string{echo.HeaderContentDisposition},
		AllowCredentials: true,
	}))

	// Health check
	e.GET("/health", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	// API routes
	api := e.Group("/api")
	api.POST("/webhooks/stripe", billingHandler.Webhook)

	// Auth
	api.POST("/login", authHandler.Login)
	api.POST("/signup", authHandler.Signup)
	api.POST("/logout", authHandler.Logout)
	api.POST("/refresh", authHandler.Refresh)
	if appEnv == "local" {
		api.GET("/dev/auth/verify-email", authHandler.VerifyEmail)
	}

	// Public invite routes
	api.GET("/invites/:token", inviteHandler.VerifyInvite)
	api.POST("/invites/:token/signup", inviteHandler.SignupInvite)

	// Protected routes
	protected := api.Group("", authMiddleware.RequireAuth)
	protected.GET("/me", userHandler.GetMe)
	protected.POST("/subscriptions/checkout", billingHandler.Session(false))
	protected.POST("/subscriptions/portal", billingHandler.Session(true))
	protected.GET("/me/subscription", func(c echo.Context) error {
		user, ok := c.Get("user").(*model.User)
		if !ok || user == nil {
			return c.NoContent(http.StatusUnauthorized)
		}
		return billingHandler.Get(c, user.ID)
	})
	protected.PATCH("/me", userHandler.UpdateMe)
	protected.POST("/invites/:token/accept", inviteHandler.AcceptInvite)
	protected.POST("/invites/:token/decline", inviteHandler.DeclineInvite)
	protected.GET("/groups", groupHandler.GetMyGroups)
	protected.POST("/groups", groupHandler.CreateGroup)
	protected.GET("/groups/:id/members", groupHandler.GetGroupMembers)
	protected.DELETE("/groups/:id", groupDataHandler.DeleteGroup)
	protected.GET("/account-data/export", groupDataHandler.ExportAccount)
	protected.POST("/account-data/import", groupDataHandler.ImportAccount)

	// Group-scoped routes (require group membership)
	group := api.Group("", authMiddleware.RequireGroup)

	// Group invites
	group.POST("/invites", inviteHandler.CreateInvite)
	group.GET("/invites", inviteHandler.GetGroupInvites)
	group.DELETE("/invites/:id", inviteHandler.DeleteInvite)

	// Album routes
	group.GET("/albums", albumHandler.GetAllAlbums)
	group.POST("/albums", albumHandler.CreateAlbum)
	group.GET("/albums/:id", albumHandler.GetAlbum)
	group.PATCH("/albums/:id", albumHandler.UpdateAlbum)
	group.DELETE("/albums/:id", albumHandler.DeleteAlbum)

	// Photo routes
	group.GET("/albums/:id/photos", albumHandler.GetAlbumPhotos)
	group.POST("/albums/:id/photos/presign", photoHandler.GeneratePresignedURL)
	group.POST("/albums/:id/photos", photoHandler.CreatePhoto)
	group.DELETE("/photos/:id", photoHandler.DeletePhoto)

	// Post routes
	group.GET("/posts", postHandler.GetAllPosts)
	group.POST("/posts", postHandler.CreatePost)
	group.GET("/posts/:id", postHandler.GetPost)
	group.PATCH("/posts/:id", postHandler.UpdatePost)
	group.DELETE("/posts/:id", postHandler.DeletePost)

	// Post relations
	group.POST("/posts/:id/albums", postHandler.AddAlbum)
	group.DELETE("/posts/:id/albums/:albumId", postHandler.RemoveAlbum)
	group.POST("/posts/:id/photos", postHandler.AddPhoto)
	group.DELETE("/posts/:id/photos/:photoId", postHandler.RemovePhoto)

	// Likes & Comments
	group.POST("/posts/:id/likes", postHandler.AddLike)
	group.DELETE("/posts/:id/likes", postHandler.RemoveLike)
	group.GET("/posts/:id/comments", postHandler.GetComments)
	group.POST("/posts/:id/comments", postHandler.CreateComment)
	group.DELETE("/comments/:id", postHandler.DeleteComment)

	// Tags
	group.GET("/tags", postHandler.GetAllTags)

	// Trip routes
	group.GET("/trips", tripHandler.GetAllTrips)
	group.POST("/trips", tripHandler.CreateTrip)
	group.GET("/trips/:id", tripHandler.GetTrip)
	group.PATCH("/trips/:id", tripHandler.UpdateTrip)
	group.DELETE("/trips/:id", tripHandler.DeleteTrip)
	group.GET("/trips/:id/schedule", tripHandler.GetSchedule)
	group.PUT("/trips/:id/schedule", tripHandler.UpdateSchedule)
	group.GET("/trips/:id/transports", tripHandler.GetTransports)
	group.PUT("/trips/:id/transports", tripHandler.UpdateTransports)
	group.GET("/trips/:id/lodgings", tripHandler.GetLodgings)
	group.PUT("/trips/:id/lodgings", tripHandler.UpdateLodgings)
	group.GET("/trips/:id/budget", tripHandler.GetBudget)
	group.PUT("/trips/:id/budget", tripHandler.UpdateBudget)

	// Admin routes
	admin := api.Group("", authMiddleware.RequireAdmin)

	// User management (admin only)
	admin.GET("/users", userHandler.GetAllUsers)
	admin.GET("/users/:id", userHandler.GetUser)
	admin.PATCH("/users/:id/role", userHandler.UpdateUserRole)
	admin.PATCH("/users/:id/complimentary-premium", billingHandler.SetComplimentary)
	admin.DELETE("/users/:id", userHandler.DeleteUser)
}
