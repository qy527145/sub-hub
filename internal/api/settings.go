package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":    settings,
		"version":     s.cfg.Version,
		"sub_base":    s.baseURL(r),
		"server_time": time.Now().UTC(),
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if !readJSON(w, r, &in) {
		return
	}
	allowed := map[string]bool{
		"site_name": true, "public_base_url": true, "default_user_agent": true,
		"upstream_timeout": true, "http_proxy": true, "auto_refresh": true,
		"refresh_interval": true, "currency": true, "sub_update_interval": true,
	}
	updates := map[string]string{}
	for k, v := range in {
		if !allowed[k] {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "site_name":
			if v == "" || len(v) > 60 {
				jsonError(w, http.StatusBadRequest, "站点名称不能为空且不超过 60 字")
				return
			}
		case "public_base_url":
			if v != "" {
				u, err := url.Parse(v)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
					jsonError(w, http.StatusBadRequest, "公开地址必须是 http(s) URL")
					return
				}
			}
		case "default_user_agent":
			if v == "" {
				jsonError(w, http.StatusBadRequest, "默认 UA 不能为空")
				return
			}
		case "upstream_timeout":
			if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 120 {
				jsonError(w, http.StatusBadRequest, "上游超时需在 1-120 秒之间")
				return
			}
		case "http_proxy":
			if v != "" {
				u, err := url.Parse(v)
				if err != nil || u.Scheme == "" || u.Host == "" {
					jsonError(w, http.StatusBadRequest, "代理地址无效")
					return
				}
				switch strings.ToLower(u.Scheme) {
				case "http", "https", "socks5", "socks5h":
				default:
					jsonError(w, http.StatusBadRequest, "代理仅支持 http/https/socks5")
					return
				}
			}
		case "auto_refresh":
			if v != "0" && v != "1" {
				jsonError(w, http.StatusBadRequest, "auto_refresh 只能是 0 或 1")
				return
			}
		case "refresh_interval":
			if n, err := strconv.Atoi(v); err != nil || n < 60 || n > 2592000 {
				jsonError(w, http.StatusBadRequest, "刷新间隔需在 60-2592000 秒之间")
				return
			}
		case "sub_update_interval":
			if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 168 {
				jsonError(w, http.StatusBadRequest, "客户端更新间隔需在 1-168 小时之间")
				return
			}
		case "currency":
			v = strings.ToUpper(v)
			if len(v) != 3 {
				jsonError(w, http.StatusBadRequest, "币种应为 3 位代码")
				return
			}
		}
		updates[k] = v
	}
	if err := s.store.UpdateSettings(updates); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	settings, _ := s.store.GetSettings()
	writeJSON(w, http.StatusOK, map[string]any{"settings": settings, "sub_base": s.baseURL(r)})
}
