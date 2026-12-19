package di

import (
	"memoria/internal/adapter/auth"
	"memoria/internal/adapter/billing"
	"memoria/internal/adapter/email"
	"memoria/internal/adapter/http"
	"memoria/internal/adapter/http/handler"
	"memoria/internal/adapter/http/middleware"
	"memoria/internal/adapter/persistence"
	"memoria/internal/adapter/storage"
	"memoria/internal/config"
	"memoria/internal/usecase"
	"os"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stripe/stripe-go/v82"
)

func BuildServer(cfg config.Config) (*echo.Echo, error) {
	e := echo.New()

	// Database
	db, err := persistence.NewDB(cfg)
	if err != nil {
		return nil, err
	}

	// Firebase Auth
	firebaseAuth, err := auth.NewFirebaseAuth(
		cfg.FirebaseProjectID,
		cfg.FirebaseClientEmail,
		cfg.FirebasePrivateKey,
		cfg.AppEnv,
	)
	if err != nil {
		return nil, err
	}

	// S3 Service
	s3Service, err := storage.NewS3Service(
		cfg.AWSRegion,
		cfg.S3Bucket,
		cfg.S3Endpoint,
		cfg.S3AccessKey,
		cfg.S3SecretKey,
		cfg.AWSEndpoint,
	)
	if err != nil {
		return nil, err
	}

	// SES Mailer
	mailer, err := email.NewSESMailer(
		cfg.AWSRegion,
		cfg.S3AccessKey,
		cfg.S3SecretKey,
		cfg.SESFromEmail,
		cfg.FrontendBaseURL,
		cfg.SESInviteTemplatePath,
		cfg.AWSEndpoint,
	)
	if err != nil {
		return nil, err
	}

	// Repositories
	userRepo := persistence.NewUserRepository(db)
	signupProfileRepo := persistence.NewSignupProfileRepository(db)
	inviteRepo := persistence.NewInviteRepository(db)
	groupRepo := persistence.NewGroupRepository(db)
	groupMemberRepo := persistence.NewGroupMemberRepository(db)
	albumRepo := persistence.NewAlbumRepository(db)
	photoRepo := persistence.NewPhotoRepository(db)
	postRepo := persistence.NewPostRepository(db)
	tagRepo := persistence.NewTagRepository(db)
	tripRepo := persistence.NewTripRepository(db)
	itineraryRepo := persistence.NewTripItineraryRepository(db)
	wishlistRepo := persistence.NewTripWishlistRepository(db)
	expenseRepo := persistence.NewTripExpenseRepository(db)
	tripRelationRepo := persistence.NewTripRelationRepository(db)
	tripDetailRepo := persistence.NewTripDetailRepository(db)

	// Usecases
	userUsecase := usecase.NewUserUsecase(userRepo, firebaseAuth)
	groupUsecase := usecase.NewGroupUsecase(groupRepo, groupMemberRepo)
	// Firebase Session Cookie の上限は 14 日
	sessionTTL := 14 * 24 * time.Hour
	authUsecase := usecase.NewAuthUsecase(firebaseAuth, userRepo, signupProfileRepo, cfg.AppEnv, cfg.FirebaseAPIKey, sessionTTL, cfg.FrontendBaseURL, cfg.FirebaseProjectID, cfg.FirebaseAuthEmulatorHost, mailer, cfg.LocalEmailVerificationURL)
	inviteUsecase := usecase.NewInviteUsecase(inviteRepo, userRepo, groupRepo, groupMemberRepo, mailer)
	albumUsecase := usecase.NewAlbumUsecase(albumRepo, photoRepo)
	photoUsecase := usecase.NewPhotoUsecase(photoRepo, albumRepo, s3Service)
	postUsecase := usecase.NewPostUsecase(postRepo, tagRepo, albumRepo, photoRepo)
	tripUsecase := usecase.NewTripUsecase(tripRepo, itineraryRepo, wishlistRepo, expenseRepo, tripRelationRepo, tripDetailRepo, albumRepo, postRepo)
	groupDataUsecase := usecase.NewGroupDataUsecase(db, s3Service)

	// Handlers
	groupHandler := handler.NewGroupHandler(groupUsecase, userUsecase)
	secureCookie := cfg.AppEnv != "local"
	authHandler := handler.NewAuthHandler(authUsecase, secureCookie, sessionTTL, cfg.CookieDomain, cfg.EnableLocalStorageAuth)
	inviteHandler := handler.NewInviteHandler(inviteUsecase, groupUsecase, userUsecase, authUsecase, secureCookie, sessionTTL, cfg.CookieDomain)
	albumHandler := handler.NewAlbumHandler(albumUsecase)
	photoHandler := handler.NewPhotoHandler(photoUsecase)
	postHandler := handler.NewPostHandler(postUsecase)
	tripHandler := handler.NewTripHandler(tripUsecase)
	groupDataHandler := handler.NewGroupDataHandler(groupDataUsecase)

	// Middleware
	authMiddleware := middleware.NewAuthMiddleware(firebaseAuth, userRepo, groupMemberRepo)

	// Register routes
	subscriptions := billing.Handler{DB: db, Secret: os.Getenv("STRIPE_WEBHOOK_SECRET"), Price: os.Getenv("STRIPE_PRICE_ID")}
	if key := os.Getenv("STRIPE_SECRET_KEY"); key != "" {
		subscriptions.Client = stripe.NewClient(key)
		subscriptions.Frontend = cfg.FrontendBaseURL
		subscriptions.Retrieve = subscriptions.Client.V1Subscriptions.Retrieve
	}
	userHandler := handler.NewUserHandler(userUsecase, subscriptions)
	http.RegisterRoutes(
		e,
		subscriptions,
		userHandler,
		groupHandler,
		authHandler,
		inviteHandler,
		albumHandler,
		photoHandler,
		postHandler,
		tripHandler,
		groupDataHandler,
		authMiddleware,
		cfg.FrontendBaseURL,
		cfg.AllowedOrigins,
		cfg.AllowedOriginSuffixes,
		cfg.AppEnv,
	)
	return e, nil
}
