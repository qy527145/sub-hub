package api

import (
	"net/http"
	"regexp"
	"strings"

	"subhub/internal/store"
	"subhub/internal/subscription"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func (s *Server) handleListAdapters(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListAdapters()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGetAdapter(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	a, err := s.store.GetAdapter(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "适配器不存在")
		return
	}
	writeJSON(w, http.StatusOK, a)
}

type adapterInput struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	Script      string `json:"script"`
	Enabled     *bool  `json:"enabled"`
}

func validateAdapterInput(w http.ResponseWriter, in *adapterInput, existing *store.Adapter) *store.Adapter {
	in.Name = strings.TrimSpace(in.Name)
	in.Slug = strings.TrimSpace(strings.ToLower(in.Slug))
	in.Script = strings.TrimSpace(in.Script)
	if in.Name == "" {
		jsonError(w, http.StatusBadRequest, "适配器名称不能为空")
		return nil
	}
	if in.Script == "" {
		jsonError(w, http.StatusBadRequest, "脚本不能为空")
		return nil
	}
	if len(in.Script) > 256<<10 {
		jsonError(w, http.StatusBadRequest, "脚本过大（上限 256KB）")
		return nil
	}
	if in.Slug == "" {
		in.Slug = slugify(in.Name)
	}
	if !slugPattern.MatchString(in.Slug) {
		jsonError(w, http.StatusBadRequest, "slug 只能使用小写字母、数字、- 和 _，长度 1-64")
		return nil
	}
	a := &store.Adapter{
		Name:        in.Name,
		Slug:        in.Slug,
		Description: in.Description,
		Script:      in.Script,
		Enabled:     true,
	}
	if in.Enabled != nil {
		a.Enabled = *in.Enabled
	}
	if existing != nil {
		a.ID = existing.ID
		if in.Enabled == nil {
			a.Enabled = existing.Enabled
		}
	}
	return a
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == ' ' || r == '.' || r == '/':
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-_")
	if len(out) < 2 {
		out = "adapter-" + store.RandomToken(4)
		out = strings.ToLower(out)
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

func (s *Server) handleCreateAdapter(w http.ResponseWriter, r *http.Request) {
	var in adapterInput
	if !readJSON(w, r, &in) {
		return
	}
	a := validateAdapterInput(w, &in, nil)
	if a == nil {
		return
	}
	id, err := s.store.CreateAdapter(a)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			jsonError(w, http.StatusConflict, "slug 已存在")
			return
		}
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	created, _ := s.store.GetAdapter(id)
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateAdapter(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	existing, err := s.store.GetAdapter(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "适配器不存在")
		return
	}
	var in adapterInput
	if !readJSON(w, r, &in) {
		return
	}
	a := validateAdapterInput(w, &in, existing)
	if a == nil {
		return
	}
	if err := s.store.UpdateAdapter(a); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			jsonError(w, http.StatusConflict, "slug 已存在")
			return
		}
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := s.store.GetAdapter(id)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteAdapter(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	if err := s.store.DeleteAdapter(id); err != nil {
		jsonError(w, http.StatusNotFound, "适配器不存在")
		return
	}
	// Upstreams using this adapter fall back to auto detection.
	if ups, err := s.store.ListUpstreams(); err == nil {
		for i := range ups {
			u := ups[i]
			if u.AdapterID != nil && *u.AdapterID == id {
				u.AdapterID = nil
				if u.Format == "custom" || u.Format == "js" {
					u.Format = "auto"
				}
				_ = s.store.UpdateUpstream(&u)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type adapterTestInput struct {
	AdapterID   *int64 `json:"adapter_id"`
	Script      string `json:"script"`
	Body        string `json:"body"`
	ContentType string `json:"content_type"`
	URL         string `json:"url"`
}

func (s *Server) handleTestAdapter(w http.ResponseWriter, r *http.Request) {
	var in adapterTestInput
	if !readJSON(w, r, &in) {
		return
	}
	script := in.Script
	if in.AdapterID != nil {
		a, err := s.store.GetAdapter(*in.AdapterID)
		if err != nil {
			jsonError(w, http.StatusNotFound, "适配器不存在")
			return
		}
		script = a.Script
	}
	if strings.TrimSpace(script) == "" {
		jsonError(w, http.StatusBadRequest, "脚本不能为空")
		return
	}
	if strings.TrimSpace(in.Body) == "" {
		jsonError(w, http.StatusBadRequest, "请提供测试内容")
		return
	}
	if len(in.Body) > 2<<20 {
		jsonError(w, http.StatusBadRequest, "测试内容过大")
		return
	}
	nodes, err := subscription.ParseCustomScript(script, subscription.ParseInput{
		Body:        []byte(in.Body),
		ContentType: in.ContentType,
		URL:         in.URL,
	})
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	total := len(nodes)
	if len(nodes) > 200 {
		nodes = nodes[:200]
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes, "count": total})
}
