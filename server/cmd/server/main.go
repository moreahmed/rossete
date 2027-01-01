package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"rossete/internal/features/accounts"
	"rossete/internal/features/canvases"
	"rossete/internal/features/cards"
	"rossete/internal/features/contentblocks"
	"rossete/internal/features/documents"
	"rossete/internal/features/media"
	"rossete/internal/features/relationships"
	"rossete/internal/features/relationtrees"
	"rossete/internal/features/search"
	"rossete/internal/features/timelines"
	"rossete/internal/features/worlds"
	"rossete/internal/platform/config"
	"rossete/internal/platform/httpapi"
	"rossete/internal/platform/httpx"
	"rossete/internal/platform/llm"
	"rossete/migrations"

	_ "github.com/lib/pq"
)

const (
	demoWorldID = "33333333-3333-4333-8333-333333333333"
)

func main() {
	logger := log.New(os.Stdout, "", log.LstdFlags|log.LUTC)
	cfg, err := config.Load()
	if err != nil {
		logger.Fatalf("configuration load failed: %v", err)
	}

	if cfg.DatabaseURL == "" {
		logger.Fatal("database configuration missing: set ROSSETE_DATABASE_URL to a PostgreSQL connection URL")
	}
	if len(cfg.TokenSecret) < 32 {
		logger.Fatal("token signing secret missing or too short: ROSSETE_TOKEN_SECRET must be a stable secret of at least 32 characters")
	}
	if cfg.MediaDir == "" {
		logger.Fatal("media storage configuration missing: set ROSSETE_MEDIA_DIR to a persistent directory for uploaded media")
	}
	mediaBlobStore, err := media.NewLocalBlobStore(cfg.MediaDir)
	if err != nil {
		logger.Fatalf("initialize media storage: %v", err)
	}

	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		logger.Fatalf("open PostgreSQL connection: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	dbCtx, dbCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := db.PingContext(dbCtx); err != nil {
		dbCancel()
		logger.Fatalf("connect to PostgreSQL: %v", err)
	}
	if err := migrations.Apply(dbCtx, db); err != nil {
		dbCancel()
		logger.Fatalf("apply PostgreSQL migrations: %v", err)
	}
	cardRepo := cards.NewPostgresRepository(db)
	if err := cardRepo.PublishSystemCatalog(dbCtx); err != nil {
		dbCancel()
		logger.Fatalf("publish the system Card catalog: %v", err)
	}
	dbCancel()

	repo := accounts.NewPostgresRepository(db)
	worldRepo := worlds.NewPostgresRepository(db)

	// Super-admin bootstrap is the only built-in provisioning path. It fails
	// clearly when no super_admin exists and the deployment credentials are
	// missing or incomplete, and never resets an existing account on restart.
	if _, created, err := accounts.BootstrapSuperAdmin(context.Background(), repo, accounts.PBKDF2Hasher{}, cfg.SuperAdminUsername, cfg.SuperAdminPassword); err != nil {
		logger.Fatalf("super-admin bootstrap failed: %v", err)
	} else if created {
		logger.Printf("bootstrapped super_admin account %s", cfg.SuperAdminUsername)
	}

	// The startup validation above requires a stable signing secret so access
	// tokens remain verifiable after a restart.
	authManager := accounts.NewAuthManager(repo, accounts.NewPostgresSessionStore(db), cfg.TokenSecret)

	worldChecker := worlds.NewChecker()
	worldChecker.AddWorld(demoWorldID)
	worldChecker.SetStore(worldRepo)

	publisher := &accounts.LogEventPublisher{Logger: logger}
	service := accounts.NewService(repo, publisher, worldChecker)
	service.SetSessionRevoker(authManager)
	handler := accounts.NewHandler(service, authManager, logger)

	worldService := worlds.NewService(worldRepo, &worlds.LogEventPublisher{Logger: logger})
	worldHandler := worlds.NewHandler(worldService, authManager, logger)

	documentRepo := documents.NewPostgresRepository(db)
	documentService := documents.NewService(documentRepo, worldRepo, nil, &documents.LogEventPublisher{Logger: logger})
	documentHandler := documents.NewHandler(documentService, authManager, logger)

	mediaRepo := media.NewPostgresRepository(db)
	mediaService := media.NewService(mediaRepo, worldRepo, mediaBlobStore, cfg.MediaMaxUploadBytes)
	mediaService.SetDocumentAccess(documentService)
	mediaService.AddUsageProvider(media.NewCardsUsageProvider(cardRepo, documentService))
	mediaHandler := media.NewHandler(mediaService, authManager, logger)

	cardService := cards.NewService(cardRepo, worldRepo, &cards.LogEventPublisher{Logger: logger})
	cardService.SetDocumentAccess(documentService)
	cardService.SetMediaResolver(mediaService)
	cardHandler := cards.NewHandler(cardService, authManager, logger)
	relationshipService := relationships.NewService(relationships.NewPostgresRepository(db), cardService)
	relationshipHandler := relationships.NewHandler(relationshipService, authManager)

	contentBlockRepo := contentblocks.NewPostgresRepository(db)
	contentBlockProviders := contentblocks.NewDefaultRegistry(mediaService)
	canvasService := canvases.NewService(canvases.NewPostgresRepository(db), worldRepo, cardService, mediaService)
	canvasHandler := canvases.NewHandler(canvasService, authManager)
	contentBlockProviders.Register(canvases.NewBlockProvider(canvasService))
	timelineService := timelines.NewService(timelines.NewPostgresRepository(db), worldRepo, cardService, mediaService, documentService)
	contentBlockProviders.Register(timelines.NewBlockProvider(timelineService))
	timelineHandler := timelines.NewHandler(timelineService, authManager)
	relationTreeService := relationtrees.NewService(relationtrees.NewPostgresRepository(db), worldRepo, cardService, relationshipService, mediaService)
	relationTreeHandler := relationtrees.NewHandler(relationTreeService, authManager)
	contentBlockService := contentblocks.NewService(contentBlockRepo, documentService, contentBlockProviders)
	contentBlockService.SetMediaAccess(mediaService)
	contentBlockService.SetCardAccess(cardService)
	contentBlockService.SetMentionDetection(cardService, worldService)
	llmProvider, err := llm.New(cfg.LLM)
	if err != nil {
		logger.Fatalf("initialize LLM integration: %v", err)
	}
	contentBlockService.SetEntityExtractor(contentblocks.NewLLMEntityExtractor(llmProvider))
	contentBlockHandler := contentblocks.NewHandler(contentBlockService, authManager, logger)

	searchRepo := search.NewPostgresRepository(db)
	searchService := search.NewService(searchRepo, documentService, cfg.TokenSecret)
	searchHandler := search.NewHandler(searchService, authManager, logger)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	handler.Register(mux)
	worldHandler.Register(mux)
	documentHandler.Register(mux)
	mediaHandler.Register(mux)
	cardHandler.Register(mux)
	relationshipHandler.Register(mux)
	contentBlockHandler.Register(mux)
	searchHandler.Register(mux)
	canvasHandler.Register(mux)
	timelineHandler.Register(mux)
	relationTreeHandler.Register(mux)

	root := httpapi.Correlation(
		httpapi.Recover(logger)(
			httpapi.CORS(cfg.CORSOrigins)(mux),
		),
	)

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           root,
		ReadHeaderTimeout: 5 * time.Second,
		// Media uploads can be up to 20 MiB; allow enough time to stream them.
		ReadTimeout:  2 * time.Minute,
		WriteTimeout: 2 * time.Minute,
		IdleTimeout:  60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go searchRepo.RunIndexer(ctx, logger)

	go func() {
		logger.Printf("rossete account server listening on %s", cfg.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Fatalf("http server failed: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Printf("graceful shutdown failed: %v", err)
	}
}
