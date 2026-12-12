package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"salon-saas/internal/auth"
	"salon-saas/internal/finance"
	"salon-saas/internal/httpx"
	"salon-saas/internal/localstore"
	"salon-saas/internal/middleware"
	"salon-saas/internal/salon"
	"salon-saas/web"
)

var (
	localTenantID = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	localUserID   = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	e164Regex     = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
)

// Server exposes the full minimalist Salon Takip API + embedded SPA over local disk storage.
type Server struct {
	store        *localstore.Store
	tokenManager *auth.TokenManager
	logger       *slog.Logger
	onShutdown   func()
}

// NewServer initializes the local desktop server and ensures a persistent HMAC session key exists.
func NewServer(store *localstore.Store, logger *slog.Logger, onShutdown func()) (*Server, error) {
	var sessionKey string
	if err := store.Update(func(snap *localstore.Snapshot) error {
		if strings.TrimSpace(snap.Auth.SessionKey) == "" {
			buf := make([]byte, 32)
			if _, err := rand.Read(buf); err != nil {
				return err
			}
			snap.Auth.SessionKey = hex.EncodeToString(buf)
		}
		sessionKey = snap.Auth.SessionKey
		return nil
	}); err != nil {
		return nil, fmt.Errorf("init local session key: %w", err)
	}

	return &Server{
		store:        store,
		tokenManager: auth.NewTokenManager(sessionKey, 7*24*time.Hour),
		logger:       logger,
		onShutdown:   onShutdown,
	}, nil
}

// Router returns the complete HTTP handler for local desktop mode.
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(chiMiddleware.RequestID)
	r.Use(middleware.SecurityHeaders)
	r.Use(middleware.Recoverer(s.logger))
	r.Use(chiMiddleware.Timeout(30 * time.Second))

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{
			"status": "ok",
			"mode":   "desktop",
		})
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/auth/config", s.AuthConfig)
		r.Post("/auth/desktop-setup", s.DesktopSetup)
		r.Post("/auth/desktop-login", s.DesktopLogin)

		r.Group(func(r chi.Router) {
			r.Use(auth.AuthenticateWithValidator(s.tokenManager, s.validateLocalSession))

			r.Get("/auth/me", s.Me)
			r.Post("/auth/logout-all", s.LogoutAll)
			r.Post("/auth/desktop-password", s.ChangePassword)

			// Desktop backup / restore / reset / clean exit
			r.Get("/desktop/info", s.DesktopInfo)
			r.Get("/desktop/backup", s.DownloadBackup)
			r.Post("/desktop/restore", s.RestoreBackup)
			r.Post("/desktop/reset", s.ResetSalon)
			r.Post("/desktop/shutdown", s.Shutdown)

			// Salon branding profile
			r.Get("/settings/profile", s.GetProfile)
			r.Put("/settings/profile", s.PutProfile)

			// Services & body zones
			r.Get("/services", s.ListServices)
			r.Post("/services", s.CreateService)
			r.Delete("/services/{id}", s.DeleteService)

			r.Get("/zones", s.ListZones)
			r.Post("/zones", s.CreateZone)
			r.Post("/zones/seed-defaults", s.SeedDefaultZones)
			r.Delete("/zones/{id}", s.DeleteZone)

			// Customers, sessions, forms, and reports
			r.Get("/customers", s.ListCustomers)
			r.Post("/customers", s.CreateCustomer)
			r.Get("/customers/{id}", s.GetCustomer)
			r.Patch("/customers/{id}", s.UpdateCustomer)
			r.Delete("/customers/{id}", s.DeleteCustomer)
			r.Get("/customers/{id}/report", s.GetCustomerReport)
			r.Get("/customers/{id}/sessions", s.ListCustomerSessions)
			r.Patch("/customers/{id}/sessions/{eventId}", s.UpdateCustomerSession)
			r.Delete("/customers/{id}/sessions/{eventId}", s.DeleteCustomerSession)

			r.Get("/customers/{id}/forms", s.ListCustomerForms)
			r.Post("/customers/{id}/forms", s.CreateCustomerForm)
			r.Put("/customers/{id}/forms/{formId}", s.UpdateCustomerForm)
			r.Delete("/customers/{id}/forms/{formId}", s.DeleteCustomerForm)

			// Packages
			r.Get("/packages", s.ListPackages)
			r.Post("/packages", s.CreatePackage)
			r.Patch("/packages/{id}", s.UpdatePackage)
			r.Delete("/packages/{id}", s.DeletePackage)
			r.Post("/packages/{id}/use-session", s.UsePackageSession)

			// Finance (package sales, receivables, installments, payments, receipts, ledger)
			r.Post("/finance/package-sales", s.CreatePackageSale)
			r.Get("/finance/receivables", s.ListReceivables)
			r.Delete("/finance/receivables/{id}", s.DeleteReceivable)
			r.Patch("/finance/installments/{id}", s.UpdateInstallment)
			r.Delete("/finance/installments/{id}", s.DeleteInstallment)
			r.Post("/finance/payments", s.RecordPayment)
			r.Get("/finance/payments/{id}/receipt", s.GetPaymentReceipt)
			r.Put("/finance/payments/{id}/receipt", s.PutPaymentReceipt)
			r.Delete("/finance/payments/{id}/receipt", s.DeletePaymentReceipt)
			r.Get("/finance/customers/{id}/ledger", s.GetCustomerLedger)
		})
	})

	r.Handle("/*", web.Handler())
	return r
}

func (s *Server) validateLocalSession(_ context.Context, claims auth.Claims) bool {
	var valid bool
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		valid = snap.Auth.PasswordHash != "" && claims.TokenVersion == snap.Auth.TokenVersion
		return nil
	})
	return valid
}

func (s *Server) generateLocalToken(tokenVer int) (string, error) {
	tok, _, err := s.tokenManager.Generate(auth.Claims{
		UserID:       localUserID,
		TenantID:     localTenantID,
		Role:         auth.RoleSalonOwner,
		Email:        "yerel@salon",
		TokenVersion: tokenVer,
	})
	return tok, err
}

func (s *Server) setSessionCookie(w http.ResponseWriter, tok string) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		Secure:   false, // Strictly localhost 127.0.0.1 desktop app
		SameSite: http.SameSiteLaxMode,
		MaxAge:   7 * 24 * 3600,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// ============================================================================
// Local Desktop Auth
// ============================================================================

func (s *Server) AuthConfig(w http.ResponseWriter, r *http.Request) {
	var needsSetup bool
	var salonName string
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		needsSetup = strings.TrimSpace(snap.Auth.PasswordHash) == ""
		salonName = snap.Auth.SalonName
		if strings.TrimSpace(salonName) == "" {
			salonName = snap.Profile.DisplayName
		}
		return nil
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"allow_public_registration": false,
		"desktop_mode":              true,
		"needs_setup":               needsSetup,
		"salon_name":                salonName,
	})
}

func (s *Server) DesktopSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SalonName string `json:"salon_name"`
		Password  string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.SalonName = strings.TrimSpace(req.SalonName)
	if req.SalonName == "" {
		req.SalonName = "Güzellik Salonu"
	}
	if len(req.Password) < 4 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "Şifre en az 4 karakter olmalıdır")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), 10)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "şifre oluşturulamadı")
		return
	}

	var tokenVer int
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		if strings.TrimSpace(snap.Auth.PasswordHash) != "" {
			return localstore.ErrConflict
		}
		snap.Auth.SalonName = req.SalonName
		snap.Auth.PasswordHash = string(hash)
		snap.Auth.TokenVersion = 1
		if strings.TrimSpace(snap.Profile.DisplayName) == "" {
			snap.Profile.DisplayName = req.SalonName
		}
		tokenVer = snap.Auth.TokenVersion
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrConflict) {
			httpx.WriteError(w, http.StatusConflict, "already_configured", "Yerel şifre zaten belirlenmiş")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "kurulum kaydedilemedi")
		return
	}

	tok, err := s.generateLocalToken(tokenVer)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "oturum oluşturulamadı")
		return
	}
	s.setSessionCookie(w, tok)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"user": map[string]any{
			"id":        localUserID,
			"tenant_id": localTenantID,
			"full_name": req.SalonName,
			"email":     "yerel@salon",
			"role":      auth.RoleSalonOwner,
		},
	})
}

func (s *Server) DesktopLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var authCfg localstore.AuthConfig
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		authCfg = snap.Auth
		return nil
	})
	if strings.TrimSpace(authCfg.PasswordHash) == "" {
		httpx.WriteError(w, http.StatusBadRequest, "needs_setup", "Önce yerel kurulum yapılmalıdır")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(authCfg.PasswordHash), []byte(req.Password)); err != nil {
		httpx.WriteError(w, http.StatusUnauthorized, "invalid_credentials", "Hatalı şifre")
		return
	}

	tok, err := s.generateLocalToken(authCfg.TokenVersion)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "oturum oluşturulamadı")
		return
	}
	s.setSessionCookie(w, tok)
	name := authCfg.SalonName
	if name == "" {
		name = "MinimalDerma"
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":        localUserID,
			"tenant_id": localTenantID,
			"full_name": name,
			"email":     "yerel@salon",
			"role":      auth.RoleSalonOwner,
		},
	})
}

func (s *Server) Me(w http.ResponseWriter, r *http.Request) {
	var name string
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		name = snap.Profile.DisplayName
		if strings.TrimSpace(name) == "" {
			name = snap.Auth.SalonName
		}
		if strings.TrimSpace(name) == "" {
			name = "MinimalDerma"
		}
		return nil
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":        localUserID,
			"tenant_id": localTenantID,
			"full_name": name,
			"email":     "yerel@salon",
			"role":      auth.RoleSalonOwner,
		},
	})
}

func (s *Server) LogoutAll(w http.ResponseWriter, r *http.Request) {
	_ = s.store.Update(func(snap *localstore.Snapshot) error {
		snap.Auth.TokenVersion++
		return nil
	})
	s.clearSessionCookie(w)
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"logged_out": true})
}

func (s *Server) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(req.NewPassword) < 4 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "Yeni şifre en az 4 karakter olmalıdır")
		return
	}

	var tokenVer int
	err := s.store.Update(func(snap *localstore.Snapshot) error {
		if err := bcrypt.CompareHashAndPassword([]byte(snap.Auth.PasswordHash), []byte(req.CurrentPassword)); err != nil {
			return errors.New("wrong_password")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), 10)
		if err != nil {
			return err
		}
		snap.Auth.PasswordHash = string(hash)
		snap.Auth.TokenVersion++
		tokenVer = snap.Auth.TokenVersion
		return nil
	})
	if err != nil {
		if err.Error() == "wrong_password" {
			httpx.WriteError(w, http.StatusUnauthorized, "invalid_credentials", "Mevcut şifre hatalı")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "şifre güncellenemedi")
		return
	}

	tok, _ := s.generateLocalToken(tokenVer)
	if tok != "" {
		s.setSessionCookie(w, tok)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"updated": true})
}

// ============================================================================
// Desktop Info, Backup, Restore & Shutdown
// ============================================================================

func (s *Server) DesktopInfo(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"desktop_mode": true,
		"data_dir":     s.store.Dir(),
	})
}

func (s *Server) DownloadBackup(w http.ResponseWriter, r *http.Request) {
	raw, err := s.store.ExportBackupJSON()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "yedek oluşturulamadı")
		return
	}
	filename := fmt.Sprintf("minimalderma-yedek-%s.json", time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) RestoreBackup(w http.ResponseWriter, r *http.Request) {
	limited := io.LimitReader(r.Body, 25*1024*1024)
	raw, err := io.ReadAll(limited)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "read_error", "yedek dosyası okunamadı")
		return
	}
	if err := s.store.RestoreBackupJSON(raw); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_backup", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"restored": true})
}

func (s *Server) ResetSalon(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Reset(); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "salon sıfırlanamadı")
		return
	}
	s.clearSessionCookie(w)
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"reset": true})
}

func (s *Server) Shutdown(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"shutting_down": true})
	if s.onShutdown != nil {
		go func() {
			time.Sleep(250 * time.Millisecond)
			s.onShutdown()
		}()
	}
}

// ============================================================================
// Salon Profile
// ============================================================================

func (s *Server) GetProfile(w http.ResponseWriter, r *http.Request) {
	var out map[string]any
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		disp := snap.Profile.DisplayName
		if disp == "" {
			disp = snap.Auth.SalonName
		}
		out = map[string]any{
			"tenant_id":    localTenantID,
			"salon_name":   snap.Auth.SalonName,
			"display_name": disp,
			"tagline":      snap.Profile.Tagline,
			"address":      snap.Profile.Address,
			"phone":        snap.Profile.Phone,
			"iban":         snap.Profile.IBAN,
			"court_city":   snap.Profile.CourtCity,
		}
		return nil
	})
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) PutProfile(w http.ResponseWriter, r *http.Request) {
	var req localstore.TenantProfile
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	req.Tagline = strings.TrimSpace(req.Tagline)
	req.Address = strings.TrimSpace(req.Address)
	req.Phone = strings.TrimSpace(req.Phone)
	req.IBAN = strings.TrimSpace(req.IBAN)
	req.CourtCity = strings.TrimSpace(req.CourtCity)

	if err := s.store.Update(func(snap *localstore.Snapshot) error {
		snap.Profile = req
		if req.DisplayName != "" {
			snap.Auth.SalonName = req.DisplayName
		}
		return nil
	}); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "salon profili kaydedilemedi")
		return
	}
	s.GetProfile(w, r)
}

// ============================================================================
// Services & Zones
// ============================================================================

func (s *Server) ListServices(w http.ResponseWriter, r *http.Request) {
	var items []localstore.Service
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		items = append([]localstore.Service{}, snap.Services...)
		return nil
	})
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) CreateService(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string  `json:"name"`
		Category      string  `json:"category"`
		SupportsZones *bool   `json:"supports_zones"`
		PricingMode   string  `json:"pricing_mode"`
		DurationMin   int     `json:"duration_min"`
		BufferMin     int     `json:"buffer_min"`
		Price         float64 `json:"price"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "Hizmet adı zorunludur")
		return
	}
	if req.Category == "" {
		req.Category = "laser_epilation"
	}
	if req.PricingMode == "" {
		req.PricingMode = "fixed"
	}
	if req.DurationMin <= 0 {
		req.DurationMin = 30
	}
	supZones := true
	if req.SupportsZones != nil {
		supZones = *req.SupportsZones
	}

	svc := localstore.Service{
		ID:            uuid.New(),
		Name:          req.Name,
		Category:      req.Category,
		SupportsZones: supZones,
		PricingMode:   req.PricingMode,
		DurationMin:   req.DurationMin,
		BufferMin:     req.BufferMin,
		Price:         math.Max(0, req.Price),
		CreatedAt:     time.Now().UTC(),
	}
	err := s.store.Update(func(snap *localstore.Snapshot) error {
		for _, existing := range snap.Services {
			if strings.EqualFold(existing.Name, svc.Name) {
				return localstore.ErrConflict
			}
		}
		snap.Services = append(snap.Services, svc)
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrConflict) {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "Bu isimde bir hizmet zaten kayıtlı")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "hizmet eklenemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, svc)
}

func (s *Server) DeleteService(w http.ResponseWriter, r *http.Request) {
	svcID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz hizmet ID")
		return
	}
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		found := false
		nextSvcs := snap.Services[:0]
		for _, item := range snap.Services {
			if item.ID == svcID {
				found = true
				continue
			}
			nextSvcs = append(nextSvcs, item)
		}
		if !found {
			return localstore.ErrNotFound
		}
		snap.Services = nextSvcs

		// Cascade delete packages, sessions, receivables, and transactions tied to this service.
		removedPkgs := map[uuid.UUID]bool{}
		nextPkgs := snap.Packages[:0]
		for _, p := range snap.Packages {
			if p.ServiceID == svcID {
				removedPkgs[p.ID] = true
				continue
			}
			nextPkgs = append(nextPkgs, p)
		}
		snap.Packages = nextPkgs
		cascadeDeletePackages(snap, removedPkgs)
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "hizmet bulunamadı")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "hizmet silinemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": svcID})
}

func (s *Server) ListZones(w http.ResponseWriter, r *http.Request) {
	var items []localstore.BodyZone
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		items = append([]localstore.BodyZone{}, snap.Zones...)
		return nil
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) CreateZone(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name                    string  `json:"name"`
		BodyGroup               string  `json:"body_group"`
		DurationMin             int     `json:"duration_min"`
		Price                   float64 `json:"price"`
		RecommendedIntervalDays int     `json:"recommended_interval_days"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "Bölge adı zorunludur")
		return
	}
	z := localstore.BodyZone{
		ID:                      uuid.New(),
		Name:                    req.Name,
		BodyGroup:               req.BodyGroup,
		DurationMin:             maxInt(req.DurationMin, 15),
		Price:                   math.Max(0, req.Price),
		RecommendedIntervalDays: maxInt(req.RecommendedIntervalDays, 30),
		CreatedAt:               time.Now().UTC(),
	}
	err := s.store.Update(func(snap *localstore.Snapshot) error {
		for _, existing := range snap.Zones {
			if strings.EqualFold(existing.Name, z.Name) {
				return localstore.ErrConflict
			}
		}
		snap.Zones = append(snap.Zones, z)
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrConflict) {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "Bu bölge zaten kayıtlı")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "bölge eklenemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, z)
}

func (s *Server) SeedDefaultZones(w http.ResponseWriter, r *http.Request) {
	defaults := []string{
		"Tüm Vücut", "Tam Bacak", "Yarım Bacak", "Koltuk Altı", "Genital",
		"Bikini", "Tüm Kol", "Yarım Kol", "Yüz", "Bıyık", "Çene",
		"Sırt", "Göğüs", "Göbek / Bel",
	}
	inserted := 0
	if err := s.store.Update(func(snap *localstore.Snapshot) error {
		existing := map[string]bool{}
		for _, z := range snap.Zones {
			existing[strings.ToLower(z.Name)] = true
		}
		for _, name := range defaults {
			if existing[strings.ToLower(name)] {
				continue
			}
			snap.Zones = append(snap.Zones, localstore.BodyZone{
				ID:                      uuid.New(),
				Name:                    name,
				BodyGroup:               "body",
				DurationMin:             15,
				Price:                   0,
				RecommendedIntervalDays: 42,
				CreatedAt:               time.Now().UTC(),
			})
			inserted++
		}
		return nil
	}); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "bölgeler yüklenemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"inserted": inserted})
}

func (s *Server) DeleteZone(w http.ResponseWriter, r *http.Request) {
	zoneID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz bölge ID")
		return
	}
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		found := false
		next := snap.Zones[:0]
		for _, z := range snap.Zones {
			if z.ID == zoneID {
				found = true
				continue
			}
			next = append(next, z)
		}
		if !found {
			return localstore.ErrNotFound
		}
		snap.Zones = next
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "bölge bulunamadı")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "bölge silinemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": zoneID})
}

// ============================================================================
// Customers, Sessions & Report
// ============================================================================

type customerViewDTO struct {
	localstore.Customer
	TenantID          uuid.UUID `json:"tenant_id"`
	TotalSessions     int       `json:"total_sessions"`
	RemainingSessions int       `json:"remaining_sessions"`
	CompletedSessions int       `json:"completed_sessions"`
	RemainingBalance  float64   `json:"remaining_balance"`
}

func buildCustomerView(snap *localstore.Snapshot, c localstore.Customer) customerViewDTO {
	out := customerViewDTO{Customer: c, TenantID: localTenantID}
	for _, p := range snap.Packages {
		if p.CustomerID != c.ID || p.Status == "cancelled_settled" || p.Status == "transferred" {
			continue
		}
		out.TotalSessions += p.TotalSessions
		out.RemainingSessions += p.RemainingSessions
		out.CompletedSessions += maxInt(0, p.TotalSessions-p.RemainingSessions)
	}
	for _, rec := range snap.Receivables {
		if rec.CustomerID != c.ID || (rec.Status != "open" && rec.Status != "partial") {
			continue
		}
		rem := finance.Round2(math.Max(0, rec.TotalAmount-(rec.PaidAmount-rec.RefundedAmount)))
		out.RemainingBalance = finance.Round2(out.RemainingBalance + rem)
	}
	return out
}

func (s *Server) ListCustomers(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	items := make([]customerViewDTO, 0)
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		for _, c := range snap.Customers {
			if q != "" && !strings.Contains(strings.ToLower(c.FullName), q) && !strings.Contains(strings.ToLower(c.Phone), q) {
				continue
			}
			items = append(items, buildCustomerView(snap, c))
		}
		return nil
	})
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) GetCustomer(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	var out customerViewDTO
	err = s.store.Read(func(snap *localstore.Snapshot) error {
		for _, c := range snap.Customers {
			if c.ID == custID {
				out = buildCustomerView(snap, c)
				return nil
			}
		}
		return localstore.ErrNotFound
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "müşteri bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) CreateCustomer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FullName      string  `json:"full_name"`
		Phone         string  `json:"phone"`
		SkinTypeNotes string  `json:"skin_type_notes"`
		TCKimlikNo    string  `json:"tc_kimlik_no"`
		BirthDate     *string `json:"birth_date"`
		Address       string  `json:"address"`
		Occupation    string  `json:"occupation"`
		HairType      string  `json:"hair_type"`
		SkinConcern   string  `json:"skin_concern"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.FullName = strings.TrimSpace(req.FullName)
	req.Phone = strings.TrimSpace(req.Phone)
	if req.FullName == "" || !e164Regex.MatchString(req.Phone) {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "Ad soyad ve geçerli telefon numarası (+90555...) zorunludur")
		return
	}

	c := localstore.Customer{
		ID:            uuid.New(),
		FullName:      req.FullName,
		Phone:         req.Phone,
		SkinTypeNotes: strings.TrimSpace(req.SkinTypeNotes),
		TCKimlikNo:    strings.TrimSpace(req.TCKimlikNo),
		BirthDate:     req.BirthDate,
		Address:       strings.TrimSpace(req.Address),
		Occupation:    strings.TrimSpace(req.Occupation),
		HairType:      strings.TrimSpace(req.HairType),
		SkinConcern:   strings.TrimSpace(req.SkinConcern),
		CreatedAt:     time.Now().UTC(),
	}

	err := s.store.Update(func(snap *localstore.Snapshot) error {
		for _, existing := range snap.Customers {
			if existing.Phone == c.Phone {
				return localstore.ErrConflict
			}
		}
		snap.Customers = append(snap.Customers, c)
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrConflict) {
			httpx.WriteError(w, http.StatusConflict, "already_exists", "Bu telefon numarası ile kayıtlı müşteri zaten var")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "müşteri kaydedilemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, customerViewDTO{Customer: c, TenantID: localTenantID})
}

func (s *Server) UpdateCustomer(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	var req struct {
		FullName      *string `json:"full_name"`
		Phone         *string `json:"phone"`
		SkinTypeNotes *string `json:"skin_type_notes"`
		TCKimlikNo    *string `json:"tc_kimlik_no"`
		BirthDate     *string `json:"birth_date"`
		Address       *string `json:"address"`
		Occupation    *string `json:"occupation"`
		HairType      *string `json:"hair_type"`
		SkinConcern   *string `json:"skin_concern"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var out customerViewDTO
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		idx := -1
		for i := range snap.Customers {
			if snap.Customers[i].ID == custID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return localstore.ErrNotFound
		}
		c := snap.Customers[idx]
		if req.FullName != nil {
			v := strings.TrimSpace(*req.FullName)
			if v == "" {
				return errors.New("validation:Ad soyad boş olamaz")
			}
			c.FullName = v
		}
		if req.Phone != nil {
			v := strings.TrimSpace(*req.Phone)
			if !e164Regex.MatchString(v) {
				return errors.New("validation:Geçerli bir telefon numarası giriniz")
			}
			for i := range snap.Customers {
				if i != idx && snap.Customers[i].Phone == v {
					return localstore.ErrConflict
				}
			}
			c.Phone = v
		}
		if req.SkinTypeNotes != nil {
			c.SkinTypeNotes = strings.TrimSpace(*req.SkinTypeNotes)
		}
		if req.TCKimlikNo != nil {
			c.TCKimlikNo = strings.TrimSpace(*req.TCKimlikNo)
		}
		if req.BirthDate != nil {
			v := strings.TrimSpace(*req.BirthDate)
			if v == "" {
				c.BirthDate = nil
			} else {
				c.BirthDate = &v
			}
		}
		if req.Address != nil {
			c.Address = strings.TrimSpace(*req.Address)
		}
		if req.Occupation != nil {
			c.Occupation = strings.TrimSpace(*req.Occupation)
		}
		if req.HairType != nil {
			c.HairType = strings.TrimSpace(*req.HairType)
		}
		if req.SkinConcern != nil {
			c.SkinConcern = strings.TrimSpace(*req.SkinConcern)
		}
		snap.Customers[idx] = c
		out = buildCustomerView(snap, c)
		return nil
	})
	if err != nil {
		switch {
		case errors.Is(err, localstore.ErrNotFound):
			httpx.WriteError(w, http.StatusNotFound, "not_found", "müşteri bulunamadı")
		case errors.Is(err, localstore.ErrConflict):
			httpx.WriteError(w, http.StatusConflict, "already_exists", "Bu telefon numarası başka bir müşteride kayıtlı")
		case strings.HasPrefix(err.Error(), "validation:"):
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
		default:
			httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "müşteri güncellenemedi")
		}
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) DeleteCustomer(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		found := false
		nextCusts := snap.Customers[:0]
		for _, c := range snap.Customers {
			if c.ID == custID {
				found = true
				continue
			}
			nextCusts = append(nextCusts, c)
		}
		if !found {
			return localstore.ErrNotFound
		}
		snap.Customers = nextCusts

		nextPkgs := snap.Packages[:0]
		for _, p := range snap.Packages {
			if p.CustomerID != custID {
				nextPkgs = append(nextPkgs, p)
			}
		}
		snap.Packages = nextPkgs

		nextSess := snap.Sessions[:0]
		for _, ev := range snap.Sessions {
			if ev.CustomerID != custID {
				nextSess = append(nextSess, ev)
			}
		}
		snap.Sessions = nextSess

		nextRecs := snap.Receivables[:0]
		for _, rec := range snap.Receivables {
			if rec.CustomerID != custID {
				nextRecs = append(nextRecs, rec)
			}
		}
		snap.Receivables = nextRecs

		nextTxs := snap.Transactions[:0]
		for _, tx := range snap.Transactions {
			if tx.CustomerID != custID {
				nextTxs = append(nextTxs, tx)
			}
		}
		snap.Transactions = nextTxs

		nextForms := snap.Forms[:0]
		for _, f := range snap.Forms {
			if f.CustomerID != custID {
				nextForms = append(nextForms, f)
			}
		}
		snap.Forms = nextForms
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "müşteri bulunamadı")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "müşteri silinemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": custID})
}

func (s *Server) ListCustomerSessions(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	items := make([]localstore.SessionEvent, 0)
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		for _, ev := range snap.Sessions {
			if ev.CustomerID == custID {
				items = append(items, ev)
			}
		}
		return nil
	})
	sort.Slice(items, func(i, j int) bool { return items[i].PerformedAt.After(items[j].PerformedAt) })
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) DeleteCustomerSession(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	eventID, err := uuid.Parse(chi.URLParam(r, "eventId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz seans kaydı ID")
		return
	}
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		var pkgID uuid.UUID
		found := false
		next := snap.Sessions[:0]
		for _, ev := range snap.Sessions {
			if ev.ID == eventID && ev.CustomerID == custID {
				found = true
				pkgID = ev.PackageID
				continue
			}
			next = append(next, ev)
		}
		if !found {
			return localstore.ErrNotFound
		}
		snap.Sessions = next
		for i := range snap.Packages {
			if snap.Packages[i].ID == pkgID {
				if snap.Packages[i].RemainingSessions < snap.Packages[i].TotalSessions {
					snap.Packages[i].RemainingSessions++
				}
				if snap.Packages[i].Status == "completed" {
					snap.Packages[i].Status = "active"
				}
				break
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "seans kaydı bulunamadı")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "seans kaydı silinemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": eventID})
}

func (s *Server) UpdateCustomerSession(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	eventID, err := uuid.Parse(chi.URLParam(r, "eventId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz seans kaydı ID")
		return
	}
	var req struct {
		Note        *string `json:"note"`
		SessionDate *string `json:"session_date"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	err = s.store.Update(func(snap *localstore.Snapshot) error {
		for i := range snap.Sessions {
			ev := &snap.Sessions[i]
			if ev.ID != eventID || ev.CustomerID != custID {
				continue
			}
			if req.Note != nil {
				ev.Note = strings.TrimSpace(*req.Note)
			}
			var newDateStr string
			if req.SessionDate != nil && strings.TrimSpace(*req.SessionDate) != "" {
				parsed, err := time.Parse("2006-01-02", strings.TrimSpace(*req.SessionDate))
				if err != nil {
					return errors.New("validation:tarih YYYY-MM-DD formatında olmalıdır")
				}
				oldLoc := ev.PerformedAt.Local()
				ev.PerformedAt = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), oldLoc.Hour(), oldLoc.Minute(), oldLoc.Second(), 0, time.Local).UTC()
				newDateStr = parsed.Format("2006-01-02")
			}
			if newDateStr != "" && ev.SessionNo > 0 {
				svcCategory := ""
				for _, svc := range snap.Services {
					if strings.EqualFold(svc.Name, ev.ServiceName) {
						svcCategory = svc.Category
						break
					}
				}
				if targetFormType := salon.TrackingFormTypeForService(svcCategory, ev.ServiceName); targetFormType != "" {
					bestIdx := -1
					for fi := range snap.Forms {
						if snap.Forms[fi].CustomerID == custID && snap.Forms[fi].FormType == targetFormType {
							if bestIdx < 0 || snap.Forms[fi].UpdatedAt.After(snap.Forms[bestIdx].UpdatedAt) {
								bestIdx = fi
							}
						}
					}
					if bestIdx >= 0 {
						if newPayload, changed := salon.ApplySessionToTrackingPayload(
							targetFormType, snap.Forms[bestIdx].Payload, ev.SessionNo, newDateStr, ev.ServiceName, ev.Note, ev.ZoneNames,
						); changed {
							snap.Forms[bestIdx].Payload = newPayload
							snap.Forms[bestIdx].UpdatedAt = time.Now().UTC()
						}
					}
				}
			}
			return nil
		}
		return localstore.ErrNotFound
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "seans kaydı bulunamadı")
			return
		}
		if strings.HasPrefix(err.Error(), "validation:") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "seans kaydı güncellenemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"updated": true, "id": eventID})
}

func (s *Server) GetCustomerReport(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	var out map[string]any
	err = s.store.Read(func(snap *localstore.Snapshot) error {
		var cust *localstore.Customer
		for i := range snap.Customers {
			if snap.Customers[i].ID == custID {
				cust = &snap.Customers[i]
				break
			}
		}
		if cust == nil {
			return localstore.ErrNotFound
		}
		svcMap := map[uuid.UUID]string{}
		for _, svc := range snap.Services {
			svcMap[svc.ID] = svc.Name
		}

		pkgs := make([]map[string]any, 0)
		var totalPkgSess, remPkgSess int
		for _, p := range snap.Packages {
			if p.CustomerID != custID || p.Status == "cancelled_settled" {
				continue
			}
			used := maxInt(0, p.TotalSessions-p.RemainingSessions)
			totalPkgSess += p.TotalSessions
			remPkgSess += p.RemainingSessions
			pkgs = append(pkgs, map[string]any{
				"id":                 p.ID,
				"service_name":       svcMap[p.ServiceID],
				"zone_names":         p.ZoneNames,
				"total_sessions":     p.TotalSessions,
				"used_sessions":      used,
				"remaining_sessions": p.RemainingSessions,
				"package_price":      p.PackagePrice,
				"status":             p.Status,
				"created_at":         p.CreatedAt.Local().Format("02.01.2006"),
			})
		}

		appts := make([]map[string]any, 0)
		for _, ev := range snap.Sessions {
			if ev.CustomerID != custID {
				continue
			}
			appts = append(appts, map[string]any{
				"id":               ev.ID,
				"local_date":       ev.PerformedAt.Local().Format("02.01.2006"),
				"local_time_range": ev.PerformedAt.Local().Format("15:04"),
				"service_name":     ev.ServiceName,
				"zone_names":       ev.ZoneNames,
				"session_notes":    ev.Note,
				"session_type":     "package",
				"status":           "completed",
			})
		}

		var totalDebt, totalPaid, totalRef, remBal float64
		for _, rec := range snap.Receivables {
			if rec.CustomerID != custID || rec.Status == "cancelled" {
				continue
			}
			totalDebt += rec.TotalAmount
			totalPaid += rec.PaidAmount
			totalRef += rec.RefundedAmount
			if rec.Status == "open" || rec.Status == "partial" {
				remBal += math.Max(0, rec.TotalAmount-(rec.PaidAmount-rec.RefundedAmount))
			}
		}

		txs := make([]map[string]any, 0)
		for _, tx := range snap.Transactions {
			if tx.CustomerID != custID {
				continue
			}
			methods := make([]string, 0, len(tx.Splits))
			for _, sp := range tx.Splits {
				methods = append(methods, sp.Method)
			}
			txs = append(txs, map[string]any{
				"id":           tx.ID,
				"local_time":   tx.CreatedAt.Local().Format("02.01.2006 15:04"),
				"tx_type":      tx.TxType,
				"total_amount": tx.TotalAmount,
				"methods":      methods,
				"note":         tx.Note,
			})
		}

		salonName := snap.Profile.DisplayName
		if salonName == "" {
			salonName = snap.Auth.SalonName
		}
		if salonName == "" {
			salonName = "Güzellik Salonu"
		}

		out = map[string]any{
			"salon_name":   salonName,
			"timezone":     "Europe/Istanbul",
			"generated_at": time.Now().Format("02.01.2006 15:04"),
			"customer": map[string]any{
				"id":              cust.ID,
				"full_name":       cust.FullName,
				"phone":           cust.Phone,
				"skin_type_notes": cust.SkinTypeNotes,
			},
			"summary": map[string]any{
				"completed_sessions":         len(appts),
				"package_total_sessions":     totalPkgSess,
				"package_remaining_sessions": remPkgSess,
				"total_debt":                 finance.Round2(totalDebt),
				"total_paid":                 finance.Round2(totalPaid),
				"total_refunded":             finance.Round2(totalRef),
				"remaining_balance":          finance.Round2(remBal),
			},
			"packages":     pkgs,
			"appointments": appts,
			"transactions": txs,
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "müşteri bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ============================================================================
// Customer Forms (All 7 Real-World Forms + PNG Signatures)
// ============================================================================

func (s *Server) ListCustomerForms(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	items := make([]localstore.CustomerForm, 0)
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		for _, f := range snap.Forms {
			if f.CustomerID == custID {
				items = append(items, f)
			}
		}
		return nil
	})
	sort.Slice(items, func(i, j int) bool { return items[i].UpdatedAt.After(items[j].UpdatedAt) })
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) CreateCustomerForm(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	var req struct {
		FormType          string          `json:"form_type"`
		Title             string          `json:"title"`
		Status            string          `json:"status"`
		Payload           json.RawMessage `json:"payload"`
		HandwrittenAck    string          `json:"handwritten_ack"`
		CustomerSignature string          `json:"customer_signature"`
		StaffSignature    string          `json:"staff_signature"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.FormType = strings.TrimSpace(req.FormType)
	if !salon.IsValidFormType(req.FormType) {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "geçersiz form türü")
		return
	}
	if err := salon.ValidateSignatureDataURL(req.CustomerSignature); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	if err := salon.ValidateSignatureDataURL(req.StaffSignature); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	if len(req.Payload) == 0 {
		req.Payload = json.RawMessage(`{}`)
	}

	now := time.Now().UTC()
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = "draft"
	}
	var signedAt *time.Time
	if strings.TrimSpace(req.CustomerSignature) != "" || status == "signed" {
		status = "signed"
		signedAt = &now
	}

	form := localstore.CustomerForm{
		ID:                uuid.New(),
		CustomerID:        custID,
		FormType:          req.FormType,
		Title:             strings.TrimSpace(req.Title),
		Status:            status,
		Payload:           req.Payload,
		HandwrittenAck:    strings.TrimSpace(req.HandwrittenAck),
		CustomerSignature: strings.TrimSpace(req.CustomerSignature),
		StaffSignature:    strings.TrimSpace(req.StaffSignature),
		SignedAt:          signedAt,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	err = s.store.Update(func(snap *localstore.Snapshot) error {
		if !customerExists(snap, custID) {
			return localstore.ErrNotFound
		}
		snap.Forms = append(snap.Forms, form)
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "müşteri bulunamadı")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "form kaydedilemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, form)
}

func (s *Server) UpdateCustomerForm(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	formID, err := uuid.Parse(chi.URLParam(r, "formId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz form ID")
		return
	}
	var req struct {
		Title             string          `json:"title"`
		Status            string          `json:"status"`
		Payload           json.RawMessage `json:"payload"`
		HandwrittenAck    string          `json:"handwritten_ack"`
		CustomerSignature string          `json:"customer_signature"`
		StaffSignature    string          `json:"staff_signature"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := salon.ValidateSignatureDataURL(req.CustomerSignature); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	if err := salon.ValidateSignatureDataURL(req.StaffSignature); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}

	var out localstore.CustomerForm
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		for i := range snap.Forms {
			if snap.Forms[i].ID == formID && snap.Forms[i].CustomerID == custID {
				now := time.Now().UTC()
				if strings.TrimSpace(req.Title) != "" {
					snap.Forms[i].Title = strings.TrimSpace(req.Title)
				}
				if len(req.Payload) > 0 {
					snap.Forms[i].Payload = req.Payload
				}
				snap.Forms[i].HandwrittenAck = strings.TrimSpace(req.HandwrittenAck)
				snap.Forms[i].CustomerSignature = strings.TrimSpace(req.CustomerSignature)
				snap.Forms[i].StaffSignature = strings.TrimSpace(req.StaffSignature)
				status := strings.TrimSpace(req.Status)
				if snap.Forms[i].CustomerSignature != "" {
					status = "signed"
				}
				if status == "" {
					status = "draft"
				}
				snap.Forms[i].Status = status
				if status == "signed" && snap.Forms[i].SignedAt == nil {
					snap.Forms[i].SignedAt = &now
				}
				snap.Forms[i].UpdatedAt = now
				out = snap.Forms[i]
				return nil
			}
		}
		return localstore.ErrNotFound
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "form bulunamadı")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "form güncellenemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) DeleteCustomerForm(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	formID, err := uuid.Parse(chi.URLParam(r, "formId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz form ID")
		return
	}
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		found := false
		next := snap.Forms[:0]
		for _, f := range snap.Forms {
			if f.ID == formID && f.CustomerID == custID {
				found = true
				continue
			}
			next = append(next, f)
		}
		if !found {
			return localstore.ErrNotFound
		}
		snap.Forms = next
		return nil
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "form bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// ============================================================================
// Packages & 1-Click Sessions
// ============================================================================

func (s *Server) ListPackages(w http.ResponseWriter, r *http.Request) {
	items := make([]localstore.Package, 0)
	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		items = append(items, snap.Packages...)
		return nil
	})
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) CreatePackage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CustomerID    uuid.UUID `json:"customer_id"`
		ServiceID     uuid.UUID `json:"service_id"`
		ZoneNames     []string  `json:"zone_names"`
		TotalSessions int       `json:"total_sessions"`
		PackagePrice  float64   `json:"package_price"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.TotalSessions <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "Seans sayısı en az 1 olmalıdır")
		return
	}
	if req.ZoneNames == nil {
		req.ZoneNames = []string{}
	}
	pkg := localstore.Package{
		ID:                uuid.New(),
		CustomerID:        req.CustomerID,
		ServiceID:         req.ServiceID,
		ZoneNames:         req.ZoneNames,
		TotalSessions:     req.TotalSessions,
		RemainingSessions: req.TotalSessions,
		PackagePrice:      math.Max(0, req.PackagePrice),
		Status:            "active",
		CreatedAt:         time.Now().UTC(),
	}
	err := s.store.Update(func(snap *localstore.Snapshot) error {
		if !customerExists(snap, req.CustomerID) {
			return localstore.ErrNotFound
		}
		snap.Packages = append(snap.Packages, pkg)
		return nil
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "müşteri bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, pkg)
}

func (s *Server) UpdatePackage(w http.ResponseWriter, r *http.Request) {
	pkgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz paket ID")
		return
	}
	var req struct {
		ServiceID         *uuid.UUID `json:"service_id"`
		ZoneNames         []string   `json:"zone_names"`
		HasZoneNames      bool       `json:"has_zone_names"`
		TotalSessions     *int       `json:"total_sessions"`
		RemainingSessions *int       `json:"remaining_sessions"`
		PackagePrice      *float64   `json:"package_price"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var updated localstore.Package
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		idx := -1
		for i := range snap.Packages {
			if snap.Packages[i].ID == pkgID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return localstore.ErrNotFound
		}
		p := snap.Packages[idx]
		if req.ServiceID != nil && *req.ServiceID != uuid.Nil {
			p.ServiceID = *req.ServiceID
		}
		if req.HasZoneNames || req.ZoneNames != nil {
			if req.ZoneNames == nil {
				p.ZoneNames = []string{}
			} else {
				p.ZoneNames = req.ZoneNames
			}
		}
		if req.TotalSessions != nil {
			if *req.TotalSessions <= 0 {
				return errors.New("validation:toplam seans en az 1 olmalıdır")
			}
			p.TotalSessions = *req.TotalSessions
		}
		if req.RemainingSessions != nil {
			if *req.RemainingSessions < 0 {
				return errors.New("validation:kalan seans negatif olamaz")
			}
			p.RemainingSessions = *req.RemainingSessions
		}
		if p.RemainingSessions > p.TotalSessions {
			return errors.New("validation:kalan seans toplam seanstan büyük olamaz")
		}
		if req.PackagePrice != nil {
			if *req.PackagePrice < 0 {
				return errors.New("validation:paket fiyatı negatif olamaz")
			}
			p.PackagePrice = finance.Round2(*req.PackagePrice)
		}
		if p.Status == "active" && p.RemainingSessions == 0 {
			p.Status = "completed"
		} else if p.Status == "completed" && p.RemainingSessions > 0 {
			p.Status = "active"
		}
		snap.Packages[idx] = p
		updated = p

		// Sync linked receivable description AND rebalance open installments when price changes.
		svcName := ""
		for _, svc := range snap.Services {
			if svc.ID == p.ServiceID {
				svcName = svc.Name
				break
			}
		}
		desc := ""
		if svcName != "" {
			desc = fmt.Sprintf("%s (%d Seans)", svcName, p.TotalSessions)
			if len(p.ZoneNames) > 0 {
				desc += " — " + strings.Join(p.ZoneNames, ", ")
			}
		}

		recIdx := -1
		for ri := range snap.Receivables {
			if snap.Receivables[ri].PackageID != nil && *snap.Receivables[ri].PackageID == pkgID && snap.Receivables[ri].Status != "cancelled" {
				recIdx = ri
				break
			}
		}
		if recIdx >= 0 {
			rec := &snap.Receivables[recIdx]
			if desc != "" {
				rec.Description = desc
			}
			if req.PackagePrice != nil && math.Abs(p.PackagePrice-rec.TotalAmount) > 0.001 {
				netPaid := math.Max(0, rec.PaidAmount-rec.RefundedAmount)
				var openInsts []finance.Installment
				for _, it := range rec.Installments {
					if it.Status == "pending" || it.Status == "partial" {
						openInsts = append(openInsts, finance.Installment{
							ID:            it.ID,
							InstallmentNo: it.InstallmentNo,
							DueDate:       it.DueDate,
							Amount:        it.Amount,
							PaidAmount:    it.PaidAmount,
							Status:        it.Status,
						})
					}
				}
				updates, extraAmt, rErr := finance.RebalanceOpenInstallments(p.PackagePrice, netPaid, openInsts)
				if rErr != nil {
					return errors.New("validation:" + rErr.Error())
				}
				updMap := make(map[uuid.UUID]finance.RebalancedInstallment, len(updates))
				for _, u := range updates {
					updMap[u.InstallmentID] = u
				}
				now := time.Now().UTC()
				nextInsts := make([]localstore.Installment, 0, len(rec.Installments))
				maxNo := 0
				for _, it := range rec.Installments {
					if it.InstallmentNo > maxNo {
						maxNo = it.InstallmentNo
					}
					if u, ok := updMap[it.ID]; ok {
						if u.Delete {
							continue
						}
						it.Amount = u.NewAmount
						it.Status = u.NewStatus
						if u.NewStatus == "paid" && it.PaidAt == nil {
							t := now
							it.PaidAt = &t
						} else if u.NewStatus != "paid" {
							it.PaidAt = nil
						}
					}
					nextInsts = append(nextInsts, it)
				}
				if extraAmt > 0 {
					nextInsts = append(nextInsts, localstore.Installment{
						ID:            uuid.New(),
						ReceivableID:  rec.ID,
						InstallmentNo: maxNo + 1,
						DueDate:       time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
						Amount:        extraAmt,
						Status:        "pending",
					})
				}
				rec.Installments = nextInsts
				rec.TotalAmount = p.PackagePrice
				if p.PackagePrice <= 0.001 || netPaid >= p.PackagePrice-0.001 {
					rec.Status = "paid"
				} else if netPaid > 0 {
					rec.Status = "partial"
				} else {
					rec.Status = "open"
				}
			}
			rec.UpdatedAt = time.Now().UTC()
		} else if req.PackagePrice != nil && p.PackagePrice > 0 {
			if desc == "" {
				desc = fmt.Sprintf("Paket (%d Seans)", p.TotalSessions)
			}
			recID := uuid.New()
			pkgIDCopy := pkgID
			now := time.Now().UTC()
			snap.Receivables = append(snap.Receivables, localstore.Receivable{
				ID:          recID,
				CustomerID:  p.CustomerID,
				PackageID:   &pkgIDCopy,
				Description: desc,
				TotalAmount: p.PackagePrice,
				Status:      "open",
				Installments: []localstore.Installment{
					{
						ID:            uuid.New(),
						ReceivableID:  recID,
						InstallmentNo: 1,
						DueDate:       time.Now().AddDate(0, 0, 30).Format("2006-01-02"),
						Amount:        p.PackagePrice,
						Status:        "pending",
					},
				},
				CreatedAt: now,
				UpdatedAt: now,
			})
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "paket bulunamadı")
			return
		}
		if strings.HasPrefix(err.Error(), "validation:") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "paket güncellenemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func (s *Server) DeletePackage(w http.ResponseWriter, r *http.Request) {
	pkgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz paket ID")
		return
	}
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		found := false
		nextPkgs := snap.Packages[:0]
		for _, p := range snap.Packages {
			if p.ID == pkgID {
				found = true
				continue
			}
			nextPkgs = append(nextPkgs, p)
		}
		if !found {
			return localstore.ErrNotFound
		}
		snap.Packages = nextPkgs
		cascadeDeletePackages(snap, map[uuid.UUID]bool{pkgID: true})
		return nil
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "paket bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": pkgID})
}

func (s *Server) UsePackageSession(w http.ResponseWriter, r *http.Request) {
	pkgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz paket ID")
		return
	}
	var req struct {
		Note      string   `json:"note"`
		ZoneNames []string `json:"zone_names"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	var updated localstore.Package
	var sessionNo int
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		idx := -1
		for i := range snap.Packages {
			if snap.Packages[i].ID == pkgID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return localstore.ErrNotFound
		}
		p := snap.Packages[idx]
		if p.Status != "active" || p.RemainingSessions <= 0 {
			return errors.New("no_remaining")
		}
		p.RemainingSessions--
		if p.RemainingSessions == 0 {
			p.Status = "completed"
		}
		snap.Packages[idx] = p
		updated = p
		sessionNo = p.TotalSessions - p.RemainingSessions

		svcName := "Hizmet"
		svcCategory := ""
		for _, svc := range snap.Services {
			if svc.ID == p.ServiceID {
				svcName = svc.Name
				svcCategory = svc.Category
				break
			}
		}
		zones := req.ZoneNames
		if len(zones) == 0 {
			zones = p.ZoneNames
		}
		if zones == nil {
			zones = []string{}
		}
		now := time.Now()
		snap.Sessions = append(snap.Sessions, localstore.SessionEvent{
			ID:          uuid.New(),
			PackageID:   p.ID,
			CustomerID:  p.CustomerID,
			ServiceName: svcName,
			SessionNo:   sessionNo,
			TotalSess:   p.TotalSessions,
			ZoneNames:   zones,
			Note:        strings.TrimSpace(req.Note),
			PerformedAt: now.UTC(),
		})

		// Automatically sync the attended session date into the customer's matching tracking form (if any).
		if targetFormType := salon.TrackingFormTypeForService(svcCategory, svcName); targetFormType != "" {
			bestIdx := -1
			for i := range snap.Forms {
				if snap.Forms[i].CustomerID == p.CustomerID && snap.Forms[i].FormType == targetFormType {
					if bestIdx < 0 || snap.Forms[i].UpdatedAt.After(snap.Forms[bestIdx].UpdatedAt) {
						bestIdx = i
					}
				}
			}
			if bestIdx >= 0 {
				sessionDate := now.Format("2006-01-02")
				if newPayload, changed := salon.ApplySessionToTrackingPayload(
					targetFormType, snap.Forms[bestIdx].Payload, sessionNo, sessionDate, svcName, strings.TrimSpace(req.Note), zones,
				); changed {
					snap.Forms[bestIdx].Payload = newPayload
					snap.Forms[bestIdx].UpdatedAt = now.UTC()
				}
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "paket bulunamadı")
			return
		}
		if err.Error() == "no_remaining" {
			httpx.WriteError(w, http.StatusConflict, "no_remaining_sessions", "bu pakette kalan seans hakkı yok")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "seans işlenemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"package":    updated,
		"session_no": sessionNo,
	})
}

// ============================================================================
// Finance: Package Sales, Receivables, Installments & Payments
// ============================================================================

func (s *Server) CreatePackageSale(w http.ResponseWriter, r *http.Request) {
	var req finance.PackageSaleInput
	if err := httpx.DecodeJSONWithLimit(w, r, &req, finance.MaxReceiptJSONBodyBytes); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.TotalSessions <= 0 || req.PackagePrice < 0 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "geçerli seans sayısı ve fiyat giriniz")
		return
	}
	receiptMime, err := finance.ValidateReceiptDataURL(req.ReceiptData)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}

	now := time.Now()
	firstDue := now.AddDate(0, 0, 30)
	if strings.TrimSpace(req.FirstDueDate) != "" {
		if parsed, err := time.Parse("2006-01-02", strings.TrimSpace(req.FirstDueDate)); err == nil {
			firstDue = parsed
		}
	}
	interval := req.IntervalDays
	if interval <= 0 {
		interval = 30
	}
	schedule, err := finance.BuildInstallmentSchedule(req.PackagePrice, req.DownPayment, req.InstallmentCount, now, firstDue, interval)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}

	var createdRec localstore.Receivable
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		if !customerExists(snap, req.CustomerID) {
			return localstore.ErrNotFound
		}
		svcName := "Paket"
		for _, svc := range snap.Services {
			if svc.ID == req.ServiceID {
				svcName = svc.Name
				break
			}
		}
		zones := req.ZoneNames
		if zones == nil {
			zones = []string{}
		}
		pkg := localstore.Package{
			ID:                uuid.New(),
			CustomerID:        req.CustomerID,
			ServiceID:         req.ServiceID,
			ZoneNames:         zones,
			TotalSessions:     req.TotalSessions,
			RemainingSessions: req.TotalSessions,
			PackagePrice:      finance.Round2(req.PackagePrice),
			Status:            "active",
			CreatedAt:         now.UTC(),
		}
		snap.Packages = append(snap.Packages, pkg)

		desc := fmt.Sprintf("%s (%d Seans)", svcName, req.TotalSessions)
		if len(zones) > 0 {
			desc += " — " + strings.Join(zones, ", ")
		}
		recID := uuid.New()
		pkgIDCopy := pkg.ID
		insts := make([]localstore.Installment, 0, len(schedule))
		for _, it := range schedule {
			insts = append(insts, localstore.Installment{
				ID:            uuid.New(),
				ReceivableID:  recID,
				InstallmentNo: it.InstallmentNo,
				DueDate:       it.DueDate.Format("2006-01-02"),
				Amount:        finance.Round2(it.Amount),
				Status:        "pending",
			})
		}

		rec := localstore.Receivable{
			ID:           recID,
			CustomerID:   req.CustomerID,
			PackageID:    &pkgIDCopy,
			Description:  desc,
			TotalAmount:  finance.Round2(req.PackagePrice),
			Status:       "open",
			Installments: insts,
			CreatedAt:    now.UTC(),
			UpdatedAt:    now.UTC(),
		}

		if len(req.InitialSplits) > 0 {
			if err := applyPaymentToReceivable(snap, &rec, req.InitialSplits, "Paket satış peşinatı", req.ReceiptName, receiptMime, req.ReceiptData); err != nil {
				return err
			}
		} else if rec.TotalAmount <= 0 {
			rec.Status = "paid"
		}

		snap.Receivables = append(snap.Receivables, rec)
		createdRec = rec
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "müşteri bulunamadı")
			return
		}
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, createdRec)
}

func (s *Server) ListReceivables(w http.ResponseWriter, r *http.Request) {
	today := time.Now().Format("2006-01-02")
	onlyOpen := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("only_open")), "true")
	items := make([]map[string]any, 0)

	_ = s.store.Read(func(snap *localstore.Snapshot) error {
		custNames := map[uuid.UUID]string{}
		for _, c := range snap.Customers {
			custNames[c.ID] = c.FullName
		}
		for _, rec := range snap.Receivables {
			if onlyOpen && rec.Status != "open" && rec.Status != "partial" {
				continue
			}
			remBal := finance.Round2(math.Max(0, rec.TotalAmount-(rec.PaidAmount-rec.RefundedAmount)))
			instViews := make([]map[string]any, 0, len(rec.Installments))
			for _, inst := range rec.Installments {
				rem := finance.Round2(math.Max(0, inst.Amount-inst.PaidAmount))
				isOverdue := inst.Status != "paid" && inst.Status != "cancelled" && rem > 0.001 && inst.DueDate != "" && inst.DueDate < today
				instViews = append(instViews, map[string]any{
					"id":             inst.ID,
					"receivable_id":  inst.ReceivableID,
					"installment_no": inst.InstallmentNo,
					"due_date":       inst.DueDate,
					"amount":         inst.Amount,
					"paid_amount":    inst.PaidAmount,
					"remaining":      rem,
					"status":         inst.Status,
					"is_overdue":     isOverdue,
					"paid_at":        inst.PaidAt,
				})
			}
			items = append(items, map[string]any{
				"id":                rec.ID,
				"customer_id":       rec.CustomerID,
				"customer_name":     custNames[rec.CustomerID],
				"package_id":        rec.PackageID,
				"description":       rec.Description,
				"total_amount":      rec.TotalAmount,
				"paid_amount":       rec.PaidAmount,
				"refunded_amount":   rec.RefundedAmount,
				"remaining_balance": remBal,
				"status":            rec.Status,
				"installments":      instViews,
				"created_at":        rec.CreatedAt,
			})
		}
		return nil
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) RecordPayment(w http.ResponseWriter, r *http.Request) {
	var req finance.RecordPaymentInput
	if err := httpx.DecodeJSONWithLimit(w, r, &req, finance.MaxReceiptJSONBodyBytes); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(req.Splits) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", "ödeme tutarı giriniz")
		return
	}
	receiptMime, err := finance.ValidateReceiptDataURL(req.ReceiptData)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}

	var recordedTx localstore.PaymentTransaction
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		idx := -1
		for i := range snap.Receivables {
			if snap.Receivables[i].ID == req.ReceivableID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return localstore.ErrNotFound
		}
		if err := applyPaymentToReceivable(snap, &snap.Receivables[idx], req.Splits, req.Note, req.ReceiptName, receiptMime, req.ReceiptData); err != nil {
			return err
		}
		if len(snap.Transactions) > 0 {
			recordedTx = snap.Transactions[len(snap.Transactions)-1]
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "alacak kaydı bulunamadı")
			return
		}
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"id":           recordedTx.ID,
		"recorded":     true,
		"has_receipt":  recordedTx.ReceiptData != "",
		"receipt_name": recordedTx.ReceiptName,
	})
}

func (s *Server) GetCustomerLedger(w http.ResponseWriter, r *http.Request) {
	custID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz müşteri ID")
		return
	}
	var out map[string]any
	err = s.store.Read(func(snap *localstore.Snapshot) error {
		var custName string
		found := false
		for _, c := range snap.Customers {
			if c.ID == custID {
				custName = c.FullName
				found = true
				break
			}
		}
		if !found {
			return localstore.ErrNotFound
		}
		var totalDebt, totalPaid, totalRef, remBal float64
		for _, rec := range snap.Receivables {
			if rec.CustomerID != custID || rec.Status == "cancelled" {
				continue
			}
			totalDebt += rec.TotalAmount
			totalPaid += rec.PaidAmount
			totalRef += rec.RefundedAmount
			if rec.Status == "open" || rec.Status == "partial" {
				remBal += math.Max(0, rec.TotalAmount-(rec.PaidAmount-rec.RefundedAmount))
			}
		}
		txs := make([]map[string]any, 0)
		for _, tx := range snap.Transactions {
			if tx.CustomerID != custID {
				continue
			}
			txs = append(txs, map[string]any{
				"id":            tx.ID,
				"receivable_id": tx.ReceivableID,
				"customer_id":   tx.CustomerID,
				"customer_name": custName,
				"tx_type":       tx.TxType,
				"total_amount":  tx.TotalAmount,
				"note":          tx.Note,
				"has_receipt":   tx.ReceiptData != "",
				"receipt_name":  tx.ReceiptName,
				"splits":        tx.Splits,
				"created_at":    tx.CreatedAt,
			})
		}
		sort.Slice(txs, func(i, j int) bool {
			return txs[i]["created_at"].(time.Time).After(txs[j]["created_at"].(time.Time))
		})
		out = map[string]any{
			"customer_id":       custID,
			"customer_name":     custName,
			"total_debt":        finance.Round2(totalDebt),
			"total_paid":        finance.Round2(totalPaid),
			"total_refunded":    finance.Round2(totalRef),
			"remaining_balance": finance.Round2(remBal),
			"transactions":      txs,
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "müşteri bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) GetPaymentReceipt(w http.ResponseWriter, r *http.Request) {
	txID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz ödeme ID")
		return
	}
	var out finance.PaymentReceiptDTO
	err = s.store.Read(func(snap *localstore.Snapshot) error {
		for _, tx := range snap.Transactions {
			if tx.ID == txID && tx.ReceiptData != "" {
				out = finance.PaymentReceiptDTO{
					TransactionID: tx.ID,
					FileName:      tx.ReceiptName,
					MimeType:      tx.ReceiptMime,
					DataURL:       tx.ReceiptData,
					CreatedAt:     tx.CreatedAt,
				}
				return nil
			}
		}
		return localstore.ErrNotFound
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "bu ödemeye ekli dekont bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) PutPaymentReceipt(w http.ResponseWriter, r *http.Request) {
	txID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz ödeme ID")
		return
	}
	var req finance.UploadReceiptInput
	if err := httpx.DecodeJSONWithLimit(w, r, &req, finance.MaxReceiptJSONBodyBytes); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	mimeType, err := finance.ValidateReceiptDataURL(req.DataURL)
	if err != nil || mimeType == "" {
		msg := "geçerli bir dekont dosyası seçiniz"
		if err != nil {
			msg = err.Error()
		}
		httpx.WriteError(w, http.StatusBadRequest, "validation_error", msg)
		return
	}
	cleanName := finance.SanitizeReceiptFileName(req.FileName, mimeType)

	var out finance.PaymentReceiptDTO
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		for i := range snap.Transactions {
			if snap.Transactions[i].ID == txID {
				snap.Transactions[i].ReceiptName = cleanName
				snap.Transactions[i].ReceiptMime = mimeType
				snap.Transactions[i].ReceiptData = strings.TrimSpace(req.DataURL)
				out = finance.PaymentReceiptDTO{
					TransactionID: txID,
					FileName:      cleanName,
					MimeType:      mimeType,
					DataURL:       snap.Transactions[i].ReceiptData,
					CreatedAt:     snap.Transactions[i].CreatedAt,
				}
				return nil
			}
		}
		return localstore.ErrNotFound
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "ödeme kaydı bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) DeletePaymentReceipt(w http.ResponseWriter, r *http.Request) {
	txID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz ödeme ID")
		return
	}
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		for i := range snap.Transactions {
			if snap.Transactions[i].ID == txID && snap.Transactions[i].ReceiptData != "" {
				snap.Transactions[i].ReceiptName = ""
				snap.Transactions[i].ReceiptMime = ""
				snap.Transactions[i].ReceiptData = ""
				return nil
			}
		}
		return localstore.ErrNotFound
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "dekont bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": txID})
}

func (s *Server) UpdateInstallment(w http.ResponseWriter, r *http.Request) {
	instID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz taksit ID")
		return
	}
	var req finance.UpdateInstallmentInput
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		for rIdx := range snap.Receivables {
			rec := &snap.Receivables[rIdx]
			for iIdx := range rec.Installments {
				inst := &rec.Installments[iIdx]
				if inst.ID != instID {
					continue
				}
				if inst.Status == "cancelled" {
					return errors.New("validation:iptal edilmiş taksit düzenlenemez")
				}
				if req.DueDate != nil && strings.TrimSpace(*req.DueDate) != "" {
					parsed, err := time.Parse("2006-01-02", strings.TrimSpace(*req.DueDate))
					if err != nil {
						return errors.New("validation:vade tarihi YYYY-MM-DD formatında olmalıdır")
					}
					inst.DueDate = parsed.Format("2006-01-02")
				}
				oldAmt := inst.Amount
				if req.Amount != nil {
					if *req.Amount <= 0 {
						return errors.New("validation:taksit tutarı 0'dan büyük olmalıdır")
					}
					if finance.Round2(*req.Amount) < finance.Round2(inst.PaidAmount)-0.001 {
						return fmt.Errorf("validation:taksit tutarı ödenen tutardan (%.2f ₺) küçük olamaz", inst.PaidAmount)
					}
					inst.Amount = finance.Round2(*req.Amount)
				}
				if inst.PaidAmount >= inst.Amount-0.001 {
					inst.Status = "paid"
				} else if inst.PaidAmount > 0 {
					inst.Status = "partial"
				} else {
					inst.Status = "pending"
				}
				delta := finance.Round2(inst.Amount - oldAmt)
				if delta != 0 {
					rec.TotalAmount = finance.Round2(math.Max(0, rec.TotalAmount+delta))
					netPaid := finance.Round2(math.Max(0, rec.PaidAmount-rec.RefundedAmount))
					if rec.TotalAmount <= 0.001 || netPaid >= rec.TotalAmount-0.001 {
						rec.Status = "paid"
					} else if netPaid > 0 {
						rec.Status = "partial"
					} else {
						rec.Status = "open"
					}
				}
				rec.UpdatedAt = time.Now().UTC()
				return nil
			}
		}
		return localstore.ErrNotFound
	})
	if err != nil {
		if errors.Is(err, localstore.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "not_found", "taksit bulunamadı")
			return
		}
		if strings.HasPrefix(err.Error(), "validation:") {
			httpx.WriteError(w, http.StatusBadRequest, "validation_error", strings.TrimPrefix(err.Error(), "validation:"))
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "taksit güncellenemedi")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"updated": true, "id": instID})
}

func (s *Server) DeleteInstallment(w http.ResponseWriter, r *http.Request) {
	instID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz taksit ID")
		return
	}
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		for rIdx := range snap.Receivables {
			rec := &snap.Receivables[rIdx]
			for iIdx, inst := range rec.Installments {
				if inst.ID != instID {
					continue
				}
				rec.Installments = append(rec.Installments[:iIdx], rec.Installments[iIdx+1:]...)
				rec.TotalAmount = finance.Round2(math.Max(0, rec.TotalAmount-inst.Amount))
				rec.PaidAmount = finance.Round2(math.Max(0, rec.PaidAmount-inst.PaidAmount))
				if rec.PaidAmount > rec.TotalAmount {
					rec.PaidAmount = rec.TotalAmount
				}
				rec.UpdatedAt = time.Now().UTC()

				if len(rec.Installments) == 0 && rec.TotalAmount <= 0.001 {
					recID := rec.ID
					snap.Receivables = append(snap.Receivables[:rIdx], snap.Receivables[rIdx+1:]...)
					deleteTransactionsByReceivable(snap, recID)
					return nil
				}

				netPaid := finance.Round2(math.Max(0, rec.PaidAmount-rec.RefundedAmount))
				if rec.TotalAmount <= 0.001 || netPaid >= rec.TotalAmount-0.001 {
					rec.Status = "paid"
				} else if netPaid > 0 {
					rec.Status = "partial"
				} else {
					rec.Status = "open"
				}
				return nil
			}
		}
		return localstore.ErrNotFound
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "taksit bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": instID})
}

func (s *Server) DeleteReceivable(w http.ResponseWriter, r *http.Request) {
	recID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_id", "geçersiz alacak ID")
		return
	}
	err = s.store.Update(func(snap *localstore.Snapshot) error {
		found := false
		next := snap.Receivables[:0]
		for _, rec := range snap.Receivables {
			if rec.ID == recID {
				found = true
				continue
			}
			next = append(next, rec)
		}
		if !found {
			return localstore.ErrNotFound
		}
		snap.Receivables = next
		deleteTransactionsByReceivable(snap, recID)
		return nil
	})
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "alacak kaydı bulunamadı")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": recID})
}

// ============================================================================
// Helpers
// ============================================================================

func applyPaymentToReceivable(snap *localstore.Snapshot, rec *localstore.Receivable, splits []finance.PaymentSplitInput, note, receiptName, receiptMime, receiptData string) error {
	var total float64
	outSplits := make([]localstore.PaymentSplit, 0, len(splits))
	for _, sp := range splits {
		if sp.Amount <= 0 {
			return errors.New("ödeme tutarı 0'dan büyük olmalıdır")
		}
		total = finance.Round2(total + sp.Amount)
		outSplits = append(outSplits, localstore.PaymentSplit{
			Method:    string(sp.Method),
			Amount:    finance.Round2(sp.Amount),
			Reference: strings.TrimSpace(sp.Reference),
		})
	}
	remBal := finance.Round2(math.Max(0, rec.TotalAmount-(rec.PaidAmount-rec.RefundedAmount)))
	if total > remBal+0.01 {
		return fmt.Errorf("tahsilat tutarı kalan borçtan (%.2f ₺) fazla olamaz", remBal)
	}

	open := make([]finance.Installment, 0, len(rec.Installments))
	for _, inst := range rec.Installments {
		if inst.Status == "pending" || inst.Status == "partial" {
			open = append(open, finance.Installment{
				ID:         inst.ID,
				Amount:     inst.Amount,
				PaidAmount: inst.PaidAmount,
			})
		}
	}
	allocs := finance.AllocatePaymentToInstallments(total, open)
	allocMap := make(map[uuid.UUID]finance.InstallmentAllocation, len(allocs))
	for _, a := range allocs {
		allocMap[a.InstallmentID] = a
	}

	now := time.Now().UTC()
	for i := range rec.Installments {
		if a, ok := allocMap[rec.Installments[i].ID]; ok {
			rec.Installments[i].PaidAmount = a.NewPaidAmount
			rec.Installments[i].Status = a.NewStatus
			if a.NewStatus == "paid" {
				t := now
				rec.Installments[i].PaidAt = &t
			}
		}
	}

	rec.PaidAmount = finance.Round2(rec.PaidAmount + total)
	netPaid := finance.Round2(math.Max(0, rec.PaidAmount-rec.RefundedAmount))
	if netPaid >= rec.TotalAmount-0.001 {
		rec.Status = "paid"
	} else {
		rec.Status = "partial"
	}
	rec.UpdatedAt = now

	cleanReceiptName := ""
	cleanReceiptData := ""
	if receiptMime != "" && strings.TrimSpace(receiptData) != "" {
		cleanReceiptName = finance.SanitizeReceiptFileName(receiptName, receiptMime)
		cleanReceiptData = strings.TrimSpace(receiptData)
	}

	snap.Transactions = append(snap.Transactions, localstore.PaymentTransaction{
		ID:           uuid.New(),
		ReceivableID: rec.ID,
		CustomerID:   rec.CustomerID,
		TxType:       "payment",
		TotalAmount:  total,
		Splits:       outSplits,
		Note:         strings.TrimSpace(note),
		ReceiptName:  cleanReceiptName,
		ReceiptMime:  receiptMime,
		ReceiptData:  cleanReceiptData,
		CreatedAt:    now,
	})
	return nil
}

func cascadeDeletePackages(snap *localstore.Snapshot, pkgIDs map[uuid.UUID]bool) {
	if len(pkgIDs) == 0 {
		return
	}
	nextSess := snap.Sessions[:0]
	for _, ev := range snap.Sessions {
		if !pkgIDs[ev.PackageID] {
			nextSess = append(nextSess, ev)
		}
	}
	snap.Sessions = nextSess

	removedRecs := map[uuid.UUID]bool{}
	nextRecs := snap.Receivables[:0]
	for _, rec := range snap.Receivables {
		if rec.PackageID != nil && pkgIDs[*rec.PackageID] {
			removedRecs[rec.ID] = true
			continue
		}
		nextRecs = append(nextRecs, rec)
	}
	snap.Receivables = nextRecs

	nextTxs := snap.Transactions[:0]
	for _, tx := range snap.Transactions {
		if !removedRecs[tx.ReceivableID] {
			nextTxs = append(nextTxs, tx)
		}
	}
	snap.Transactions = nextTxs
}

func deleteTransactionsByReceivable(snap *localstore.Snapshot, recID uuid.UUID) {
	next := snap.Transactions[:0]
	for _, tx := range snap.Transactions {
		if tx.ReceivableID != recID {
			next = append(next, tx)
		}
	}
	snap.Transactions = next
}

func customerExists(snap *localstore.Snapshot, id uuid.UUID) bool {
	for _, c := range snap.Customers {
		if c.ID == id {
			return true
		}
	}
	return false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
