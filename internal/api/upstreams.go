package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"subhub/internal/service"
	"subhub/internal/store"
	"subhub/internal/subscription"
)

type upstreamInput struct {
	Name            string                `json:"name"`
	URL             string                `json:"url"`
	FallbackURLs    []string              `json:"fallback_urls"`
	Source          string                `json:"source"`
	Content         string                `json:"content"`
	Format          string                `json:"format"`
	AdapterID       *int64                `json:"adapter_id"`
	Enabled         *bool                 `json:"enabled"`
	UserAgent       string                `json:"user_agent"`
	Headers         map[string]string     `json:"headers"`
	ProxyURL        string                `json:"proxy_url"`
	Insecure        *bool                 `json:"insecure"`
	RefreshInterval *int                  `json:"refresh_interval"`
	SortOrder       int                   `json:"sort_order"`
	Notes           string                `json:"notes"`
	APIConfig       *store.APIAuthConfig  `json:"api_config"`
	APICredentials  *store.APICredentials `json:"api_credentials"`
	UpstreamID      int64                 `json:"upstream_id"`
}

var upstreamFormats = map[string]bool{
	"auto": true, "clash": true, "base64": true, "uri": true,
	"singbox": true, "v2ray": true, "surge": true, "custom": true,
	"ssd": true, "sip008": true,
}

func (s *Server) validateUpstreamInput(w http.ResponseWriter, in *upstreamInput, existing *store.Upstream) *store.Upstream {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		jsonError(w, http.StatusBadRequest, "上游名称不能为空")
		return nil
	}
	if len(in.Name) > 100 {
		jsonError(w, http.StatusBadRequest, "上游名称过长")
		return nil
	}
	if in.Source == "" {
		if in.Content != "" && in.URL == "" {
			in.Source = "content"
		} else {
			in.Source = "url"
		}
	}
	if in.Source != "url" && in.Source != "content" && in.Source != "api" {
		jsonError(w, http.StatusBadRequest, "source 只能是 url、content 或 api")
		return nil
	}
	if in.Source == "api" {
		if in.APIConfig == nil {
			if existing == nil || existing.Source != "api" {
				jsonError(w, http.StatusBadRequest, "API 上游缺少认证配置")
				return nil
			}
			cfg := existing.APIConfig
			in.APIConfig = &cfg
		}
		cfg := service.NormalizeAPIConfig(*in.APIConfig)
		if err := service.ValidateAPIConfig(cfg); err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return nil
		}
		in.APIConfig = &cfg
	}
	if in.Source == "url" {
		if err := validateUpstreamURL(in.URL); err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return nil
		}
		for _, u := range in.FallbackURLs {
			if strings.TrimSpace(u) == "" {
				continue
			}
			if err := validateUpstreamURL(u); err != nil {
				jsonError(w, http.StatusBadRequest, "备用地址无效: "+err.Error())
				return nil
			}
		}
	} else if in.Source == "content" {
		if strings.TrimSpace(in.Content) == "" {
			jsonError(w, http.StatusBadRequest, "手动内容不能为空")
			return nil
		}
	}
	if in.Format == "" {
		in.Format = "auto"
	}
	if !upstreamFormats[in.Format] {
		jsonError(w, http.StatusBadRequest, "不支持的订阅格式: "+in.Format)
		return nil
	}
	if in.Format == "custom" && in.AdapterID == nil {
		jsonError(w, http.StatusBadRequest, "自定义格式需要选择一个适配器")
		return nil
	}
	if in.AdapterID != nil {
		if _, err := s.store.GetAdapter(*in.AdapterID); err != nil {
			jsonError(w, http.StatusBadRequest, "适配器不存在")
			return nil
		}
	}
	if in.ProxyURL != "" {
		u, err := url.Parse(in.ProxyURL)
		if err != nil || u.Scheme == "" || u.Host == "" {
			jsonError(w, http.StatusBadRequest, "代理地址无效，例如 http://127.0.0.1:7890")
			return nil
		}
	}

	defaultInterval := 3600
	if n, err := strconv.Atoi(s.store.GetSetting("refresh_interval", "3600")); err == nil && n >= 60 {
		defaultInterval = n
	}
	u := &store.Upstream{
		Name:            in.Name,
		URL:             strings.TrimSpace(in.URL),
		FallbackURLs:    cleanStringList(in.FallbackURLs),
		Source:          in.Source,
		Content:         in.Content,
		Format:          in.Format,
		AdapterID:       in.AdapterID,
		UserAgent:       strings.TrimSpace(in.UserAgent),
		Headers:         cleanHeaders(in.Headers),
		ProxyURL:        strings.TrimSpace(in.ProxyURL),
		SortOrder:       in.SortOrder,
		Notes:           in.Notes,
		Enabled:         true,
		RefreshInterval: defaultInterval,
	}
	if in.Enabled != nil {
		u.Enabled = *in.Enabled
	}
	if in.Insecure != nil {
		u.Insecure = *in.Insecure
	}
	if in.RefreshInterval != nil {
		u.RefreshInterval = *in.RefreshInterval
	}
	if u.RefreshInterval < 0 {
		u.RefreshInterval = 0
	}
	if u.RefreshInterval > 30*24*3600 {
		u.RefreshInterval = 30 * 24 * 3600
	}
	if in.Source == "api" && in.APIConfig != nil {
		u.APIConfig = *in.APIConfig
	}
	if existing != nil {
		u.ID = existing.ID
		if in.Enabled == nil {
			u.Enabled = existing.Enabled
		}
		if in.Insecure == nil {
			u.Insecure = existing.Insecure
		}
		if in.RefreshInterval == nil {
			u.RefreshInterval = existing.RefreshInterval
		}
		if in.Source == "api" {
			u.APIStatus = existing.APIStatus
			u.APISecrets = existing.APISecrets
		}
	}
	return u
}

func validateUpstreamURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("订阅地址不能为空")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("订阅地址无效: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("订阅地址必须是 http(s)")
	}
	if u.Host == "" {
		return fmt.Errorf("订阅地址缺少主机名")
	}
	return nil
}

func cleanStringList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func cleanHeaders(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = strings.TrimSpace(v)
	}
	return out
}

func (s *Server) handleListUpstreams(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListUpstreams()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGetUpstream(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	u, err := s.store.GetUpstream(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "上游不存在")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleCreateUpstream(w http.ResponseWriter, r *http.Request) {
	var in upstreamInput
	if !readJSON(w, r, &in) {
		return
	}
	u := s.validateUpstreamInput(w, &in, nil)
	if u == nil {
		return
	}
	if u.Source == "api" {
		creds := store.APICredentials{}
		if in.APICredentials != nil {
			creds = *in.APICredentials
		}
		enc, status, _, err := s.svc.PrepareAPIAuth("", u.APIConfig, creds, store.APIStatus{}, true)
		if err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
		u.APISecrets = enc
		u.APIStatus = status
	}
	id, err := s.store.CreateUpstream(u)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	created, _ := s.store.GetUpstream(id)
	if created != nil && created.Enabled {
		if created.Source == "content" || created.Source == "api" {
			ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
			_, _ = s.svc.RefreshUpstream(ctx, id)
			cancel()
			created, _ = s.store.GetUpstream(id)
		} else {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()
				_, _ = s.svc.RefreshUpstream(ctx, id)
			}()
		}
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateUpstream(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	existing, err := s.store.GetUpstream(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "上游不存在")
		return
	}
	var in upstreamInput
	if !readJSON(w, r, &in) {
		return
	}
	u := s.validateUpstreamInput(w, &in, existing)
	if u == nil {
		return
	}
	var secretsEnc string
	credentialsChanged := false
	if u.Source == "api" {
		creds := store.APICredentials{}
		if in.APICredentials != nil {
			creds = *in.APICredentials
		}
		enc, status, changed, err := s.svc.PrepareAPIAuth(existing.APISecrets, u.APIConfig, creds, existing.APIStatus, false)
		if err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
		secretsEnc = enc
		credentialsChanged = changed
		u.APISecrets = enc
		u.APIStatus = status
	}
	if err := s.store.UpdateUpstream(u); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if u.Source == "api" {
		_ = s.store.SaveUpstreamAuth(id, secretsEnc, u.APIStatus)
	} else if existing.Source == "api" {
		_ = s.store.SaveUpstreamAuth(id, "", store.APIStatus{})
	}
	if credentialsChanged || upstreamFetchConfigChanged(existing, u) {
		_ = s.store.ClearUpstreamCache(id)
	}
	updated, _ := s.store.GetUpstream(id)
	if updated != nil && updated.Enabled {
		if updated.Source == "content" || updated.Source == "api" {
			ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
			_, _ = s.svc.RefreshUpstream(ctx, id)
			cancel()
			updated, _ = s.store.GetUpstream(id)
		} else {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()
				_, _ = s.svc.RefreshUpstream(ctx, id)
			}()
		}
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteUpstream(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	if err := s.store.DeleteUpstream(id); err != nil {
		jsonError(w, http.StatusNotFound, "上游不存在")
		return
	}
	// Remove dangling IDs from profiles so their selections stay clean.
	if profiles, err := s.store.ListProfiles(); err == nil {
		for i := range profiles {
			p := profiles[i]
			kept := p.UpstreamIDs[:0]
			changed := false
			for _, uid := range p.UpstreamIDs {
				if uid == id {
					changed = true
					continue
				}
				kept = append(kept, uid)
			}
			if changed {
				p.UpstreamIDs = kept
				_ = s.store.UpdateProfile(&p)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRefreshUpstream(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	res, err := s.svc.RefreshUpstream(ctx, id)
	if err != nil {
		status := http.StatusBadGateway
		payload := map[string]any{"error": err.Error()}
		if res != nil {
			payload["refresh"] = map[string]any{
				"status": res.Status,
				"format": res.Format,
			}
		}
		writeJSON(w, status, payload)
		return
	}
	upstream, _ := s.store.GetUpstream(id)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"format":       res.Format,
		"status":       res.Status,
		"not_modified": res.NotModified,
		"node_count":   len(res.Nodes),
		"upstream":     upstream,
	})
}

func (s *Server) handleUpstreamNodes(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	u, err := s.store.GetUpstream(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "上游不存在")
		return
	}
	nodes := []subscription.Node{}
	if strings.TrimSpace(u.CacheNodes) != "" {
		_ = json.Unmarshal([]byte(u.CacheNodes), &nodes)
	}
	if len(nodes) > 1000 {
		nodes = nodes[:1000]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"nodes":           nodes,
		"node_count":      u.NodeCount,
		"format":          u.LastFormat,
		"last_fetched_at": u.LastFetchedAt,
		"last_error":      u.LastError,
	})
}

func (s *Server) handleTestUpstream(w http.ResponseWriter, r *http.Request) {
	var in upstreamInput
	if !readJSON(w, r, &in) {
		return
	}
	if in.Source == "" {
		if in.Content != "" && in.URL == "" {
			in.Source = "content"
		} else {
			in.Source = "url"
		}
	}
	if in.Source == "api" {
		if in.APIConfig != nil {
			cfg := service.NormalizeAPIConfig(*in.APIConfig)
			if err := service.ValidateAPIConfig(cfg); err != nil {
				jsonError(w, http.StatusBadRequest, err.Error())
				return
			}
			in.APIConfig = &cfg
		} else if in.UpstreamID == 0 {
			jsonError(w, http.StatusBadRequest, "API 上游缺少认证配置")
			return
		}
	} else if in.Source == "url" {
		if err := validateUpstreamURL(in.URL); err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else if strings.TrimSpace(in.Content) == "" {
		jsonError(w, http.StatusBadRequest, "请填写订阅内容")
		return
	}
	if in.Format == "" {
		in.Format = "auto"
	}
	if !upstreamFormats[in.Format] {
		jsonError(w, http.StatusBadRequest, "不支持的订阅格式")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	res, err := s.svc.TestUpstream(ctx, serviceTestInput(in))
	if err != nil {
		jsonError(w, http.StatusBadGateway, err.Error())
		return
	}
	nodes := res.Nodes
	if len(nodes) > 200 {
		nodes = nodes[:200]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"nodes":  nodes,
		"count":  len(res.Nodes),
		"format": res.Format,
		"status": res.Status,
		"bytes":  res.Bytes,
	})
}

func serviceTestInput(in upstreamInput) service.TestInput {
	out := service.TestInput{
		Source:         in.Source,
		URL:            in.URL,
		FallbackURLs:   in.FallbackURLs,
		Content:        in.Content,
		Format:         in.Format,
		AdapterID:      in.AdapterID,
		UserAgent:      in.UserAgent,
		Headers:        in.Headers,
		ProxyURL:       in.ProxyURL,
		APIConfig:      in.APIConfig,
		APICredentials: in.APICredentials,
		UpstreamID:     in.UpstreamID,
	}
	if in.Insecure != nil {
		out.Insecure = *in.Insecure
	}
	return out
}

func upstreamFetchConfigChanged(a, b *store.Upstream) bool {
	if a == nil || b == nil {
		return true
	}
	if a.URL != b.URL || a.Source != b.Source || a.Content != b.Content ||
		a.Format != b.Format || a.UserAgent != b.UserAgent || a.ProxyURL != b.ProxyURL ||
		a.Insecure != b.Insecure {
		return true
	}
	if string(mustJSON(a.APIConfig)) != string(mustJSON(b.APIConfig)) {
		return true
	}
	if (a.AdapterID == nil) != (b.AdapterID == nil) {
		return true
	}
	if a.AdapterID != nil && b.AdapterID != nil && *a.AdapterID != *b.AdapterID {
		return true
	}
	if strings.Join(a.FallbackURLs, "\n") != strings.Join(b.FallbackURLs, "\n") {
		return true
	}
	if len(a.Headers) != len(b.Headers) {
		return true
	}
	for k, v := range a.Headers {
		if b.Headers[k] != v {
			return true
		}
	}
	return false
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
