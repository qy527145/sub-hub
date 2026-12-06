package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"subhub/internal/store"
	"subhub/internal/subscription"
)

const okyunBase = "https://live.xn--fiqs8s96v5tnx40a.net/ur/ok"

// NormalizeAPIConfig fills in the OK client preset and safe defaults. The
// normalized config is stored and shown in the panel.
func NormalizeAPIConfig(cfg store.APIAuthConfig) store.APIAuthConfig {
	cfg.Preset = strings.ToLower(strings.TrimSpace(cfg.Preset))
	if cfg.Preset == "okyun" || cfg.Preset == "ok" {
		cfg.Preset = "okyun"
		if cfg.LoginURL == "" {
			cfg.LoginURL = okyunBase + "/auth/login"
		}
		if cfg.RefreshURL == "" {
			cfg.RefreshURL = okyunBase + "/auth/refresh"
		}
		if cfg.ConfigURL == "" {
			cfg.ConfigURL = okyunBase + "/configuration"
		}
		if cfg.MeURL == "" {
			cfg.MeURL = okyunBase + "/me"
		}
		if cfg.ClientID == "" {
			cfg.ClientID = "okyun-windows"
		}
		if cfg.DeviceName == "" {
			cfg.DeviceName = "Windows"
		}
		if len(cfg.LoginBody) == 0 {
			cfg.LoginBody = map[string]string{
				"email":       "{{email}}",
				"password":    "{{password}}",
				"client_id":   "{{client_id}}",
				"device_name": "{{device_name}}",
			}
		}
		if len(cfg.RefreshBody) == 0 {
			cfg.RefreshBody = map[string]string{"refresh_token": "{{refresh_token}}"}
		}
		cfg.Idempotency = true
		cfg.VerifyContent = true
		cfg.QuotaInfoNode = true
		cfg.LoginHeaders = ensureHeaders(cfg.LoginHeaders, false)
		cfg.RefreshHeaders = ensureHeaders(cfg.RefreshHeaders, false)
		cfg.ConfigHeaders = ensureHeaders(cfg.ConfigHeaders, true)
		cfg.MeHeaders = ensureHeaders(cfg.MeHeaders, false)
	}
	if cfg.AccessTokenPath == "" {
		cfg.AccessTokenPath = "data.access_token"
	}
	if cfg.RefreshTokenPath == "" {
		cfg.RefreshTokenPath = "data.refresh_token"
	}
	if cfg.ExpiresInPath == "" {
		cfg.ExpiresInPath = "data.expires_in"
	}
	if cfg.ExpiresAtPath == "" {
		cfg.ExpiresAtPath = "data.expires_at"
	}
	if cfg.RefreshExpiresAtPath == "" {
		cfg.RefreshExpiresAtPath = "data.refresh_expires_at"
	}
	if cfg.TokenTypePath == "" {
		cfg.TokenTypePath = "data.token_type"
	}
	if cfg.ContentPath == "" {
		cfg.ContentPath = "data.content"
	}
	if cfg.FormatPath == "" {
		cfg.FormatPath = "data.format"
	}
	if cfg.SHA256Path == "" {
		cfg.SHA256Path = "data.sha256"
	}
	if cfg.LoginHeaders == nil {
		cfg.LoginHeaders = map[string]string{}
	}
	if cfg.RefreshHeaders == nil {
		cfg.RefreshHeaders = map[string]string{}
	}
	if cfg.ConfigHeaders == nil {
		cfg.ConfigHeaders = map[string]string{}
	}
	if cfg.MeHeaders == nil {
		cfg.MeHeaders = map[string]string{}
	}
	return cfg
}

func ensureHeaders(in map[string]string, withApp bool) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		out[k] = v
	}
	if out["User-Agent"] == "" {
		out["User-Agent"] = "OK-Client"
	}
	if out["Accept"] == "" {
		out["Accept"] = "application/json"
	}
	if withApp && out["app"] == "" {
		out["app"] = "1.2.7"
	}
	return out
}

func ValidateAPIConfig(cfg store.APIAuthConfig) error {
	if cfg.LoginURL == "" && cfg.RefreshURL == "" {
		return errors.New("API 登录地址和刷新地址不能同时为空")
	}
	if cfg.ConfigURL == "" {
		return errors.New("API 节点配置地址不能为空")
	}
	for name, raw := range map[string]string{
		"login": cfg.LoginURL, "refresh": cfg.RefreshURL, "config": cfg.ConfigURL, "me": cfg.MeURL,
	} {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("API %s 地址无效", name)
		}
	}
	if cfg.LoginURL != "" && len(cfg.LoginBody) == 0 {
		return errors.New("API 登录请求体不能为空")
	}
	return nil
}

// PrepareAPIAuth merges write-only credentials into the encrypted blob and
// returns the non-secret status. Blank secret fields keep existing values.
func (s *Service) PrepareAPIAuth(existingEnc string, cfg store.APIAuthConfig, in store.APICredentials, prev store.APIStatus, creating bool) (string, store.APIStatus, bool, error) {
	existing, err := s.decodeAPISecrets(existingEnc)
	if err != nil {
		return "", prev, false, err
	}
	merged := mergeAPICredentials(existing, in)
	changed := merged.Email != existing.Email || merged.Password != existing.Password ||
		merged.RefreshToken != existing.RefreshToken
	if !creating && !changed {
		return existingEnc, prev, false, nil
	}
	if merged.Email == "" && merged.RefreshToken == "" {
		return "", prev, false, errors.New("请填写登录邮箱/密码，或提供 refresh token")
	}
	if merged.Email != "" && merged.Password == "" {
		return "", prev, false, errors.New("填写邮箱后还需要填写密码")
	}
	if changed {
		// New credentials must not accidentally reuse old tokens.
		merged.AccessToken = ""
		merged.AccessExpiresAt = 0
		if in.RefreshToken == "" && (in.Email != "" || in.Password != "") {
			merged.RefreshToken = ""
		}
		merged.RefreshExpiresAt = 0
		prev.TokenExpiresAt = nil
		prev.RefreshExpiresAt = nil
		prev.LastLoginAt = nil
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return "", prev, false, err
	}
	if s.box == nil {
		return "", prev, false, errors.New("服务端未配置密钥，无法保存凭据")
	}
	enc, err := s.box.Seal(raw)
	if err != nil {
		return "", prev, false, err
	}
	status := statusFromSecrets(merged, prev)
	return enc, status, changed, nil
}

func (s *Service) decodeAPISecrets(enc string) (store.APISecrets, error) {
	if strings.TrimSpace(enc) == "" {
		return store.APISecrets{}, nil
	}
	if s.box == nil {
		return store.APISecrets{}, errors.New("服务端未配置密钥，无法读取 API 凭据")
	}
	raw, err := s.box.Open(enc)
	if err != nil {
		return store.APISecrets{}, err
	}
	var sec store.APISecrets
	if err := json.Unmarshal(raw, &sec); err != nil {
		return store.APISecrets{}, err
	}
	return sec, nil
}

func mergeAPICredentials(base store.APISecrets, in store.APICredentials) store.APISecrets {
	if strings.TrimSpace(in.Email) != "" {
		base.Email = strings.TrimSpace(in.Email)
	}
	if in.Password != "" {
		base.Password = in.Password
	}
	if strings.TrimSpace(in.RefreshToken) != "" {
		base.RefreshToken = strings.TrimSpace(in.RefreshToken)
	}
	return base
}

func statusFromSecrets(sec store.APISecrets, prev store.APIStatus) store.APIStatus {
	prev.EmailMasked = maskEmail(sec.Email)
	prev.HasPassword = sec.Password != ""
	prev.HasRefreshToken = sec.RefreshToken != ""
	prev.TokenExpiresAt = unixTimePtr(sec.AccessExpiresAt)
	prev.RefreshExpiresAt = unixTimePtr(sec.RefreshExpiresAt)
	return prev
}

func maskEmail(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return ""
	}
	local, domain, ok := strings.Cut(email, "@")
	if !ok {
		return "***"
	}
	if len(local) <= 2 {
		local = local[:1] + "***"
	} else {
		local = local[:2] + "***"
	}
	return local + "@" + domain
}

func unixTimePtr(n int64) *time.Time {
	if n <= 0 {
		return nil
	}
	t := time.Unix(n, 0).UTC()
	return &t
}

type apiRunner struct {
	svc     *Service
	ctx     context.Context
	cfg     store.APIAuthConfig
	secrets store.APISecrets
	status  store.APIStatus
	client  *http.Client
	persist func(store.APISecrets, store.APIStatus) error
}

type apiContentResult struct {
	Content    []byte
	RawBody    []byte
	FormatHint string
	StatusCode int
	Status     store.APIStatus
	Warnings   []string
}

func (s *Service) refreshAPIUpstream(ctx context.Context, u *store.Upstream) (*apiContentResult, error) {
	if s.box == nil {
		return nil, errors.New("服务端未配置密钥，无法使用 API 登录上游")
	}
	cfg := NormalizeAPIConfig(u.APIConfig)
	if err := ValidateAPIConfig(cfg); err != nil {
		return nil, err
	}
	sec, err := s.decodeAPISecrets(u.APISecrets)
	if err != nil {
		return nil, err
	}
	client, err := s.apiHTTPClient(u)
	if err != nil {
		return nil, err
	}
	persist := func(sec store.APISecrets, status store.APIStatus) error {
		raw, _ := json.Marshal(sec)
		enc, err := s.box.Seal(raw)
		if err != nil {
			return err
		}
		return s.store.SaveUpstreamAuth(u.ID, enc, status)
	}
	runner := &apiRunner{
		svc: s, ctx: ctx, cfg: cfg, secrets: sec, status: u.APIStatus, client: client, persist: persist,
	}
	return runner.run()
}

func (s *Service) testAPIUpstream(ctx context.Context, in TestInput) (*apiContentResult, error) {
	var cfg store.APIAuthConfig
	var sec store.APISecrets
	var status store.APIStatus
	var proxyURL string
	var insecure bool
	timeout := time.Duration(s.settingInt("upstream_timeout", 20)) * time.Second

	if in.UpstreamID > 0 {
		u, err := s.store.GetUpstream(in.UpstreamID)
		if err != nil {
			return nil, err
		}
		cfg = u.APIConfig
		sec, err = s.decodeAPISecrets(u.APISecrets)
		if err != nil {
			return nil, err
		}
		status = u.APIStatus
		proxyURL = u.ProxyURL
		insecure = u.Insecure
	}
	if in.APIConfig != nil {
		cfg = *in.APIConfig
	}
	cfg = NormalizeAPIConfig(cfg)
	if err := ValidateAPIConfig(cfg); err != nil {
		return nil, err
	}
	dryRun := false
	if in.APICredentials != nil {
		sec = mergeAPICredentials(sec, *in.APICredentials)
		if in.APICredentials.Email != "" || in.APICredentials.Password != "" || in.APICredentials.RefreshToken != "" {
			sec.AccessToken = ""
			sec.AccessExpiresAt = 0
		}
		if (in.APICredentials.Email != "" || in.APICredentials.Password != "") && in.APICredentials.RefreshToken == "" {
			sec.RefreshToken = ""
			dryRun = true
		}
	}
	if in.UpstreamID == 0 {
		if sec.HasLogin() {
			// A dry-run login does not persist rotated tokens; prefer the
			// stable email/password path so the user's refresh token is not
			// consumed by a test.
			sec.RefreshToken = ""
		} else if sec.RefreshToken != "" {
			return nil, errors.New("测试未保存的 API 上游请填写邮箱和密码；单独使用 refresh token 可能被轮换而无法保存")
		}
	}
	if proxyURL == "" {
		proxyURL = s.store.GetSetting("http_proxy", "")
	}
	if in.ProxyURL != "" {
		proxyURL = in.ProxyURL
	}
	if in.Insecure {
		insecure = true
	}
	client, err := subscription.NewHTTPClient(timeout, proxyURL, insecure)
	if err != nil {
		return nil, err
	}
	runner := &apiRunner{svc: s, ctx: ctx, cfg: cfg, secrets: sec, status: status, client: client}
	if in.UpstreamID > 0 && s.box != nil && !dryRun {
		id := in.UpstreamID
		runner.persist = func(sec store.APISecrets, status store.APIStatus) error {
			raw, _ := json.Marshal(sec)
			enc, err := s.box.Seal(raw)
			if err != nil {
				return err
			}
			return s.store.SaveUpstreamAuth(id, enc, status)
		}
	}
	return runner.run()
}

func (s *Service) apiHTTPClient(u *store.Upstream) (*http.Client, error) {
	proxyURL := u.ProxyURL
	if proxyURL == "" {
		proxyURL = s.store.GetSetting("http_proxy", "")
	}
	timeout := time.Duration(s.settingInt("upstream_timeout", 20)) * time.Second
	return subscription.NewHTTPClient(timeout, proxyURL, u.Insecure)
}

func (r *apiRunner) run() (*apiContentResult, error) {
	if err := r.ensureToken(false); err != nil {
		return nil, err
	}
	status, raw, err := r.do(http.MethodGet, r.cfg.ConfigURL, r.cfg.ConfigHeaders, nil, true, false)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		if err := r.ensureToken(true); err != nil {
			return nil, err
		}
		status, raw, err = r.do(http.MethodGet, r.cfg.ConfigURL, r.cfg.ConfigHeaders, nil, true, false)
		if err != nil {
			return nil, err
		}
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("配置接口返回 HTTP %d: %s", status, bodySnippet(raw))
	}

	content, hint, err := extractAPIContent(r.cfg, raw)
	if err != nil {
		return nil, err
	}
	result := &apiContentResult{
		Content: content, RawBody: raw, FormatHint: hint, StatusCode: status,
	}
	if q := parseAPIQuota(raw); q != nil {
		q.CheckedAt = timePtr(time.Now())
		r.status.Quota = q
	}
	if r.cfg.MeURL != "" {
		if quota, err := r.fetchQuota(); err == nil && quota != nil {
			quota.CheckedAt = timePtr(time.Now())
			r.status.Quota = quota
		} else if err != nil {
			result.Warnings = append(result.Warnings, "用量接口: "+err.Error())
		}
	}
	r.status = statusFromSecrets(r.secrets, r.status)
	if err := r.saveState(); err != nil {
		return nil, err
	}
	result.Status = r.status
	return result, nil
}

func (r *apiRunner) ensureToken(force bool) error {
	now := time.Now().Unix()
	if !force && r.secrets.AccessToken != "" &&
		(r.secrets.AccessExpiresAt == 0 || r.secrets.AccessExpiresAt > now+30) {
		return nil
	}
	var refreshErr error
	if r.secrets.RefreshToken != "" && r.cfg.RefreshURL != "" {
		refreshErr = r.refresh()
		if refreshErr == nil {
			return nil
		}
	}
	if r.secrets.HasLogin() && r.cfg.LoginURL != "" {
		if err := r.login(); err == nil {
			return nil
		} else if refreshErr != nil {
			return fmt.Errorf("刷新失败: %v；重新登录失败: %w", refreshErr, err)
		} else {
			return fmt.Errorf("登录失败: %w", err)
		}
	}
	if refreshErr != nil {
		return fmt.Errorf("刷新 token 失败: %w", refreshErr)
	}
	return errors.New("访问令牌已失效，且无法刷新或重新登录")
}

func (r *apiRunner) login() error {
	if !r.secrets.HasLogin() {
		return errors.New("缺少登录邮箱或密码")
	}
	status, raw, err := r.do(http.MethodPost, r.cfg.LoginURL, r.cfg.LoginHeaders, r.cfg.LoginBody, false, r.cfg.Idempotency)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("HTTP %d: %s", status, bodySnippet(raw))
	}
	if err := r.applyTokenResponse(raw); err != nil {
		return err
	}
	now := time.Now().UTC()
	r.status.LastLoginAt = &now
	return r.saveState()
}

func (r *apiRunner) refresh() error {
	if r.secrets.RefreshToken == "" {
		return errors.New("没有 refresh token")
	}
	body := r.cfg.RefreshBody
	if len(body) == 0 {
		body = map[string]string{"refresh_token": "{{refresh_token}}"}
	}
	status, raw, err := r.do(http.MethodPost, r.cfg.RefreshURL, r.cfg.RefreshHeaders, body, false, r.cfg.Idempotency)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("HTTP %d: %s", status, bodySnippet(raw))
	}
	if err := r.applyTokenResponse(raw); err != nil {
		return err
	}
	return r.saveState()
}

func (r *apiRunner) applyTokenResponse(raw []byte) error {
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return fmt.Errorf("token 响应不是 JSON: %w", err)
	}
	access := firstJSONString(root, r.cfg.AccessTokenPath, "access_token", "token")
	if access == "" {
		return errors.New("token 响应里找不到 access_token")
	}
	refresh := firstJSONString(root, r.cfg.RefreshTokenPath, "refresh_token")
	now := time.Now()
	expiresAt := int64(0)
	if n, ok := jsonIntByPath(root, r.cfg.ExpiresInPath); ok && n > 0 {
		expiresAt = now.Add(time.Duration(n) * time.Second).Unix()
	} else if v, ok := findValue(root, "expires_in"); ok {
		if n := toInt64(v); n > 0 {
			expiresAt = now.Add(time.Duration(n) * time.Second).Unix()
		}
	} else if n, ok := jsonIntByPath(root, r.cfg.ExpiresAtPath); ok && n > 0 {
		expiresAt = n
	} else if t, ok := jsonTimeByPath(root, r.cfg.ExpiresAtPath); ok {
		expiresAt = t.Unix()
	} else if v, ok := findValue(root, "expires_at"); ok {
		if t, ok := toTime(v); ok {
			expiresAt = t.Unix()
		}
	}
	refreshExpiresAt := int64(0)
	if t, ok := jsonTimeByPath(root, r.cfg.RefreshExpiresAtPath); ok {
		refreshExpiresAt = t.Unix()
	} else if n, ok := jsonIntByPath(root, r.cfg.RefreshExpiresAtPath); ok && n > 0 {
		refreshExpiresAt = n
	} else if v, ok := findValue(root, "refresh_expires_at"); ok {
		if t, ok := toTime(v); ok {
			refreshExpiresAt = t.Unix()
		}
	}
	r.secrets.AccessToken = access
	if refresh != "" {
		r.secrets.RefreshToken = refresh
	}
	r.secrets.AccessExpiresAt = expiresAt
	if refreshExpiresAt > 0 {
		r.secrets.RefreshExpiresAt = refreshExpiresAt
	}
	r.secrets.UpdatedAt = now.UTC().Format(time.RFC3339)
	r.status = statusFromSecrets(r.secrets, r.status)
	return nil
}

func (r *apiRunner) fetchQuota() (*store.APIQuota, error) {
	if err := r.ensureToken(false); err != nil {
		return nil, err
	}
	status, raw, err := r.do(http.MethodGet, r.cfg.MeURL, r.cfg.MeHeaders, nil, true, false)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		if err := r.ensureToken(true); err != nil {
			return nil, err
		}
		status, raw, err = r.do(http.MethodGet, r.cfg.MeURL, r.cfg.MeHeaders, nil, true, false)
		if err != nil {
			return nil, err
		}
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", status, bodySnippet(raw))
	}
	return parseAPIQuota(raw), nil
}

func (r *apiRunner) do(method, rawURL string, headers map[string]string, body map[string]string, auth bool, idempotency bool) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		rendered := make(map[string]string, len(body))
		for k, v := range body {
			rendered[k] = r.render(v)
		}
		encoded, err := json.Marshal(rendered)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(r.ctx, method, rawURL, reader)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range headers {
		if strings.TrimSpace(k) == "" {
			continue
		}
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "SubHub/0.1")
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+r.secrets.AccessToken)
	}
	if idempotency {
		req.Header.Set("Idempotency-Key", newUUID())
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

func (r *apiRunner) render(template string) string {
	replacements := map[string]string{
		"{{email}}":         r.secrets.Email,
		"{{password}}":      r.secrets.Password,
		"{{refresh_token}}": r.secrets.RefreshToken,
		"{{access_token}}":  r.secrets.AccessToken,
		"{{client_id}}":     r.cfg.ClientID,
		"{{device_name}}":   r.cfg.DeviceName,
	}
	out := template
	for k, v := range replacements {
		out = strings.ReplaceAll(out, k, v)
	}
	return out
}

func (r *apiRunner) saveState() error {
	r.status = statusFromSecrets(r.secrets, r.status)
	if r.persist == nil {
		return nil
	}
	return r.persist(r.secrets, r.status)
}

func extractAPIContent(cfg store.APIAuthConfig, raw []byte) ([]byte, string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		var root any
		if err := json.Unmarshal(trimmed, &root); err != nil {
			return nil, "", fmt.Errorf("配置接口返回的 JSON 无效: %w", err)
		}
		content, ok := jsonStringByPath(root, cfg.ContentPath)
		if !ok || content == "" {
			return nil, "", fmt.Errorf("配置响应里找不到 %s", cfg.ContentPath)
		}
		if cfg.VerifyContent {
			if expected, ok := jsonStringByPath(root, cfg.SHA256Path); ok && expected != "" {
				sum := sha256.Sum256([]byte(content))
				if !strings.EqualFold(hex.EncodeToString(sum[:]), expected) {
					return nil, "", errors.New("节点配置 sha256 校验失败")
				}
			}
		}
		hint, _ := jsonStringByPath(root, cfg.FormatPath)
		return []byte(content), hint, nil
	}
	return raw, "", nil
}

// ResolveAPIParserFormat maps an API envelope format hint (e.g. "mihomo") to a
// built-in parser name while respecting an explicit upstream format/custom JS.
func ResolveAPIParserFormat(configured, hint string) string {
	configured = strings.ToLower(strings.TrimSpace(configured))
	if configured != "" && configured != "auto" {
		return configured
	}
	switch strings.ToLower(strings.TrimSpace(hint)) {
	case "mihomo", "clash", "clash-meta", "clashmeta", "stash", "yaml":
		return "clash"
	case "singbox", "sing-box":
		return "singbox"
	case "v2ray", "v2rayn", "v2rayng":
		return "v2ray"
	case "base64", "mixed":
		return "base64"
	case "uri", "list":
		return "uri"
	case "surge":
		return "surge"
	}
	return configured
}

func parseAPIQuota(raw []byte) *store.APIQuota {
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil
	}
	q := &store.APIQuota{}
	q.Plan = findString(root, "plan_name", "plan", "subscription_plan")
	q.QuotaBytes = findInt(root, "quota_bytes", "total_bytes", "traffic_total", "total", "traffic_quota", "quota")
	q.UsedBytes = findInt(root, "used_bytes", "traffic_used", "used", "used_traffic")
	q.RemainingBytes = findInt(root, "remaining_bytes", "remaining", "remaining_traffic", "left_bytes", "remaining_quota")
	for _, key := range []string{"remaining_bytes", "remaining", "remaining_traffic", "left_bytes", "remaining_quota"} {
		if _, ok := findValue(root, key); ok {
			q.RemainingKnown = true
			break
		}
	}
	if t, ok := findTime(root, "expires_at", "expired_at", "expiry", "expire_at", "expiration"); ok {
		q.ExpiresAt = &t
	}
	if t, ok := findTime(root, "reset_at", "next_reset_at", "traffic_reset_at", "reset_time", "next_reset_time"); ok {
		q.ResetAt = &t
	}
	if q.Plan == "" && q.QuotaBytes == 0 && q.UsedBytes == 0 && q.RemainingBytes == 0 && q.ExpiresAt == nil && q.ResetAt == nil {
		return nil
	}
	return q
}

func jsonStringByPath(root any, path string) (string, bool) {
	v, ok := jsonPath(root, path)
	if !ok {
		return "", false
	}
	switch t := v.(type) {
	case string:
		return t, true
	case json.Number:
		return t.String(), true
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64), true
	}
	return "", false
}

func firstJSONString(root any, path string, fallbackKeys ...string) string {
	if v, ok := jsonStringByPath(root, path); ok && v != "" {
		return v
	}
	for _, key := range fallbackKeys {
		if v, ok := findValue(root, key); ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}

func jsonIntByPath(root any, path string) (int64, bool) {
	v, ok := jsonPath(root, path)
	if !ok {
		return 0, false
	}
	switch t := v.(type) {
	case float64:
		return int64(t), true
	case json.Number:
		n, err := t.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(t, 10, 64)
		return n, err == nil
	}
	return 0, false
}

func jsonTimeByPath(root any, path string) (time.Time, bool) {
	v, ok := jsonPath(root, path)
	if !ok {
		return time.Time{}, false
	}
	return toTime(v)
}

func jsonPath(root any, path string) (any, bool) {
	if path == "" {
		return root, true
	}
	cur := root
	for _, part := range strings.Split(path, ".") {
		if part == "" {
			continue
		}
		name := part
		index := -1
		if i := strings.Index(part, "["); i >= 0 && strings.HasSuffix(part, "]") {
			name = part[:i]
			n, err := strconv.Atoi(strings.TrimSuffix(part[i+1:], "]"))
			if err != nil {
				return nil, false
			}
			index = n
		}
		if name != "" {
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			cur, ok = m[name]
			if !ok {
				return nil, false
			}
		}
		if index >= 0 {
			arr, ok := cur.([]any)
			if !ok || index < 0 || index >= len(arr) {
				return nil, false
			}
			cur = arr[index]
		}
	}
	return cur, true
}

func findValue(root any, key string) (any, bool) {
	switch v := root.(type) {
	case map[string]any:
		if val, ok := v[key]; ok {
			return val, true
		}
		for _, child := range v {
			if val, ok := findValue(child, key); ok {
				return val, true
			}
		}
	case []any:
		for _, child := range v {
			if val, ok := findValue(child, key); ok {
				return val, true
			}
		}
	}
	return nil, false
}

func findString(root any, keys ...string) string {
	for _, key := range keys {
		if v, ok := findValue(root, key); ok {
			switch t := v.(type) {
			case string:
				if t != "" {
					return t
				}
			case map[string]any:
				if name, ok := t["name"].(string); ok {
					return name
				}
			}
		}
	}
	return ""
}

func findInt(root any, keys ...string) int64 {
	for _, key := range keys {
		if v, ok := findValue(root, key); ok {
			switch t := v.(type) {
			case float64:
				return int64(t)
			case json.Number:
				if n, err := t.Int64(); err == nil {
					return n
				}
			case string:
				if n, err := strconv.ParseInt(t, 10, 64); err == nil {
					return n
				}
			}
		}
	}
	return 0
}

func findTime(root any, keys ...string) (time.Time, bool) {
	for _, key := range keys {
		if v, ok := findValue(root, key); ok {
			if t, ok := toTime(v); ok {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

func toTime(v any) (time.Time, bool) {
	switch t := v.(type) {
	case string:
		for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
			if parsed, err := time.Parse(layout, t); err == nil {
				return parsed.UTC(), true
			}
		}
	case float64:
		n := int64(t)
		if n > 1e12 {
			n /= 1000
		}
		return time.Unix(n, 0).UTC(), true
	case json.Number:
		n, err := t.Int64()
		if err == nil {
			if n > 1e12 {
				n /= 1000
			}
			return time.Unix(n, 0).UTC(), true
		}
	}
	return time.Time{}, false
}

func timePtr(t time.Time) *time.Time {
	t = t.UTC()
	return &t
}

func bodySnippet(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func toInt64(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case json.Number:
		n, _ := t.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	}
	return 0
}
