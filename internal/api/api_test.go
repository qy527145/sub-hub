package api_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"subhub/internal/api"
	"subhub/internal/secretbox"
	"subhub/internal/service"
	"subhub/internal/store"
)

const testClash = `proxies:
  - name: HK-01
    type: ss
    server: 203.0.113.10
    port: 443
    cipher: aes-128-gcm
    password: demo-pass
  - name: JP-01
    type: vmess
    server: 198.51.100.20
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    alterId: 0
    cipher: auto
    tls: true
    servername: example.com
    network: ws
    ws-opts:
      path: /ray
      headers:
        Host: example.com
  - name: Trojan-01
    type: trojan
    server: 198.51.100.30
    port: 443
    password: trojan-pass
    sni: example.com
`

type testEnv struct {
	t      *testing.T
	server *httptest.Server
	client *http.Client
	store  *store.Store
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnsureAdmin("admin", "testpass123"); err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.OpenOrCreate(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(st, box)
	handler := api.New(st, svc, api.Config{WebDir: filepath.Join(dir, "dist"), Version: "test", Box: box})
	ts := httptest.NewServer(handler.Handler())
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 20 * time.Second}
	env := &testEnv{t: t, server: ts, client: client, store: st}
	t.Cleanup(func() {
		ts.Close()
		st.Close()
	})
	return env
}

func (e *testEnv) do(method, path string, body any, csrf bool) (*http.Response, []byte) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-Requested-With", "subhub")
	}
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, data
}

func (e *testEnv) login() {
	e.t.Helper()
	resp, body := e.do("POST", "/api/auth/login", map[string]string{
		"username": "admin", "password": "testpass123",
	}, false)
	if resp.StatusCode != 200 {
		e.t.Fatalf("login failed: %d %s", resp.StatusCode, body)
	}
}

func decodeJSON[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode json: %v\n%s", err, body)
	}
	return v
}

func TestAuthAndCSRF(t *testing.T) {
	env := newTestEnv(t)

	resp, _ := env.do("GET", "/api/dashboard", nil, false)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	resp, body := env.do("POST", "/api/auth/login", map[string]string{"username": "admin", "password": "wrong"}, false)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d %s", resp.StatusCode, body)
	}
	env.login()

	resp, body = env.do("POST", "/api/profiles", map[string]any{"name": "x"}, false)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected CSRF rejection, got %d %s", resp.StatusCode, body)
	}

	resp, body = env.do("GET", "/api/auth/me", nil, false)
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"admin"`) {
		t.Fatalf("me failed: %d %s", resp.StatusCode, body)
	}
}

func TestEndToEndSubscriptionAndQuota(t *testing.T) {
	env := newTestEnv(t)
	env.login()

	// Upstream
	resp, body := env.do("POST", "/api/upstreams", map[string]any{
		"name": "Demo", "source": "content", "content": testClash, "format": "clash",
		"enabled": true, "refresh_interval": 0,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create upstream: %d %s", resp.StatusCode, body)
	}
	upstream := decodeJSON[store.Upstream](t, body)
	if upstream.NodeCount != 3 || upstream.LastFormat != "clash" {
		t.Fatalf("upstream not parsed synchronously: %+v", upstream)
	}

	// Profile
	resp, body = env.do("POST", "/api/profiles", map[string]any{
		"name": "Self Use", "slug": "self-use", "upstream_ids": []int64{upstream.ID},
		"rename_rules": []map[string]string{{"pattern": "^JP-", "replacement": "日本 · "}},
		"dedupe":       true, "target": "auto", "enabled": true,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile: %d %s", resp.StatusCode, body)
	}
	profile := decodeJSON[store.Profile](t, body)
	if profile.Token == "" || profile.NodeCount != 3 {
		t.Fatalf("unexpected profile: %+v", profile)
	}

	// Preview
	resp, body = env.do("POST", "/api/profiles/"+itoa(profile.ID)+"/preview", map[string]string{"target": "clash"}, true)
	if resp.StatusCode != 200 {
		t.Fatalf("preview: %d %s", resp.StatusCode, body)
	}
	preview := decodeJSON[map[string]any](t, body)
	if !strings.Contains(preview["content"].(string), "日本 · 01") {
		t.Fatalf("rename rule not applied: %s", preview["content"])
	}
	if preview["target"] != "clash" {
		t.Fatalf("unexpected preview target %v", preview["target"])
	}

	// Owner subscription (unlimited)
	resp, body = rawGet(env.server.URL + "/sub/" + profile.Token + "?target=clash")
	if resp.StatusCode != 200 || !strings.Contains(string(body), "proxy-groups:") {
		t.Fatalf("owner sub: %d %s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Profile-Title"); got != "Self Use" {
		t.Fatalf("unexpected profile title: %q", got)
	}

	// Recipient with a 1 KB quota
	expires := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	resp, body = env.do("POST", "/api/recipients", map[string]any{
		"profile_id": profile.ID, "name": "Phone", "enabled": true, "quota_bytes": 1000,
		"reset_period": "none", "expires_at": expires,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create recipient: %d %s", resp.StatusCode, body)
	}
	created := decodeJSON[struct {
		Recipient struct {
			ID        int64  `json:"id"`
			Token     string `json:"token"`
			ReportKey string `json:"report_key"`
		} `json:"recipient"`
	}](t, body)
	rec := created.Recipient

	resp, body = rawGet(env.server.URL + "/sub/" + rec.Token + "?target=clash")
	if resp.StatusCode != 200 {
		t.Fatalf("recipient sub: %d %s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Subscription-Userinfo"); !strings.Contains(got, "total=1000") {
		t.Fatalf("missing userinfo header: %q", got)
	}
	if got := resp.Header.Get("Profile-Title"); got != "Self Use" {
		t.Fatalf("unexpected profile title for recipient: %q", got)
	}

	// Report traffic, exceeding the quota
	report := func(key string, upload, download int) map[string]any {
		req, _ := http.NewRequest("POST", env.server.URL+"/api/v1/traffic/report",
			strings.NewReader(`{"upload":`+itoa64(int64(upload))+`,"download":`+itoa64(int64(download))+`}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Report-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("report failed: %d %s", resp.StatusCode, data)
		}
		return decodeJSON[map[string]any](t, data)
	}
	report(rec.ReportKey, 100, 400)
	result := report(rec.ReportKey, 200, 600)
	if result["quota_exceeded"] != true {
		t.Fatalf("quota not exceeded: %+v", result)
	}

	resp, body = rawGet(env.server.URL + "/sub/" + rec.Token)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected quota block, got %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(resp.Header.Get("Subscription-Userinfo"), "download=1300") {
		t.Fatalf("unexpected userinfo: %q", resp.Header.Get("Subscription-Userinfo"))
	}

	// Reset traffic re-opens the subscription
	resp, body = env.do("POST", "/api/recipients/"+itoa(rec.ID)+"/reset-traffic", nil, true)
	if resp.StatusCode != 200 {
		t.Fatalf("reset: %d %s", resp.StatusCode, body)
	}
	resp, _ = rawGet(env.server.URL + "/sub/" + rec.Token)
	if resp.StatusCode != 200 {
		t.Fatalf("sub after reset: %d", resp.StatusCode)
	}

	// Expiry blocks it
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	resp, body = env.do("PUT", "/api/recipients/"+itoa(rec.ID), map[string]any{
		"profile_id": profile.ID, "name": "Phone", "enabled": true, "quota_bytes": 1000,
		"reset_period": "none", "expires_at": past,
	}, true)
	if resp.StatusCode != 200 {
		t.Fatalf("update recipient: %d %s", resp.StatusCode, body)
	}
	resp, _ = rawGet(env.server.URL + "/sub/" + rec.Token)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected expiry block, got %d", resp.StatusCode)
	}

	// Owner remains usable regardless of recipient state
	resp, subBody := rawGet(env.server.URL + "/sub/" + profile.Token + "?target=base64")
	if resp.StatusCode != 200 {
		t.Fatalf("owner sub after recipient expiry: %d", resp.StatusCode)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(subBody)))
	if err != nil || !strings.Contains(string(decoded), "ss://") {
		t.Fatalf("invalid base64 subscription: %v", err)
	}

	// Dashboard sees the entities
	resp, body = env.do("GET", "/api/dashboard", nil, false)
	if resp.StatusCode != 200 {
		t.Fatalf("dashboard: %d %s", resp.StatusCode, body)
	}
	dash := decodeJSON[struct {
		Stats struct {
			Upstreams  int `json:"upstreams"`
			Nodes      int `json:"nodes"`
			Recipients int `json:"recipients"`
		} `json:"stats"`
	}](t, body)
	if dash.Stats.Upstreams != 1 || dash.Stats.Nodes != 3 || dash.Stats.Recipients != 1 {
		t.Fatalf("unexpected dashboard stats: %+v", dash.Stats)
	}
}

func TestCustomAdapterThroughAPI(t *testing.T) {
	env := newTestEnv(t)
	env.login()

	script := `function parse(ctx) {
  const data = JSON.parse(ctx.body);
  return data.list.map(function (p) {
    return { type: "ss", name: p.name, server: p.host, port: p.port,
             cipher: "aes-128-gcm", password: p.password };
  });
}`
	resp, body := env.do("POST", "/api/adapters", map[string]any{
		"name": "Demo JSON", "slug": "demo-json", "script": script, "enabled": true,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create adapter: %d %s", resp.StatusCode, body)
	}
	adapter := decodeJSON[store.Adapter](t, body)

	resp, body = env.do("POST", "/api/adapters/test", map[string]any{
		"script": script,
		"body":   `{"list":[{"name":"A","host":"1.1.1.1","port":8388,"password":"p"}]}`,
	}, true)
	if resp.StatusCode != 200 {
		t.Fatalf("test adapter: %d %s", resp.StatusCode, body)
	}
	result := decodeJSON[struct {
		Count int `json:"count"`
	}](t, body)
	if result.Count != 1 {
		t.Fatalf("adapter count %d", result.Count)
	}

	resp, body = env.do("POST", "/api/upstreams", map[string]any{
		"name": "Custom", "source": "content", "format": "custom", "adapter_id": adapter.ID,
		"content": `{"list":[{"name":"A","host":"1.1.1.1","port":8388,"password":"p"}]}`,
		"enabled": true, "refresh_interval": 0,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create custom upstream: %d %s", resp.StatusCode, body)
	}
	up := decodeJSON[store.Upstream](t, body)
	if up.NodeCount != 1 || up.LastFormat != "custom" {
		t.Fatalf("custom upstream parse: %+v", up)
	}
}

func TestTrafficReportAuth(t *testing.T) {
	env := newTestEnv(t)
	req, _ := http.NewRequest("POST", env.server.URL+"/api/v1/traffic/report", strings.NewReader(`{"upload":1}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
}

func rawGet(url string) (*http.Response, []byte) {
	resp, err := http.Get(url)
	if err != nil {
		panic(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, data
}

func itoa(n int64) string {
	return itoa64(n)
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestAPIUpstreamCreateAndRedact(t *testing.T) {
	env := newTestEnv(t)
	env.login()

	var loginCalls int
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/login", func(w http.ResponseWriter, r *http.Request) {
		loginCalls++
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["email"] != "user@example.com" || body["password"] != "secret-pass" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"invalid_credentials"}`))
			return
		}
		fakeJSON(w, map[string]any{"data": map[string]any{
			"access_token": "pa_test", "refresh_token": "pr_test", "token_type": "Bearer", "expires_in": 3600,
		}})
	})
	mux.HandleFunc("GET /configuration", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer pa_test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		sum := sha256.Sum256([]byte(testClash))
		fakeJSON(w, map[string]any{"data": map[string]any{
			"format": "mihomo", "content": testClash, "sha256": hex.EncodeToString(sum[:]),
		}})
	})
	mux.HandleFunc("GET /me", func(w http.ResponseWriter, r *http.Request) {
		fakeJSON(w, map[string]any{"data": map[string]any{
			"plan_name": "Test", "quota_bytes": 1000, "remaining_bytes": 700, "used_bytes": 300,
			"expires_at": "2030-01-01T00:00:00Z",
		}})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	payload := map[string]any{
		"name": "OK API", "source": "api", "format": "auto", "enabled": true, "refresh_interval": 0,
		"api_config": map[string]any{
			"preset":         "custom",
			"login_url":      ts.URL + "/auth/login",
			"config_url":     ts.URL + "/configuration",
			"me_url":         ts.URL + "/me",
			"login_body":     map[string]string{"email": "{{email}}", "password": "{{password}}"},
			"login_headers":  map[string]string{"User-Agent": "OK-Client"},
			"config_headers": map[string]string{"User-Agent": "OK-Client", "app": "1.2.7"},
			"content_path":   "data.content", "format_path": "data.format", "sha256_path": "data.sha256",
			"access_token_path": "data.access_token", "refresh_token_path": "data.refresh_token",
			"expires_in_path": "data.expires_in", "verify_content": true, "idempotency": true,
		},
		"api_credentials": map[string]string{"email": "user@example.com", "password": "secret-pass"},
	}
	resp, body := env.do("POST", "/api/upstreams", payload, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create api upstream: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "secret-pass") || strings.Contains(string(body), "user@example.com") {
		t.Fatalf("credentials leaked in response: %s", body)
	}
	up := decodeJSON[store.Upstream](t, body)
	if up.Source != "api" || up.NodeCount != 3 || up.APIStatus.Quota == nil || up.APIStatus.Quota.Plan != "Test" {
		t.Fatalf("unexpected api upstream: %+v", up)
	}
	if up.APIStatus.EmailMasked != "us***@example.com" {
		t.Fatalf("unexpected email mask: %q", up.APIStatus.EmailMasked)
	}
	if loginCalls != 1 {
		t.Fatalf("expected one login, got %d", loginCalls)
	}
	stored, _ := env.store.GetUpstream(up.ID)
	if strings.Contains(stored.APISecrets, "secret-pass") {
		t.Fatal("credentials are not encrypted at rest")
	}

	// Testing an existing API upstream with blank credentials reuses the saved
	// login state.
	resp, body = env.do("POST", "/api/upstreams/test", map[string]any{
		"source": "api", "upstream_id": up.ID, "format": "auto",
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("test api upstream: %d %s", resp.StatusCode, body)
	}
	result := decodeJSON[struct {
		Count int `json:"count"`
	}](t, body)
	if result.Count != 3 {
		t.Fatalf("unexpected test count: %d", result.Count)
	}

	// Editing without re-entering the password must retain the encrypted
	// credentials and not trigger a credential change error.
	payload["api_credentials"] = map[string]string{}
	resp, body = env.do("PUT", "/api/upstreams/"+itoa(up.ID), payload, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update api upstream: %d %s", resp.StatusCode, body)
	}
	stored, _ = env.store.GetUpstream(up.ID)
	if stored.APISecrets == "" {
		t.Fatal("secrets were cleared by a blank credential update")
	}
}

func fakeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(v)
}
