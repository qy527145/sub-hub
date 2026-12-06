package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"subhub/internal/secretbox"
	"subhub/internal/store"
	"subhub/internal/subscription"
)

type Service struct {
	store    *store.Store
	registry *subscription.Registry
	box      *secretbox.Box

	locksMu sync.Mutex
	locks   map[int64]*sync.Mutex
}

func New(st *store.Store, box ...*secretbox.Box) *Service {
	var sb *secretbox.Box
	if len(box) > 0 {
		sb = box[0]
	}
	return &Service{
		store:    st,
		registry: subscription.NewRegistry(),
		box:      sb,
		locks:    map[int64]*sync.Mutex{},
	}
}

func (s *Service) Registry() *subscription.Registry { return s.registry }

func (s *Service) lockUpstream(id int64) func() {
	s.locksMu.Lock()
	m, ok := s.locks[id]
	if !ok {
		m = &sync.Mutex{}
		s.locks[id] = m
	}
	s.locksMu.Unlock()
	m.Lock()
	return m.Unlock
}

type RefreshResult struct {
	Upstream    *store.Upstream     `json:"upstream"`
	Nodes       []subscription.Node `json:"nodes"`
	Format      string              `json:"format"`
	Status      int                 `json:"status"`
	NotModified bool                `json:"not_modified"`
	Error       string              `json:"error,omitempty"`
}

func (s *Service) RefreshUpstream(ctx context.Context, id int64) (*RefreshResult, error) {
	unlock := s.lockUpstream(id)
	defer unlock()

	u, err := s.store.GetUpstream(id)
	if err != nil {
		return nil, err
	}
	res, err := s.refresh(ctx, u)
	if err != nil {
		fetchedAt := time.Now()
		status := 0
		if res != nil {
			status = res.Status
		}
		_ = s.store.SaveUpstreamError(id, err.Error(), status, fetchedAt)
		if res == nil {
			res = &RefreshResult{Upstream: u}
		}
		res.Error = err.Error()
		return res, err
	}
	updated, _ := s.store.GetUpstream(id)
	if updated != nil {
		res.Upstream = updated
	}
	return res, nil
}

func (s *Service) refresh(ctx context.Context, u *store.Upstream) (*RefreshResult, error) {
	if !u.Enabled {
		return nil, fmt.Errorf("upstream is disabled")
	}
	timeout := s.settingInt("upstream_timeout", 20)
	proxyURL := u.ProxyURL
	if proxyURL == "" {
		proxyURL = s.store.GetSetting("http_proxy", "")
	}
	ua := u.UserAgent
	if ua == "" {
		ua = s.store.GetSetting("default_user_agent", "subhub/0.1")
	}
	headers := map[string]string{}
	for k, v := range u.Headers {
		headers[k] = v
	}
	if _, ok := headers["User-Agent"]; !ok {
		headers["User-Agent"] = ua
	}

	adapterScript := ""
	if u.AdapterID != nil {
		a, err := s.store.GetAdapter(*u.AdapterID)
		if err != nil {
			return nil, fmt.Errorf("load adapter: %w", err)
		}
		if !a.Enabled {
			return nil, fmt.Errorf("adapter %q is disabled", a.Name)
		}
		adapterScript = a.Script
	}
	format := u.Format
	if adapterScript != "" && (format == "" || format == "auto" || format == "custom" || format == "js") {
		format = "custom"
	}
	if format == "custom" && adapterScript == "" {
		return nil, fmt.Errorf("format is custom but no adapter is selected")
	}

	if u.Source == "api" {
		apiRes, err := s.refreshAPIUpstream(ctx, u)
		if err != nil {
			return &RefreshResult{Upstream: u}, err
		}
		parserFormat := ResolveAPIParserFormat(format, apiRes.FormatHint)
		nodes, detected, err := s.registry.Parse(parserFormat, adapterScript, subscription.ParseInput{
			Body:        apiRes.Content,
			ContentType: "text/plain",
			URL:         u.APIConfig.ConfigURL,
			Headers:     u.Headers,
		})
		if err != nil {
			return &RefreshResult{Upstream: u, Status: apiRes.StatusCode}, fmt.Errorf("parse failed: %w", err)
		}
		nodesJSON, _ := jsonMarshal(nodes)
		fetchedAt := time.Now()
		if err := s.store.SaveUpstreamCache(u.ID, string(apiRes.RawBody), "application/json", "", "",
			string(nodesJSON), len(nodes), detected, apiRes.StatusCode, fetchedAt); err != nil {
			return nil, err
		}
		return &RefreshResult{
			Upstream: u, Nodes: nodes, Format: detected, Status: apiRes.StatusCode,
		}, nil
	}

	result := &RefreshResult{Upstream: u}
	var body []byte
	var contentType string
	var status int
	var etag, lastMod string
	fetchedAt := time.Now()

	if u.Source == "content" {
		body = []byte(u.Content)
		contentType = "text/plain"
		status = 200
	} else {
		client, err := subscription.NewHTTPClient(time.Duration(timeout)*time.Second, proxyURL, u.Insecure)
		if err != nil {
			return result, err
		}
		urls := append([]string{u.URL}, u.FallbackURLs...)
		var primaryResp *subscription.FetchResponse
		var fetchErrs []string
		for i, rawURL := range urls {
			rawURL = strings.TrimSpace(rawURL)
			if rawURL == "" {
				continue
			}
			useConditional := i == 0
			var condETag, condMod string
			if useConditional {
				condETag, condMod = u.CacheETag, u.CacheLastMod
			}
			resp, err := subscription.Fetch(client, rawURL, headers, condETag, condMod)
			if err != nil {
				fetchErrs = append(fetchErrs, fmt.Sprintf("%s: %v", rawURL, err))
				if resp != nil {
					status = resp.Status
				}
				continue
			}
			primaryResp = resp
			status = resp.Status
			if useConditional && resp.Status == 304 {
				_ = s.store.SaveUpstreamNotModified(u.ID, status, fetchedAt)
				result.NotModified = true
				result.Status = status
				return result, nil
			}
			body = resp.Body
			contentType = resp.ContentType
			if useConditional {
				etag, lastMod = resp.ETag, resp.LastMod
			}
			break
		}
		if primaryResp == nil || len(body) == 0 {
			if len(fetchErrs) == 0 {
				fetchErrs = append(fetchErrs, "no upstream URL configured")
			}
			return result, fmt.Errorf("fetch failed: %s", strings.Join(fetchErrs, " | "))
		}
	}

	nodes, detected, err := s.registry.Parse(format, adapterScript, subscription.ParseInput{
		Body:        body,
		ContentType: contentType,
		URL:         u.URL,
		Headers:     headers,
	})
	if err != nil {
		result.Status = status
		return result, fmt.Errorf("parse failed: %w", err)
	}
	nodesJSON, _ := jsonMarshal(nodes)
	if err := s.store.SaveUpstreamCache(u.ID, string(body), contentType, etag, lastMod,
		string(nodesJSON), len(nodes), detected, status, fetchedAt); err != nil {
		return result, err
	}
	result.Nodes = nodes
	result.Format = detected
	result.Status = status
	return result, nil
}

// TestUpstream fetches and parses without touching the database copy.
func (s *Service) TestUpstream(ctx context.Context, in TestInput) (*TestResult, error) {
	format := in.Format
	if format == "" {
		format = "auto"
	}
	adapterScript := in.AdapterScript
	if in.AdapterID != nil && *in.AdapterID > 0 {
		a, err := s.store.GetAdapter(*in.AdapterID)
		if err != nil {
			return nil, fmt.Errorf("load adapter: %w", err)
		}
		adapterScript = a.Script
	}
	if adapterScript != "" && (format == "auto" || format == "custom" || format == "js") {
		format = "custom"
	}
	if format == "custom" && adapterScript == "" {
		return nil, fmt.Errorf("custom format requires an adapter")
	}
	if in.Source == "api" {
		res, err := s.testAPIUpstream(ctx, in)
		if err != nil {
			return nil, err
		}
		parserFormat := ResolveAPIParserFormat(format, res.FormatHint)
		contentType := "text/plain"
		apiURL := ""
		if in.APIConfig != nil {
			apiURL = in.APIConfig.ConfigURL
		}
		nodes, detected, err := s.registry.Parse(parserFormat, adapterScript, subscription.ParseInput{
			Body: res.Content, ContentType: contentType, URL: apiURL,
		})
		if err != nil {
			return nil, err
		}
		return &TestResult{Nodes: nodes, Format: detected, Status: res.StatusCode, Bytes: len(res.Content)}, nil
	}
	timeout := s.settingInt("upstream_timeout", 20)
	proxyURL := in.ProxyURL
	if proxyURL == "" {
		proxyURL = s.store.GetSetting("http_proxy", "")
	}
	ua := in.UserAgent
	if ua == "" {
		ua = s.store.GetSetting("default_user_agent", "subhub/0.1")
	}
	headers := map[string]string{}
	for k, v := range in.Headers {
		headers[k] = v
	}
	if _, ok := headers["User-Agent"]; !ok {
		headers["User-Agent"] = ua
	}
	body := []byte(in.Content)
	contentType := "text/plain"
	status := 200
	if in.Source != "content" {
		urls := append([]string{in.URL}, in.FallbackURLs...)
		client, err := subscription.NewHTTPClient(time.Duration(timeout)*time.Second, proxyURL, in.Insecure)
		if err != nil {
			return nil, err
		}
		var errs []string
		var ok bool
		for _, rawURL := range urls {
			rawURL = strings.TrimSpace(rawURL)
			if rawURL == "" {
				continue
			}
			resp, err := subscription.Fetch(client, rawURL, headers, "", "")
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", rawURL, err))
				continue
			}
			body = resp.Body
			contentType = resp.ContentType
			status = resp.Status
			ok = true
			break
		}
		if !ok {
			if len(errs) == 0 {
				errs = append(errs, "no upstream URL configured")
			}
			return nil, fmt.Errorf("fetch failed: %s", strings.Join(errs, " | "))
		}
	}
	nodes, detected, err := s.registry.Parse(format, adapterScript, subscription.ParseInput{
		Body: body, ContentType: contentType, URL: in.URL, Headers: headers,
	})
	if err != nil {
		return nil, err
	}
	return &TestResult{Nodes: nodes, Format: detected, Status: status, Bytes: len(body)}, nil
}

type TestInput struct {
	Source         string                `json:"source"`
	URL            string                `json:"url"`
	FallbackURLs   []string              `json:"fallback_urls"`
	Content        string                `json:"content"`
	Format         string                `json:"format"`
	AdapterID      *int64                `json:"adapter_id"`
	AdapterScript  string                `json:"adapter_script"`
	UserAgent      string                `json:"user_agent"`
	Headers        map[string]string     `json:"headers"`
	ProxyURL       string                `json:"proxy_url"`
	Insecure       bool                  `json:"insecure"`
	APIConfig      *store.APIAuthConfig  `json:"api_config"`
	APICredentials *store.APICredentials `json:"api_credentials"`
	UpstreamID     int64                 `json:"upstream_id"`
}

type TestResult struct {
	Nodes  []subscription.Node `json:"nodes"`
	Format string              `json:"format"`
	Status int                 `json:"status"`
	Bytes  int                 `json:"bytes"`
}

type BuildResult struct {
	Nodes       []subscription.Node `json:"nodes"`
	Content     []byte              `json:"-"`
	ContentType string              `json:"content_type"`
	Extension   string              `json:"extension"`
	Target      string              `json:"target"`
	Filename    string              `json:"filename"`
	Warnings    []string            `json:"warnings"`
	Upstreams   int                 `json:"upstreams"`
	NodeCount   int                 `json:"node_count"`
}

func (s *Service) BuildProfile(ctx context.Context, p *store.Profile, requestedTarget, userAgent string) (*BuildResult, error) {
	all, err := s.store.ListUpstreams()
	if err != nil {
		return nil, err
	}
	var warnings []string
	var nodes []subscription.Node
	used := 0
	explicit := len(p.UpstreamIDs) > 0
	ordered := all
	if explicit {
		byID := make(map[int64]store.Upstream, len(all))
		for _, u := range all {
			byID[u.ID] = u
		}
		ordered = make([]store.Upstream, 0, len(p.UpstreamIDs))
		seen := map[int64]bool{}
		for _, id := range p.UpstreamIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			u, ok := byID[id]
			if !ok {
				warnings = append(warnings, fmt.Sprintf("订阅组引用的上游 #%d 已不存在", id))
				continue
			}
			ordered = append(ordered, u)
		}
	}
	for _, u := range ordered {
		if !u.Enabled {
			if explicit {
				warnings = append(warnings, fmt.Sprintf("上游 %q 已停用，已跳过", u.Name))
			}
			continue
		}
		used++
		if strings.TrimSpace(u.CacheNodes) == "" || u.CacheNodes == "[]" {
			warnings = append(warnings, fmt.Sprintf("上游 %q 还没有缓存节点，请先刷新", u.Name))
			continue
		}
		var cached []subscription.Node
		if err := jsonUnmarshal([]byte(u.CacheNodes), &cached); err != nil {
			warnings = append(warnings, fmt.Sprintf("上游 %q 的节点缓存损坏: %v", u.Name, err))
			continue
		}
		for i := range cached {
			cached[i].UpstreamID = u.ID
			cached[i].UpstreamName = u.Name
			// Mark provider-supplied display nodes before filters/prefixes run,
			// so a profile-level prefix cannot hide them from detection.
			if isInfoNodeName(cached[i].Name) {
				cached[i].Info = true
			}
			nodes = append(nodes, cached[i])
		}
		if u.LastError != "" {
			warnings = append(warnings, fmt.Sprintf("上游 %q 最近刷新失败，正在使用缓存: %s", u.Name, u.LastError))
		}
	}
	if len(nodes) == 0 {
		if len(warnings) == 0 {
			warnings = append(warnings, "没有可用的节点")
		}
		return nil, fmt.Errorf("no nodes available: %s", strings.Join(warnings, "; "))
	}

	filtered, err := subscription.ApplyFilters(nodes, subscription.FilterOptions{
		Include:      p.IncludeRegex,
		Exclude:      p.ExcludeRegex,
		IncludeTypes: p.IncludeTypes,
		ExcludeTypes: p.ExcludeTypes,
		Rename:       convertRenameRules(p.RenameRules),
		Prefix:       p.Prefix,
		Dedupe:       p.Dedupe,
	})
	if err != nil {
		return nil, err
	}
	if len(filtered) == 0 {
		return nil, fmt.Errorf("all nodes were filtered out")
	}
	filtered = addQuotaInfoNodes(filtered, ordered)
	target := subscription.ResolveTarget(p.Target, requestedTarget, userAgent)
	rendered, err := subscription.Render(filtered, p.Name, target)
	if err != nil {
		return nil, err
	}
	filename := sanitizeFilename(p.Name) + "." + rendered.Extension
	return &BuildResult{
		Nodes:       filtered,
		Content:     rendered.Content,
		ContentType: rendered.ContentType,
		Extension:   rendered.Extension,
		Target:      rendered.Target,
		Filename:    filename,
		Warnings:    warnings,
		Upstreams:   used,
		NodeCount:   len(filtered),
	}, nil
}

func convertRenameRules(rules []store.RenameRule) []subscription.RenameRule {
	out := make([]subscription.RenameRule, 0, len(rules))
	for _, r := range rules {
		out = append(out, subscription.RenameRule{Pattern: r.Pattern, Replacement: r.Replacement})
	}
	return out
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "subscription"
	}
	replacer := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "*", "-", "?", "-", "\"", "-", "<", "-", ">", "-", "|", "-")
	name = replacer.Replace(name)
	return strings.TrimSpace(name)
}

func (s *Service) settingInt(key string, fallback int) int {
	v := s.store.GetSetting(key, "")
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	return fallback
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// addQuotaInfoNodes normalizes display-only quota/expiry nodes and generates
// the ones an API-backed upstream does not ship itself: remaining traffic, days
// until the next reset, and plan expiry. Provider-supplied info nodes (KTM and
// friends) are marked Info so they stay out of auto-select groups, and every
// such node is prefixed with its upstream name to keep subscriptions distinct.
func addQuotaInfoNodes(nodes []subscription.Node, upstreams []store.Upstream) []subscription.Node {
	changed := false
	for i := range nodes {
		if prefixUpstreamInfoNode(&nodes[i]) {
			changed = true
		}
	}

	firstByUpstream := map[int64]subscription.Node{}
	present := map[int64]map[infoNodeKind]bool{}
	for _, n := range nodes {
		if n.Info {
			if kind := infoNodeKindOf(n.Name); kind != 0 {
				if present[n.UpstreamID] == nil {
					present[n.UpstreamID] = map[infoNodeKind]bool{}
				}
				present[n.UpstreamID][kind] = true
			}
			continue
		}
		if _, ok := firstByUpstream[n.UpstreamID]; !ok {
			firstByUpstream[n.UpstreamID] = n
		}
	}

	var generated []subscription.Node
	for _, u := range upstreams {
		if !u.APIConfig.QuotaInfoNode && u.APIConfig.Preset != "okyun" {
			continue
		}
		q := u.APIStatus.Quota
		template, ok := firstByUpstream[u.ID]
		if q == nil || !ok {
			continue
		}
		add := func(kind infoNodeKind, name string) {
			if present[u.ID][kind] {
				return
			}
			n := template
			n.Name = name
			n.Info = true
			generated = append(generated, n)
			if present[u.ID] == nil {
				present[u.ID] = map[infoNodeKind]bool{}
			}
			present[u.ID][kind] = true
		}
		if remaining, ok := quotaRemaining(q); ok {
			add(infoTraffic, u.Name+" · 剩余流量："+formatInfoBytes(remaining))
		}
		if q.ResetAt != nil {
			add(infoReset, fmt.Sprintf("%s · 距离下次重置剩余：%d天", u.Name, daysUntil(*q.ResetAt)))
		}
		if q.ExpiresAt != nil {
			add(infoExpiry, u.Name+" · 套餐到期："+q.ExpiresAt.UTC().Format("2006-01-02"))
		}
	}

	if len(generated) == 0 && !changed {
		return nodes
	}
	out := make([]subscription.Node, 0, len(generated)+len(nodes))
	out = append(out, generated...)
	for _, n := range nodes {
		if n.Info {
			out = append(out, n)
		}
	}
	for _, n := range nodes {
		if !n.Info {
			out = append(out, n)
		}
	}
	subscription.EnsureUniqueNames(out)
	return out
}

type infoNodeKind int

const (
	infoTraffic infoNodeKind = iota + 1
	infoReset
	infoExpiry
)

func infoNodeKindOf(name string) infoNodeKind {
	name = strings.TrimSpace(name)
	switch {
	case strings.HasPrefix(name, "剩余流量"):
		return infoTraffic
	case strings.HasPrefix(name, "距离下次重置"), strings.HasPrefix(name, "重置时间"), strings.HasPrefix(name, "流量重置"):
		return infoReset
	case strings.HasPrefix(name, "套餐到期"), strings.HasPrefix(name, "到期时间"):
		return infoExpiry
	}
	return 0
}

func isInfoNodeName(name string) bool { return infoNodeKindOf(name) != 0 }

func prefixUpstreamInfoNode(n *subscription.Node) bool {
	if !n.Info && !isInfoNodeName(n.Name) {
		return false
	}
	n.Info = true
	name := strings.TrimSpace(n.Name)
	if n.UpstreamName != "" && !strings.HasPrefix(name, n.UpstreamName+" · ") {
		n.Name = n.UpstreamName + " · " + name
	}
	return true
}

func daysUntil(t time.Time) int {
	d := time.Until(t)
	if d <= 0 {
		return 0
	}
	return int(math.Ceil(d.Hours() / 24))
}

func quotaRemaining(q *store.APIQuota) (int64, bool) {
	if q == nil {
		return 0, false
	}
	if q.RemainingKnown {
		if q.RemainingBytes < 0 {
			return 0, false
		}
		return q.RemainingBytes, true
	}
	if q.RemainingBytes > 0 {
		return q.RemainingBytes, true
	}
	if q.QuotaBytes > 0 && q.UsedBytes > 0 {
		remaining := q.QuotaBytes - q.UsedBytes
		if remaining < 0 {
			remaining = 0
		}
		return remaining, true
	}
	if q.QuotaBytes > 0 && q.RemainingBytes == 0 && q.UsedBytes == 0 {
		// Some panels only expose total when nothing has been used yet.
		return q.QuotaBytes, true
	}
	return 0, false
}

func formatInfoBytes(n int64) string {
	if n < 0 {
		return "不限"
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	value := float64(n) / 1024
	idx := 0
	for value >= 1024 && idx < len(units)-1 {
		value /= 1024
		idx++
	}
	switch {
	case value >= 100:
		return fmt.Sprintf("%.0f %s", value, units[idx])
	case value >= 10:
		return fmt.Sprintf("%.1f %s", value, units[idx])
	default:
		return fmt.Sprintf("%.2f %s", value, units[idx])
	}
}
