package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"subhub/internal/secretbox"
	"subhub/internal/service"
	"subhub/internal/store"
)

type Config struct {
	WebDir     string
	WebFS      fs.FS
	Version    string
	SessionTTL time.Duration
	Box        *secretbox.Box
}

type Server struct {
	store *store.Store
	svc   *service.Service
	cfg   Config

	loginMu       sync.Mutex
	loginAttempts map[string][]time.Time
}

func New(st *store.Store, svc *service.Service, cfg Config) *Server {
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 30 * 24 * time.Hour
	}
	if cfg.WebDir == "" {
		cfg.WebDir = "web/dist"
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	return &Server{
		store:         st,
		svc:           svc,
		cfg:           cfg,
		loginAttempts: map[string][]time.Time{},
	}
}

func (s *Server) Handler() http.Handler {
	root := http.NewServeMux()

	root.HandleFunc("GET /api/health", s.handleHealth)
	root.HandleFunc("POST /api/auth/login", s.handleLogin)
	root.HandleFunc("POST /api/v1/traffic/report", s.handleTrafficReport)
	root.HandleFunc("GET /sub", s.handleSub)
	root.HandleFunc("GET /sub/", s.handleSub)
	root.HandleFunc("GET /sub/{token}", s.handleSub)
	root.HandleFunc("GET /sub/{token}/{name...}", s.handleSub)
	root.HandleFunc("GET /sub-qr/{token}", s.handleSubQR)

	api := http.NewServeMux()
	api.HandleFunc("POST /api/auth/logout", s.handleLogout)
	api.HandleFunc("GET /api/auth/me", s.handleMe)
	api.HandleFunc("POST /api/auth/password", s.handleChangePassword)

	api.HandleFunc("GET /api/dashboard", s.handleDashboard)
	api.HandleFunc("POST /api/refresh-all", s.handleRefreshAll)

	api.HandleFunc("GET /api/upstreams", s.handleListUpstreams)
	api.HandleFunc("POST /api/upstreams", s.handleCreateUpstream)
	api.HandleFunc("POST /api/upstreams/test", s.handleTestUpstream)
	api.HandleFunc("GET /api/upstreams/{id}", s.handleGetUpstream)
	api.HandleFunc("PUT /api/upstreams/{id}", s.handleUpdateUpstream)
	api.HandleFunc("DELETE /api/upstreams/{id}", s.handleDeleteUpstream)
	api.HandleFunc("POST /api/upstreams/{id}/refresh", s.handleRefreshUpstream)
	api.HandleFunc("GET /api/upstreams/{id}/nodes", s.handleUpstreamNodes)

	api.HandleFunc("GET /api/adapters", s.handleListAdapters)
	api.HandleFunc("POST /api/adapters", s.handleCreateAdapter)
	api.HandleFunc("POST /api/adapters/test", s.handleTestAdapter)
	api.HandleFunc("GET /api/adapters/{id}", s.handleGetAdapter)
	api.HandleFunc("PUT /api/adapters/{id}", s.handleUpdateAdapter)
	api.HandleFunc("DELETE /api/adapters/{id}", s.handleDeleteAdapter)

	api.HandleFunc("GET /api/profiles", s.handleListProfiles)
	api.HandleFunc("POST /api/profiles", s.handleCreateProfile)
	api.HandleFunc("GET /api/profiles/{id}", s.handleGetProfile)
	api.HandleFunc("PUT /api/profiles/{id}", s.handleUpdateProfile)
	api.HandleFunc("DELETE /api/profiles/{id}", s.handleDeleteProfile)
	api.HandleFunc("POST /api/profiles/{id}/preview", s.handlePreviewProfile)
	api.HandleFunc("POST /api/profiles/{id}/rotate-token", s.handleRotateProfileToken)

	api.HandleFunc("GET /api/recipients", s.handleListRecipients)
	api.HandleFunc("POST /api/recipients", s.handleCreateRecipient)
	api.HandleFunc("GET /api/recipients/{id}", s.handleGetRecipient)
	api.HandleFunc("PUT /api/recipients/{id}", s.handleUpdateRecipient)
	api.HandleFunc("DELETE /api/recipients/{id}", s.handleDeleteRecipient)
	api.HandleFunc("GET /api/recipients/{id}/usage", s.handleRecipientUsage)
	api.HandleFunc("POST /api/recipients/{id}/reset-traffic", s.handleResetRecipientTraffic)
	api.HandleFunc("POST /api/recipients/{id}/rotate", s.handleRotateRecipientKeys)
	api.HandleFunc("POST /api/recipients/{id}/apply-plan", s.handleApplyPlan)

	api.HandleFunc("GET /api/plans", s.handleListPlans)
	api.HandleFunc("POST /api/plans", s.handleCreatePlan)
	api.HandleFunc("GET /api/plans/{id}", s.handleGetPlan)
	api.HandleFunc("PUT /api/plans/{id}", s.handleUpdatePlan)
	api.HandleFunc("DELETE /api/plans/{id}", s.handleDeletePlan)

	api.HandleFunc("GET /api/orders", s.handleListOrders)
	api.HandleFunc("PATCH /api/orders/{id}", s.handleUpdateOrder)

	api.HandleFunc("GET /api/logs/access", s.handleAccessLogs)
	api.HandleFunc("GET /api/logs/traffic", s.handleTrafficLogs)

	api.HandleFunc("GET /api/settings", s.handleGetSettings)
	api.HandleFunc("PUT /api/settings", s.handleUpdateSettings)

	root.Handle("/api/", s.requireAuth(api))
	root.Handle("/", s.staticHandler())
	return s.recoverMiddleware(root)
}

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic handling %s %s: %v", r.Method, r.URL.Path, rec)
				if strings.HasPrefix(r.URL.Path, "/api/") {
					jsonError(w, http.StatusInternalServerError, "internal server error")
				} else {
					http.Error(w, "internal server error", http.StatusInternalServerError)
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := s.sessionUser(r)
		if err != nil {
			jsonError(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if err := s.checkCSRF(r); err != nil {
				jsonError(w, http.StatusForbidden, err.Error())
				return
			}
		}
		ctx := context.WithValue(r.Context(), userContextKey{}, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) checkCSRF(r *http.Request) error {
	if r.Header.Get("X-Requested-With") != "subhub" {
		return errors.New("缺少 X-Requested-With 请求头")
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return errors.New("跨站请求被拒绝")
		}
	}
	return nil
}

const sessionCookie = "subhub_session"

type userContextKey struct{}

func currentUser(r *http.Request) *store.AdminUser {
	u, _ := r.Context().Value(userContextKey{}).(*store.AdminUser)
	return u
}

func (s *Server) sessionUser(r *http.Request) (*store.AdminUser, error) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil, err
	}
	return s.store.SessionUser(cookie.Value)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(s.cfg.SessionTTL / time.Second),
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"version":   s.cfg.Version,
		"site_name": s.store.GetSetting("site_name", "SubHub"),
		"time":      time.Now().UTC(),
	})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	d, err := s.store.Dashboard()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleRefreshAll(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	errs := s.svc.RefreshAll(ctx)
	out := make([]map[string]any, 0, len(errs))
	for id, msg := range errs {
		out = append(out, map[string]any{"upstream_id": id, "error": msg})
	}
	writeJSON(w, http.StatusOK, map[string]any{"errors": out})
}

func (s *Server) handleAccessLogs(w http.ResponseWriter, r *http.Request) {
	limit, offset := pageParams(r)
	page, err := s.store.AccessLogs(limit, offset)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleTrafficLogs(w http.ResponseWriter, r *http.Request) {
	limit, offset := pageParams(r)
	page, err := s.store.TrafficReports(limit, offset)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func pageParams(r *http.Request) (int, int) {
	limit := 50
	offset := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			offset = n
		}
	}
	return limit, offset
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write json: %v", err)
	}
}

func jsonError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message})
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	if err := dec.Decode(dst); err != nil {
		jsonError(w, http.StatusBadRequest, "请求体不是合法 JSON: "+err.Error())
		return false
	}
	return true
}

func jsonDecodeLimited(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	err := dec.Decode(dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func (s *Server) baseURL(r *http.Request) string {
	if base := strings.TrimSpace(s.store.GetSetting("public_base_url", "")); base != "" {
		return strings.TrimRight(base, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if v := r.Header.Get("X-Forwarded-Proto"); v != "" {
		scheme = strings.TrimSpace(strings.Split(v, ",")[0])
	}
	host := r.Host
	if host == "" {
		host = "localhost:8080"
	}
	return scheme + "://" + host
}

func (s *Server) subURL(r *http.Request, token string) string {
	return s.baseURL(r) + "/sub/" + token
}

func (s *Server) staticHandler() http.Handler {
	webFS := s.cfg.WebFS
	if webFS == nil {
		webFS = os.DirFS(s.cfg.WebDir)
	}
	fileServer := http.FileServer(http.FS(webFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			jsonError(w, http.StatusNotFound, "not found")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		clean := path.Clean("/" + r.URL.Path)
		rel := strings.TrimPrefix(clean, "/")
		if info, err := fs.Stat(webFS, rel); err == nil && !info.IsDir() {
			if strings.HasPrefix(clean, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(clean, "/assets/") {
			http.NotFound(w, r)
			return
		}
		index, err := fs.ReadFile(webFS, "index.html")
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `<!doctype html><html><body style="font-family:system-ui;background:#0b1020;color:#e5e7eb;padding:40px">
<h2>SubHub 前端尚未构建</h2>
<p>开发模式：<code>bun run dev</code>，然后访问 <a style="color:#7dd3fc" href="http://localhost:5173">http://localhost:5173</a></p>
<p>生产模式：<code>bun run build</code> 后重新编译二进制。</p></body></html>`)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(index)))
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(index)
	})
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[0]); ip != "" {
			return ip
		}
	}
	if xr := r.Header.Get("X-Real-IP"); xr != "" {
		return strings.TrimSpace(xr)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func validTokenFormat(token string) bool {
	if len(token) < 16 || len(token) > 128 {
		return false
	}
	for _, r := range token {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}
