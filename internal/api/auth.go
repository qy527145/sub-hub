package api

import (
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); origin != "" {
		if u, err := url.Parse(origin); err != nil || !strings.EqualFold(u.Host, r.Host) {
			jsonError(w, http.StatusForbidden, "跨站请求被拒绝")
			return
		}
	}
	ip := clientIP(r)
	if !s.loginAllowed(ip) {
		jsonError(w, http.StatusTooManyRequests, "登录尝试过于频繁，请稍后再试")
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if input.Username == "" || input.Password == "" {
		jsonError(w, http.StatusBadRequest, "请输入用户名和密码")
		return
	}
	user, err := s.store.GetAdminByUsername(input.Username)
	if err != nil || !s.store.CheckPassword(user.ID, input.Password) {
		s.loginFailed(ip)
		jsonError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	s.loginSucceeded(ip)
	token, err := s.store.CreateSession(user.ID, s.cfg.SessionTTL)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.setSessionCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":      user,
		"site_name": s.store.GetSetting("site_name", "SubHub"),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.store.DeleteSession(c.Value)
	}
	s.clearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"user":      user,
		"site_name": s.store.GetSetting("site_name", "SubHub"),
		"version":   s.cfg.Version,
	})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	var input struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !s.store.CheckPassword(user.ID, input.Current) {
		jsonError(w, http.StatusBadRequest, "当前密码不正确")
		return
	}
	if len(input.New) < 8 {
		jsonError(w, http.StatusBadRequest, "新密码至少 8 位")
		return
	}
	if input.New == input.Current {
		jsonError(w, http.StatusBadRequest, "新密码不能与当前密码相同")
		return
	}
	if err := s.store.SetPassword(user.ID, input.New); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	currentToken := ""
	if c, err := r.Cookie(sessionCookie); err == nil {
		currentToken = c.Value
	}
	s.store.DeleteUserSessions(user.ID, currentToken)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

const (
	loginWindow    = 10 * time.Minute
	loginMaxFailed = 6
)

func (s *Server) loginAllowed(ip string) bool {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	now := time.Now()
	attempts := s.loginAttempts[ip]
	kept := attempts[:0]
	for _, t := range attempts {
		if now.Sub(t) < loginWindow {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(s.loginAttempts, ip)
	} else {
		s.loginAttempts[ip] = kept
	}
	return len(kept) < loginMaxFailed
}

func (s *Server) loginFailed(ip string) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	s.loginAttempts[ip] = append(s.loginAttempts[ip], time.Now())
}

func (s *Server) loginSucceeded(ip string) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	delete(s.loginAttempts, ip)
}
