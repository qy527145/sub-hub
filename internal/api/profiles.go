package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"subhub/internal/store"
)

type profileInput struct {
	Name         string             `json:"name"`
	Slug         string             `json:"slug"`
	Description  string             `json:"description"`
	UpstreamIDs  []int64            `json:"upstream_ids"`
	IncludeRegex string             `json:"include_regex"`
	ExcludeRegex string             `json:"exclude_regex"`
	IncludeTypes []string           `json:"include_types"`
	ExcludeTypes []string           `json:"exclude_types"`
	RenameRules  []store.RenameRule `json:"rename_rules"`
	Prefix       string             `json:"prefix"`
	Dedupe       *bool              `json:"dedupe"`
	Target       string             `json:"target"`
	Enabled      *bool              `json:"enabled"`
}

var profileTargets = map[string]bool{
	"auto": true, "clash": true, "base64": true, "singbox": true,
	"uri": true, "surge": true, "clash-provider": true,
}

func (s *Server) validateProfileInput(w http.ResponseWriter, in *profileInput, existing *store.Profile) *store.Profile {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		jsonError(w, http.StatusBadRequest, "订阅组名称不能为空")
		return nil
	}
	if len(in.Name) > 120 {
		jsonError(w, http.StatusBadRequest, "订阅组名称过长")
		return nil
	}
	in.Slug = strings.TrimSpace(strings.ToLower(in.Slug))
	if in.Slug == "" {
		in.Slug = slugify(in.Name)
	}
	if !slugPattern.MatchString(in.Slug) {
		jsonError(w, http.StatusBadRequest, "slug 只能使用小写字母、数字、- 和 _")
		return nil
	}
	in.Target = normalizeProfileTarget(in.Target)
	if !profileTargets[in.Target] {
		jsonError(w, http.StatusBadRequest, "不支持的输出格式: "+in.Target)
		return nil
	}
	if in.IncludeRegex != "" {
		if _, err := regexp.Compile(in.IncludeRegex); err != nil {
			jsonError(w, http.StatusBadRequest, "包含正则无效: "+err.Error())
			return nil
		}
	}
	if in.ExcludeRegex != "" {
		if _, err := regexp.Compile(in.ExcludeRegex); err != nil {
			jsonError(w, http.StatusBadRequest, "排除正则无效: "+err.Error())
			return nil
		}
	}
	for _, rule := range in.RenameRules {
		if rule.Pattern == "" {
			continue
		}
		if _, err := regexp.Compile(rule.Pattern); err != nil {
			jsonError(w, http.StatusBadRequest, "重命名正则无效: "+err.Error())
			return nil
		}
	}
	for _, id := range in.UpstreamIDs {
		if _, err := s.store.GetUpstream(id); err != nil {
			jsonError(w, http.StatusBadRequest, "选择的上游不存在")
			return nil
		}
	}
	profiles, _ := s.store.ListProfiles()
	for _, p := range profiles {
		if p.Slug == in.Slug && (existing == nil || p.ID != existing.ID) {
			jsonError(w, http.StatusConflict, "slug 已被其他订阅组使用")
			return nil
		}
	}
	types := make([]string, 0, len(in.IncludeTypes))
	for _, t := range in.IncludeTypes {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			types = append(types, t)
		}
	}
	excludeTypes := make([]string, 0, len(in.ExcludeTypes))
	for _, t := range in.ExcludeTypes {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			excludeTypes = append(excludeTypes, t)
		}
	}
	p := &store.Profile{
		Name:         in.Name,
		Slug:         in.Slug,
		Description:  in.Description,
		UpstreamIDs:  in.UpstreamIDs,
		IncludeRegex: strings.TrimSpace(in.IncludeRegex),
		ExcludeRegex: strings.TrimSpace(in.ExcludeRegex),
		IncludeTypes: types,
		ExcludeTypes: excludeTypes,
		RenameRules:  in.RenameRules,
		Prefix:       in.Prefix,
		Dedupe:       true,
		Target:       in.Target,
		Enabled:      true,
	}
	if in.Dedupe != nil {
		p.Dedupe = *in.Dedupe
	}
	if in.Enabled != nil {
		p.Enabled = *in.Enabled
	}
	if existing != nil {
		p.ID = existing.ID
		p.Token = existing.Token
		if in.Dedupe == nil {
			p.Dedupe = existing.Dedupe
		}
		if in.Enabled == nil {
			p.Enabled = existing.Enabled
		}
	}
	return p
}

func (s *Server) enrichProfile(r *http.Request, p *store.Profile, upstreams []store.Upstream, counts map[int64]int) store.Profile {
	if upstreams == nil {
		upstreams, _ = s.store.ListUpstreams()
	}
	if counts == nil {
		counts, _ = s.store.RecipientCountsByProfile()
	}
	p.SubURL = s.subURL(r, p.Token)
	p.RecipientCount = counts[p.ID]
	selected := map[int64]bool{}
	for _, id := range p.UpstreamIDs {
		selected[id] = true
	}
	explicit := len(p.UpstreamIDs) > 0
	total := 0
	for _, u := range upstreams {
		if !u.Enabled {
			continue
		}
		if explicit && !selected[u.ID] {
			continue
		}
		total += u.NodeCount
	}
	p.NodeCount = total
	return *p
}

func (s *Server) handleListProfiles(w http.ResponseWriter, r *http.Request) {
	profiles, err := s.store.ListProfiles()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	upstreams, _ := s.store.ListUpstreams()
	counts, _ := s.store.RecipientCountsByProfile()
	out := make([]store.Profile, 0, len(profiles))
	for i := range profiles {
		out = append(out, s.enrichProfile(r, &profiles[i], upstreams, counts))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	p, err := s.store.GetProfile(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "订阅组不存在")
		return
	}
	out := s.enrichProfile(r, p, nil, nil)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	var in profileInput
	if !readJSON(w, r, &in) {
		return
	}
	p := s.validateProfileInput(w, &in, nil)
	if p == nil {
		return
	}
	id, err := s.store.CreateProfile(p)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			jsonError(w, http.StatusConflict, "slug 已存在")
			return
		}
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	created, _ := s.store.GetProfile(id)
	out := s.enrichProfile(r, created, nil, nil)
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	existing, err := s.store.GetProfile(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "订阅组不存在")
		return
	}
	var in profileInput
	if !readJSON(w, r, &in) {
		return
	}
	p := s.validateProfileInput(w, &in, existing)
	if p == nil {
		return
	}
	if err := s.store.UpdateProfile(p); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := s.store.GetProfile(id)
	out := s.enrichProfile(r, updated, nil, nil)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	n, _ := s.store.CountRecipientsForProfile(id)
	if n > 0 {
		jsonError(w, http.StatusConflict, "该订阅组下还有接收者，请先删除接收者")
		return
	}
	if err := s.store.DeleteProfile(id); err != nil {
		jsonError(w, http.StatusNotFound, "订阅组不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRotateProfileToken(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	if _, err := s.store.GetProfile(id); err != nil {
		jsonError(w, http.StatusNotFound, "订阅组不存在")
		return
	}
	token, err := s.store.RotateProfileToken(id)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "sub_url": s.subURL(r, token)})
}

type previewInput struct {
	Target    string `json:"target"`
	UserAgent string `json:"user_agent"`
}

func (s *Server) handlePreviewProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	p, err := s.store.GetProfile(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "订阅组不存在")
		return
	}
	var in previewInput
	_ = readOptionalJSON(r, &in)
	if in.Target != "" {
		in.Target = normalizeProfileTarget(in.Target)
		if !profileTargets[in.Target] {
			jsonError(w, http.StatusBadRequest, "不支持的预览格式")
			return
		}
	}
	if in.UserAgent == "" {
		in.UserAgent = "subhub-preview"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	result, err := s.svc.BuildProfile(ctx, p, in.Target, in.UserAgent)
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	nodes := result.Nodes
	total := len(nodes)
	if len(nodes) > 300 {
		nodes = nodes[:300]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"nodes":        nodes,
		"content":      string(result.Content),
		"content_type": result.ContentType,
		"extension":    result.Extension,
		"target":       result.Target,
		"filename":     result.Filename,
		"warnings":     result.Warnings,
		"upstreams":    result.Upstreams,
		"node_count":   total,
		"truncated":    total > len(nodes),
		"generated_at": time.Now().UTC(),
	})
}

func readOptionalJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	defer r.Body.Close()
	return jsonDecodeLimited(r, dst)
}

func normalizeProfileTarget(target string) string {
	t := strings.ToLower(strings.TrimSpace(target))
	switch t {
	case "", "auto":
		return "auto"
	case "clash", "clash-meta", "clashmeta", "stash", "yaml":
		return "clash"
	case "clash-provider", "clash_provider", "provider":
		return "clash-provider"
	case "singbox", "sing-box":
		return "singbox"
	case "surge", "surfboard":
		return "surge"
	case "base64", "v2ray", "v2rayn", "v2rayng", "general", "mixed":
		return "base64"
	case "uri", "list", "plain":
		return "uri"
	default:
		return t
	}
}
