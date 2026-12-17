package api

import (
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/swarup/medicine_tracker/backend/internal/auth"
	"github.com/swarup/medicine_tracker/backend/internal/config"
	"github.com/swarup/medicine_tracker/backend/internal/lookup"
	"github.com/swarup/medicine_tracker/backend/internal/model"
	"github.com/swarup/medicine_tracker/backend/internal/notify"
)

// Server bundles dependencies for all HTTP endpoints.
type Server struct {
	db       *sql.DB
	cfg      config.Config
	auth     *auth.Service
	passkeys *auth.PasskeyService
	lookup   *lookup.Service
	notifier notify.Sender
}

// NewRouter builds the Chi router with API routes and SPA static file fallback.
func NewRouter(
	db *sql.DB,
	cfg config.Config,
	authSvc *auth.Service,
	passkeySvc *auth.PasskeyService,
	lookupSvc *lookup.Service,
	notifier notify.Sender,
) http.Handler {
	s := &Server{
		db:       db,
		cfg:      cfg,
		auth:     authSvc,
		passkeys: passkeySvc,
		lookup:   lookupSvc,
		notifier: notifier,
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)

	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/health", s.handleHealth)
		api.Get("/setup/status", s.handleSetupStatus)
		api.Post("/setup", s.handleSetup)

		api.Post("/auth/login", s.handleLogin)
		api.Post("/auth/logout", s.handleLogout)
		api.Post("/auth/passkeys/login/begin", s.handlePasskeyLoginBegin)
		api.Post("/auth/passkeys/login/finish", s.handlePasskeyLoginFinish)

		api.Get("/invites/{token}", s.handleCheckInvite)
		api.Post("/invites/accept", s.handleAcceptInvite)

		api.Group(func(authed chi.Router) {
			authed.Use(authSvc.RequireAuth)

			authed.Get("/auth/me", s.handleMe)
			authed.Get("/me/passkeys", s.handleListMyPasskeys)
			authed.Delete("/me/passkeys/{id}", s.handleDeleteMyPasskey)
			authed.Post("/auth/passkeys/register/begin", s.handlePasskeyRegisterBegin)
			authed.Post("/auth/passkeys/register/finish", s.handlePasskeyRegisterFinish)

			authed.Get("/categories", s.handleListCategories)
			authed.Get("/locations", s.handleListLocations)
			authed.Get("/dashboard", s.handleDashboard)
			authed.Get("/inventory", s.handleInventory)
			authed.Get("/lookup", s.handleLookup)
			authed.Get("/activity", s.handleListActivity)
			authed.Get("/export/inventory.json", s.handleExportInventoryJSON)

			authed.Get("/me/notifications", s.handleListMyNotifications)
			authed.Post("/me/notifications", s.handleCreateMyNotification)
			authed.Patch("/me/notifications/{id}", s.handleUpdateMyNotification)
			authed.Delete("/me/notifications/{id}", s.handleDeleteMyNotification)
			authed.Post("/me/notifications/{id}/test", s.handleTestNotification)

			authed.Group(func(writers chi.Router) {
				writers.Use(auth.RequireRole(model.RoleAdmin, model.RoleMember))
				writers.Post("/locations", s.handleCreateLocation)
				writers.Post("/lookup/llm", s.handleLookupLLM)
				writers.Post("/lookup/image", s.handleLookupImage)
				writers.Post("/batches", s.handleCreateBatch)
				writers.Patch("/batches/{id}", s.handleUpdateBatch)
				writers.Post("/batches/{id}/consume", s.handleConsumeBatch)
				writers.Post("/batches/{id}/restock", s.handleRestockBatch)
				writers.Post("/batches/{id}/dispose", s.handleDisposeBatch)
				writers.Patch("/groups/{id}", s.handleUpdateGroup)
			})

			authed.Group(func(admins chi.Router) {
				admins.Use(auth.RequireRole(model.RoleAdmin))
				admins.Get("/users", s.handleListUsers)
				admins.Post("/users", s.handleCreateUser)
				admins.Patch("/users/{id}", s.handleUpdateUser)
				admins.Get("/invites", s.handleListInvites)
				admins.Post("/invites", s.handleCreateInvite)

				admins.Post("/categories", s.handleCreateCategory)
				admins.Patch("/categories/{id}", s.handleUpdateCategory)
				admins.Delete("/categories/{id}", s.handleDeleteCategory)

				admins.Patch("/locations/{id}", s.handleUpdateLocation)
				admins.Delete("/locations/{id}", s.handleDeleteLocation)
				admins.Post("/locations/merge", s.handleMergeLocations)

				admins.Get("/admin/catalog/stats", s.handleCatalogStats)
				admins.Post("/admin/catalog/import", s.handleImportCatalogCSV)
				admins.Get("/admin/catalog/export.csv", s.handleExportCatalogCSV)
				admins.Post("/admin/catalog/export", s.handleMergeExportCatalogCSV)
				admins.Delete("/admin/catalog", s.handleClearCatalog)
				admins.Get("/admin/settings", s.handleGetAdminSettings)
				admins.Patch("/admin/settings", s.handleUpdateAdminSettings)
				admins.Get("/admin/ai/settings", s.handleGetAISettings)
				admins.Patch("/admin/ai/settings", s.handleUpdateAISettings)
				admins.Post("/admin/ai/test", s.handleTestAIProvider)
				admins.Post("/admin/ai/models", s.handleProbeAIModels)
				admins.Get("/admin/backup.db", s.handleDownloadDBBackup)
			})
		})

		api.NotFound(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusNotFound, "endpoint not found")
		})
	})

	r.Get("/*", s.handleSPA)
	return r
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "endpoint not found")
		return
	}

	staticDir := s.cfg.StaticDir
	if staticDir == "" {
		http.NotFound(w, r)
		return
	}

	cleanPath := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
	if cleanPath == "." || cleanPath == "" {
		cleanPath = "index.html"
	}

	candidate := filepath.Join(staticDir, cleanPath)
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		http.ServeFile(w, r, candidate)
		return
	}

	indexFile := filepath.Join(staticDir, "index.html")
	if _, err := os.Stat(indexFile); err == nil {
		http.ServeFile(w, r, indexFile)
		return
	}

	http.NotFound(w, r)
}
