package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"subhub/internal/store"
	"subhub/internal/subscription"
)

func (s *Server) handleSub(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if token == "" {
		s.subHelpResponse(w, r, http.StatusBadRequest, "缺少订阅 token")
		return
	}
	if !validTokenFormat(token) {
		s.subHelpResponse(w, r, http.StatusForbidden, "订阅 token 格式无效")
		return
	}

	requestedTarget := strings.TrimSpace(r.URL.Query().Get("target"))
	if requestedTarget == "" {
		requestedTarget = strings.TrimSpace(r.URL.Query().Get("format"))
	}
	if requestedTarget == "" {
		requestedTarget = targetFromName(r.PathValue("name"))
	}
	ua := r.Header.Get("User-Agent")
	if flag := r.URL.Query().Get("flag"); flag != "" {
		ua = flag
	}

	profile, err := s.store.GetProfileByToken(token)
	if err == nil {
		s.serveProfileSub(w, r, profile, nil, requestedTarget, ua, token)
		return
	}
	rec, err := s.store.GetRecipientByToken(token)
	if err != nil {
		s.logAccess(nil, &store.Profile{}, r, "", http.StatusForbidden, 0)
		s.subHelpResponse(w, r, http.StatusForbidden, "订阅 token 无效")
		return
	}
	profile, err = s.store.GetProfile(rec.ProfileID)
	if err != nil {
		s.subHelpResponse(w, r, http.StatusNotFound, "订阅组不存在")
		return
	}
	rec = s.normalizeRecipient(rec)
	s.serveProfileSub(w, r, profile, rec, requestedTarget, ua, token)
}

func (s *Server) serveProfileSub(w http.ResponseWriter, r *http.Request, profile *store.Profile, rec *store.Recipient, requestedTarget, ua, token string) {
	now := time.Now()
	reason := ""
	status := http.StatusOK
	if !profile.Enabled {
		reason = "订阅组已停用"
		status = http.StatusForbidden
	}
	if rec != nil {
		switch {
		case !rec.Enabled:
			reason = "接收者已被停用"
			status = http.StatusForbidden
		case rec.Expired(now):
			reason = "订阅已到期"
			status = http.StatusForbidden
		case rec.QuotaExceeded():
			reason = "流量额度已用完"
			status = http.StatusForbidden
		}
	}
	s.setSubscriptionHeaders(w, r, profile, rec)
	if status != http.StatusOK {
		s.logAccess(rec, profile, r, "blocked", status, 0)
		if wantsInfoPage(r) {
			s.renderSubStatus(w, r, profile, rec, status, reason, 0, "")
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		fmt.Fprintln(w, reason)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	// The browser page gets the concise preview note; a client update in
	// between pulls everything it depends on fresh before rendering.
	fetchNote := s.refreshUpstreamsForBuild(ctx, profile)
	if page := wantsInfoPage(r); page && fetchNote != "" {
		fetchNote = "页面预览已改用最近一次缓存的节点。 " + fetchNote
	}
	target := subscription.ResolveTarget(profile.Target, requestedTarget, ua)
	result, err := s.svc.BuildProfile(ctx, profile, target, ua)
	if err != nil {
		s.logAccess(rec, profile, r, target, http.StatusBadGateway, 0)
		if wantsInfoPage(r) {
			s.renderSubStatus(w, r, profile, rec, http.StatusBadGateway, "订阅生成失败: "+err.Error(), 0, fetchNote)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusBadGateway)
		fmt.Fprintln(w, "subscription generation failed:", err)
		return
	}

	if wantsInfoPage(r) {
		if rec != nil {
			_ = s.store.RecordAccess(rec.ID, clientIP(r), 0)
		} else {
			s.store.RecordOwnerAccess(profile.ID)
		}
		s.logAccess(rec, profile, r, result.Target, http.StatusOK, 0)
		s.renderSubStatus(w, r, profile, rec, http.StatusOK, "", result.NodeCount, fetchNote)
		return
	}

	delivered := int64(len(result.Content))
	if r.Method == http.MethodHead {
		delivered = 0
	}
	s.logAccess(rec, profile, r, result.Target, http.StatusOK, delivered)
	if rec != nil {
		_ = s.store.RecordAccess(rec.ID, clientIP(r), delivered)
	} else {
		s.store.RecordOwnerAccess(profile.ID)
	}
	w.Header().Set("Content-Type", result.ContentType)
	w.Header().Set("Content-Disposition", contentDisposition(result.Filename))
	w.Header().Set("Profile-Update-Interval", s.store.GetSetting("sub_update_interval", "24"))
	w.Header().Set("X-SubHub-Format", result.Target)
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(result.Content)
}

// refreshUpstreamsForBuild repulls every upstream the client-facing subscription
// depends on before rendering, so a manual "update subscription" in the client
// always sees the provider's latest nodes. Failures fall back to the cached
// copy and are surfaced on the info page rather than blocking delivery.
func (s *Server) refreshUpstreamsForBuild(ctx context.Context, profile *store.Profile) string {
	if s.svc == nil || s.store.GetSetting("refresh_on_subscribe", "1") != "1" {
		return ""
	}
	errs := s.svc.RefreshUpstreamsForProfile(ctx, profile)
	if len(errs) == 0 {
		return ""
	}
	names := map[int64]string{}
	if ups, err := s.store.ListUpstreams(); err == nil {
		for _, u := range ups {
			names[u.ID] = u.Name
		}
	}
	ids := make([]int64, 0, len(errs))
	for id := range errs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var parts []string
	for _, id := range ids {
		name := names[id]
		if name == "" {
			name = fmt.Sprintf("#%d", id)
		}
		parts = append(parts, name+": "+errs[id])
	}
	return "上游拉取失败，已使用缓存节点 — " + strings.Join(parts, "；")
}

func (s *Server) setSubscriptionHeaders(w http.ResponseWriter, r *http.Request, profile *store.Profile, rec *store.Recipient) {
	w.Header().Set("Profile-Web-Page-Url", s.subURL(r, tokenFor(profile, rec))+"?view=info")
	if profile != nil {
		if title := profileTitle(profile.Name); title != "" {
			w.Header().Set("Profile-Title", title)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	if rec != nil {
		total := rec.QuotaBytes
		if total < 0 {
			total = 0
		}
		info := fmt.Sprintf("upload=0; download=%d; total=%d", rec.UsedBytes, total)
		if rec.ExpiresAt != nil {
			info += fmt.Sprintf("; expire=%d", rec.ExpiresAt.Unix())
		}
		w.Header().Set("Subscription-Userinfo", info)
	}
}

// profileTitle renders the subscription name for clients. Non-ASCII names use
// the conventional "base64:" prefix so Chinese names survive header encoding.
func profileTitle(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	for _, r := range name {
		if r > 127 {
			return "base64:" + base64.StdEncoding.EncodeToString([]byte(name))
		}
	}
	return name
}

func tokenFor(profile *store.Profile, rec *store.Recipient) string {
	if rec != nil {
		return rec.Token
	}
	if profile != nil {
		return profile.Token
	}
	return ""
}

func contentDisposition(filename string) string {
	if filename == "" {
		filename = "subscription.txt"
	}
	ascii := strings.Map(func(r rune) rune {
		if r < 32 || r > 126 || r == '"' || r == '\\' {
			return '-'
		}
		return r
	}, filename)
	if ascii == "" {
		ascii = "subscription.txt"
	}
	return fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", ascii, url.PathEscape(filename))
}

func targetFromName(name string) string {
	if name == "" {
		return ""
	}
	parts := strings.Split(strings.ToLower(name), "/")
	last := parts[len(parts)-1]
	switch {
	case strings.HasSuffix(last, ".yaml"), strings.HasSuffix(last, ".yml"):
		return "clash"
	case strings.HasSuffix(last, ".json"):
		return "singbox"
	case strings.HasSuffix(last, ".conf"):
		return "surge"
	case strings.HasSuffix(last, ".txt"):
		return "base64"
	case last == "clash", last == "clash-meta":
		return "clash"
	case last == "singbox", last == "sing-box":
		return "singbox"
	case last == "base64", last == "v2ray":
		return "base64"
	case last == "surge":
		return "surge"
	case last == "provider", last == "clash-provider":
		return "clash-provider"
	default:
		return ""
	}
}

func wantsInfoPage(r *http.Request) bool {
	if r.URL.Query().Get("view") == "info" {
		return true
	}
	if r.URL.Query().Get("target") != "" || r.URL.Query().Get("format") != "" {
		return false
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	ua := strings.ToLower(r.Header.Get("User-Agent"))
	if !strings.Contains(accept, "text/html") || !strings.Contains(ua, "mozilla") {
		return false
	}
	// A browser that happens to look like a proxy client still gets the page
	// unless it asked for a concrete target.
	for _, client := range []string{"clash", "sing-box", "singbox", "surge", "stash", "v2ray"} {
		if strings.Contains(ua, client) {
			return false
		}
	}
	return true
}

func (s *Server) logAccess(rec *store.Recipient, profile *store.Profile, r *http.Request, format string, status int, bytes int64) {
	logEntry := &store.AccessLog{
		ProfileID:   0,
		ProfileName: "",
		IP:          clientIP(r),
		UserAgent:   r.Header.Get("User-Agent"),
		Format:      format,
		Status:      status,
		Bytes:       bytes,
	}
	if rec != nil {
		id := rec.ID
		logEntry.RecipientID = &id
		logEntry.RecipientName = rec.Name
	}
	if profile != nil {
		logEntry.ProfileID = profile.ID
		logEntry.ProfileName = profile.Name
	}
	_ = s.store.AddAccessLog(logEntry)
}

func (s *Server) renderSubStatus(w http.ResponseWriter, r *http.Request, profile *store.Profile, rec *store.Recipient, status int, reason string, nodeCount int, fetchNote string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	siteName := s.store.GetSetting("site_name", "SubHub")
	title := html.EscapeString(siteName) + " · 订阅"
	if profile != nil {
		title = html.EscapeString(profile.Name) + " · " + title
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>` + title + `</title>
<style>
:root{color-scheme:dark}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:grid;place-items:center;background:radial-gradient(1200px 700px at 20% -10%,#1e3a8a55,transparent),radial-gradient(900px 600px at 100% 100%,#0e749055,transparent),#070b16;color:#e5e7eb;font-family:ui-sans-serif,system-ui,-apple-system,"Segoe UI",sans-serif;padding:24px}
.card{width:100%;max-width:720px;background:#0c1426e6;border:1px solid #ffffff14;border-radius:22px;padding:32px;box-shadow:0 30px 80px #0008}
.brand{display:flex;align-items:center;gap:10px;color:#93c5fd;font-weight:600;letter-spacing:.4px;font-size:14px}
.logo{width:30px;height:30px;border-radius:9px;background:linear-gradient(135deg,#38bdf8,#6366f1);display:grid;place-items:center;color:#06121f;font-weight:800}
h1{font-size:26px;margin:18px 0 6px}
.muted{color:#94a3b8;font-size:14px;line-height:1.7}
.badge{display:inline-flex;align-items:center;gap:6px;padding:6px 12px;border-radius:999px;font-size:12px;font-weight:600;margin-top:14px}
.ok{background:#22c55e1a;color:#86efac;border:1px solid #22c55e33}
.bad{background:#ef44441a;color:#fca5a5;border:1px solid #ef444433}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:12px;margin:24px 0 8px}
.stat{background:#ffffff08;border:1px solid #ffffff0d;border-radius:14px;padding:14px}
.stat .k{font-size:12px;color:#94a3b8}
.stat .v{font-size:18px;font-weight:650;margin-top:6px;word-break:break-all}
.bar{height:8px;border-radius:99px;background:#ffffff10;overflow:hidden;margin-top:12px}
.bar i{display:block;height:100%;background:linear-gradient(90deg,#38bdf8,#818cf8);border-radius:99px}
.links{display:flex;flex-wrap:wrap;gap:8px;margin-top:20px}
.links a{color:#c7d2fe;text-decoration:none;background:#6366f11a;border:1px solid #6366f133;padding:8px 12px;border-radius:10px;font-size:13px}
.links a:hover{background:#6366f133}
.qr{margin-top:24px;display:grid;justify-items:center;gap:12px}
.qr-frame{background:#fff;padding:12px;border-radius:16px;line-height:0;box-shadow:0 16px 40px #0006}
.qr-frame img{width:220px;height:220px;display:block}
.qr-hint{text-align:center;color:#94a3b8;font-size:13px;line-height:1.6;margin:0;max-width:420px}
.import{width:100%;margin-top:6px}
.import .k{font-size:12px;color:#94a3b8;margin-bottom:8px;text-align:center}
.import-grid{display:grid;grid-template-columns:repeat(3,1fr);gap:8px}
.import-grid a{text-align:center;color:#e0e7ff;text-decoration:none;background:#ffffff0a;border:1px solid #ffffff1a;padding:10px 8px;border-radius:11px;font-size:13px;font-weight:600}
.import-grid a:hover{background:#6366f133;border-color:#6366f166}
@media(max-width:520px){.import-grid{grid-template-columns:repeat(2,1fr)}}
.hint{margin:16px 0 0;padding:10px 12px;border-radius:10px;background:#f59e0b14;border:1px solid #f59e0b33;color:#fcd34d;font-size:12px;line-height:1.6;text-align:center}
.note{margin-top:22px;padding-top:18px;border-top:1px solid #ffffff0d;font-size:12px;color:#64748b;line-height:1.7}
code{background:#ffffff10;padding:2px 6px;border-radius:6px;color:#bae6fd}
</style></head><body><div class="card">`)
	b.WriteString(`<div class="brand"><span class="logo">S</span>` + html.EscapeString(siteName) + `</div>`)
	if reason != "" {
		b.WriteString(`<span class="badge bad">` + html.EscapeString(reason) + `</span>`)
	} else {
		b.WriteString(`<span class="badge ok">订阅可用</span>`)
	}
	if profile != nil {
		b.WriteString(`<h1>` + html.EscapeString(profile.Name) + `</h1>`)
	} else {
		b.WriteString(`<h1>订阅信息</h1>`)
	}
	b.WriteString(`<div class="muted">此链接是给代理客户端使用的订阅地址，不是网页。请复制下面的格式链接到 Clash / sing-box / v2rayN / Shadowrocket 等客户端。</div>`)
	if rec != nil {
		b.WriteString(`<div class="grid">`)
		b.WriteString(`<div class="stat"><div class="k">已用流量</div><div class="v">` + humanBytes(rec.UsedBytes) + `</div></div>`)
		if rec.QuotaBytes > 0 {
			b.WriteString(`<div class="stat"><div class="k">流量额度</div><div class="v">` + humanBytes(rec.QuotaBytes) + `</div></div>`)
		} else {
			b.WriteString(`<div class="stat"><div class="k">流量额度</div><div class="v">不限</div></div>`)
		}
		expire := "长期有效"
		if rec.ExpiresAt != nil {
			expire = rec.ExpiresAt.Local().Format("2006-01-02 15:04")
		}
		b.WriteString(`<div class="stat"><div class="k">到期时间</div><div class="v">` + html.EscapeString(expire) + `</div></div>`)
		b.WriteString(`<div class="stat"><div class="k">节点数量</div><div class="v">` + strconv.Itoa(nodeCount) + `</div></div>`)
		b.WriteString(`</div>`)
		if rec.QuotaBytes > 0 {
			percent := float64(rec.UsedBytes) / float64(rec.QuotaBytes) * 100
			if percent > 100 {
				percent = 100
			}
			b.WriteString(fmt.Sprintf(`<div class="bar"><i style="width:%.1f%%"></i></div>`, percent))
		}
	} else if profile != nil {
		b.WriteString(`<div class="grid"><div class="stat"><div class="k">节点数量</div><div class="v">` + strconv.Itoa(nodeCount) + `</div></div>
<div class="stat"><div class="k">使用方式</div><div class="v">管理端个人订阅</div></div></div>`)
	}
	if reason == "" {
		s.renderSubQRBlock(&b, r, profile, rec)
		b.WriteString(`<div class="links">`)
		for _, l := range []struct{ label, target string }{
			{"Clash / Clash Meta", "clash"},
			{"sing-box", "singbox"},
			{"v2rayN / 通用 Base64", "base64"},
			{"Surge", "surge"},
			{"Clash Provider", "clash-provider"},
		} {
			b.WriteString(`<a href="?target=` + url.QueryEscape(l.target) + `">` + html.EscapeString(l.label) + `</a>`)
		}
		b.WriteString(`</div>`)
	}
	if fetchNote != "" {
		b.WriteString(`<p class="hint">` + html.EscapeString(fetchNote) + `</p>`)
	}
	b.WriteString(`<div class="note">订阅内容与密钥请勿公开分享。流量与到期信息由提供服务的一方通过上报接口计量。</div>`)
	b.WriteString(`</div></body></html>`)
	_, _ = io.WriteString(w, b.String())
}

// renderSubQRBlock draws the QR preview and per-client quick-import buttons on
// the browser info page. The QR image is served by handleSubQR from the same
// subscription URL the buttons encode.
func (s *Server) renderSubQRBlock(b *strings.Builder, r *http.Request, profile *store.Profile, rec *store.Recipient) {
	link := s.subURL(r, tokenFor(profile, rec))
	qrSrc := s.qrURL(r, tokenFor(profile, rec))
	remark := "SubHub 订阅"
	if profile != nil && strings.TrimSpace(profile.Name) != "" {
		remark = profile.Name
	}
	b.WriteString(`<div class="qr"><div class="qr-frame"><img src="` + html.EscapeString(qrSrc) +
		`" alt="订阅二维码" width="220" height="220"></div>` +
		`<p class="qr-hint">用 Clash Verge / sing-box / v2rayN / Shadowrocket 等客户端扫描二维码即可添加订阅。</p>`)
	b.WriteString(`<div class="import"><div class="k">手机快捷导入</div><div class="import-grid">`)
	for _, item := range clientImportSchemes(link, remark) {
		b.WriteString(`<a href="` + html.EscapeString(item.Href) + `" title="` + html.EscapeString(item.Hint) + `">` +
			html.EscapeString(item.Label) + `</a>`)
	}
	b.WriteString(`</div></div></div>`)
}

func (s *Server) subHelpResponse(w http.ResponseWriter, r *http.Request, status int, message string) {
	if wantsInfoPage(r) || strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html") {
		s.renderSubHelp(w, r, status, message)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintln(w, message)
}

func (s *Server) renderSubHelp(w http.ResponseWriter, r *http.Request, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	siteName := html.EscapeString(s.store.GetSetting("site_name", "SubHub"))
	fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title>
<style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#070b16;color:#e5e7eb;font-family:system-ui,sans-serif;padding:24px}.card{max-width:560px;background:#0c1426;border:1px solid #ffffff14;border-radius:20px;padding:32px}h1{font-size:22px}.muted{color:#94a3b8;line-height:1.7;font-size:14px}code{background:#ffffff10;padding:2px 6px;border-radius:6px}</style></head>
<body><div class="card"><h1>%s</h1><p class="muted">%s</p><p class="muted">客户端订阅地址格式为 <code>/sub/&lt;token&gt;</code>。如果你是从服务商拿到链接，请检查链接是否被截断。</p></div></body></html>`,
		siteName, siteName, html.EscapeString(message))
}

func humanBytes(n int64) string {
	if n < 0 {
		return "不限"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

type trafficReportInput struct {
	Key       string `json:"key"`
	ReportKey string `json:"report_key"`
	Upload    *int64 `json:"upload"`
	Download  *int64 `json:"download"`
	U         *int64 `json:"u"`
	D         *int64 `json:"d"`
	Source    string `json:"source"`
}

func (s *Server) handleTrafficReport(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("X-Report-Key"))
	if key == "" {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			key = strings.TrimSpace(auth[7:])
		}
	}
	if key == "" {
		key = strings.TrimSpace(r.URL.Query().Get("key"))
	}
	var in trafficReportInput
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(contentType, "application/json") {
		body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err != nil {
			jsonError(w, http.StatusBadRequest, "读取请求失败")
			return
		}
		if len(body) > 0 {
			if err := json.Unmarshal(body, &in); err != nil {
				jsonError(w, http.StatusBadRequest, "JSON 无效")
				return
			}
		}
	} else {
		_ = r.ParseForm()
		if v := r.Form.Get("upload"); v != "" {
			n, _ := strconv.ParseInt(v, 10, 64)
			in.Upload = &n
		}
		if v := r.Form.Get("download"); v != "" {
			n, _ := strconv.ParseInt(v, 10, 64)
			in.Download = &n
		}
		in.Source = r.Form.Get("source")
		if in.ReportKey == "" {
			in.ReportKey = r.Form.Get("report_key")
		}
	}
	if key == "" {
		key = firstNonEmpty(in.Key, in.ReportKey)
	}
	if key == "" {
		jsonError(w, http.StatusUnauthorized, "缺少上报密钥")
		return
	}
	upload := int64(0)
	download := int64(0)
	if in.Upload != nil {
		upload = *in.Upload
	} else if in.U != nil {
		upload = *in.U
	}
	if in.Download != nil {
		download = *in.Download
	} else if in.D != nil {
		download = *in.D
	}
	if upload < 0 || download < 0 {
		jsonError(w, http.StatusBadRequest, "流量不能为负数")
		return
	}
	if upload > 1<<50 || download > 1<<50 {
		jsonError(w, http.StatusBadRequest, "流量数值过大")
		return
	}
	rec, err := s.store.GetRecipientByReportKey(key)
	if err != nil {
		jsonError(w, http.StatusForbidden, "上报密钥无效")
		return
	}
	rec = s.normalizeRecipient(rec)
	if !rec.Enabled {
		jsonError(w, http.StatusForbidden, "接收者已被停用")
		return
	}
	source := strings.TrimSpace(in.Source)
	if source == "" {
		source = "api"
	}
	if upload+download > 0 {
		if err := s.store.AddTraffic(rec, upload, download, source); err != nil {
			jsonError(w, http.StatusInternalServerError, err.Error())
			return
		}
		rec.UsedBytes += upload + download
	}
	remaining := rec.RemainingBytes()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"upload":          upload,
		"download":        download,
		"used_bytes":      rec.UsedBytes,
		"quota_bytes":     rec.QuotaBytes,
		"remaining_bytes": remaining,
		"expired":         rec.Expired(time.Now()),
		"quota_exceeded":  rec.QuotaExceeded(),
	})
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
