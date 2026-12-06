package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"subhub/internal/secretbox"
	"subhub/internal/store"
)

const testMihomoConfig = `mixed-port: 7890
proxies:
  - name: OK-HK
    type: vless
    server: edge.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    network: tcp
    flow: xtls-rprx-vision
    tls: true
    client-fingerprint: chrome
    servername: dlcdn.example.com
    reality-opts:
      public-key: UhjF212BFf54AbJU4TbUSUGSDSncIXHRGZ2N1svRdgU
      short-id: 9c7d5345
`

type fakeAPI struct {
	t            *testing.T
	mu           sync.Mutex
	loginCount   int
	refreshCount int
	tokens       map[string]bool
	refresh      map[string]string
	badSHA       bool
	badRefresh   bool
}

func (f *fakeAPI) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/login", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.loginCount++
		f.mu.Unlock()
		if r.Header.Get("Idempotency-Key") == "" {
			http.Error(w, "idempotency required", http.StatusUnprocessableEntity)
			return
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["email"] != "user@example.com" || body["password"] != "secret" {
			http.Error(w, "bad credentials", http.StatusUnauthorized)
			return
		}
		token := fmt.Sprintf("pa_login_%d", f.loginCount)
		refresh := fmt.Sprintf("pr_login_%d", f.loginCount)
		f.mu.Lock()
		f.tokens[token] = true
		f.refresh[refresh] = token
		f.mu.Unlock()
		writeFakeJSON(w, map[string]any{"data": map[string]any{
			"access_token": token, "refresh_token": refresh, "token_type": "Bearer", "expires_in": 3600,
		}})
	})
	mux.HandleFunc("POST /auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.refreshCount++
		f.mu.Unlock()
		if r.Header.Get("Idempotency-Key") == "" {
			http.Error(w, "idempotency required", http.StatusUnprocessableEntity)
			return
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		valid := f.refresh[body["refresh_token"]]
		f.mu.Unlock()
		if valid == "" || f.badRefresh {
			http.Error(w, `{"code":"refresh_token_reused"}`, http.StatusUnauthorized)
			return
		}
		token := "pa_refreshed"
		refresh := "pr_refreshed"
		f.mu.Lock()
		f.tokens[token] = true
		f.refresh[refresh] = token
		f.mu.Unlock()
		writeFakeJSON(w, map[string]any{"data": map[string]any{
			"access_token": token, "refresh_token": refresh, "token_type": "Bearer", "expires_in": 3600,
		}})
	})
	mux.HandleFunc("GET /configuration", func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		f.mu.Lock()
		ok := f.tokens[auth]
		f.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"invalid_token"}`))
			return
		}
		if r.Header.Get("app") != "1.2.7" || r.Header.Get("User-Agent") != "OK-Client" {
			http.Error(w, "missing app headers", http.StatusBadRequest)
			return
		}
		sum := sha256.Sum256([]byte(testMihomoConfig))
		sig := hex.EncodeToString(sum[:])
		if f.badSHA {
			sig = strings.Repeat("0", 64)
		}
		writeFakeJSON(w, map[string]any{
			"data": map[string]any{
				"format": "mihomo", "content": testMihomoConfig, "sha256": sig,
				"generated_at": "2026-12-06T12:58:26Z",
			},
			"meta": map[string]any{"service_id": "okyun"},
		})
	})
	mux.HandleFunc("GET /me", func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		f.mu.Lock()
		ok := f.tokens[auth]
		f.mu.Unlock()
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		reset := time.Now().Add(11 * 24 * time.Hour).UTC().Format(time.RFC3339)
		writeFakeJSON(w, map[string]any{"data": map[string]any{
			"plan_name": "Pro", "quota_bytes": 1000, "remaining_bytes": 900,
			"used_bytes": 100, "expires_at": "2030-01-01T00:00:00Z", "reset_at": reset,
		}})
	})
	return mux
}

func writeFakeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func newAPIUpstream(t *testing.T, st *store.Store, svc *Service, cfg store.APIAuthConfig, creds store.APICredentials) int64 {
	t.Helper()
	cfg = NormalizeAPIConfig(cfg)
	enc, status, _, err := svc.PrepareAPIAuth("", cfg, creds, store.APIStatus{}, true)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateUpstream(&store.Upstream{
		Name: "API Airport", Source: "api", Enabled: true, Format: "auto",
		RefreshInterval: 0, APIConfig: cfg, APISecrets: enc, APIStatus: status,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAPIAuthLoginRefreshConfig(t *testing.T) {
	fake := &fakeAPI{tokens: map[string]bool{}, refresh: map[string]string{}}
	ts := httptest.NewServer(fake.handler())
	defer ts.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	box, err := secretbox.OpenOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(st, box)

	cfg := store.APIAuthConfig{
		Preset: "custom", LoginURL: ts.URL + "/auth/login", RefreshURL: ts.URL + "/auth/refresh",
		ConfigURL: ts.URL + "/configuration", MeURL: ts.URL + "/me",
		LoginBody: map[string]string{
			"email": "{{email}}", "password": "{{password}}",
			"client_id": "okyun-windows", "device_name": "Windows",
		},
		RefreshBody:   map[string]string{"refresh_token": "{{refresh_token}}"},
		LoginHeaders:  map[string]string{"User-Agent": "OK-Client"},
		ConfigHeaders: map[string]string{"User-Agent": "OK-Client", "app": "1.2.7"},
		ContentPath:   "data.content", FormatPath: "data.format", SHA256Path: "data.sha256",
		AccessTokenPath: "data.access_token", RefreshTokenPath: "data.refresh_token",
		ExpiresInPath: "data.expires_in", Idempotency: true, VerifyContent: true, QuotaInfoNode: true,
	}
	id := newAPIUpstream(t, st, svc, cfg, store.APICredentials{Email: "user@example.com", Password: "secret"})

	res, err := svc.RefreshUpstream(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Nodes) != 1 || res.Nodes[0].Type != "vless" || res.Nodes[0].PublicKey == "" {
		t.Fatalf("unexpected nodes: %+v", res.Nodes)
	}
	if res.Nodes[0].Flow != "xtls-rprx-vision" || res.Nodes[0].Server != "edge.example.com" {
		t.Fatalf("unexpected vless fields: %+v", res.Nodes[0])
	}
	up, err := st.GetUpstream(id)
	if err != nil {
		t.Fatal(err)
	}
	if up.APIStatus.Quota == nil || up.APIStatus.Quota.Plan != "Pro" || up.APIStatus.Quota.RemainingBytes != 900 || up.APIStatus.Quota.ResetAt == nil {
		t.Fatalf("quota not parsed: %+v", up.APIStatus)
	}
	if up.APIStatus.EmailMasked != "us***@example.com" {
		t.Fatalf("unexpected masked email: %q", up.APIStatus.EmailMasked)
	}
	if strings.Contains(up.APISecrets, "secret") || strings.Contains(up.APISecrets, "user@example.com") {
		t.Fatal("secrets are stored in plaintext")
	}
	sec, err := svc.decodeAPISecrets(up.APISecrets)
	if err != nil {
		t.Fatal(err)
	}
	if sec.AccessToken == "" || sec.RefreshToken == "" || sec.Password != "secret" {
		t.Fatalf("token state not persisted: %+v", sec)
	}

	// The profile build prepends display-only quota, reset and expiry nodes
	// cloned from the first real node.
	build, err := svc.BuildProfile(context.Background(), &store.Profile{
		Name: "quota", UpstreamIDs: []int64{id}, Dedupe: true, Target: "clash", Enabled: true,
	}, "clash", "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(build.Nodes) != 4 {
		t.Fatalf("unexpected node count: %+v", build.Nodes)
	}
	if !build.Nodes[0].Info || !strings.HasPrefix(build.Nodes[0].Name, "API Airport · 剩余流量") {
		t.Fatalf("quota info node missing or not prefixed: %+v", build.Nodes[0])
	}
	if !build.Nodes[1].Info || !strings.HasPrefix(build.Nodes[1].Name, "API Airport · 距离下次重置剩余：") {
		t.Fatalf("reset info node missing: %+v", build.Nodes[1])
	}
	if !build.Nodes[2].Info || build.Nodes[2].Name != "API Airport · 套餐到期：2030-01-01" {
		t.Fatalf("expiry info node missing: %+v", build.Nodes[2])
	}
	if build.Nodes[3].Info {
		t.Fatalf("real node was marked as info: %+v", build.Nodes[3])
	}
	if !strings.Contains(string(build.Content), "剩余流量") {
		t.Fatalf("quota info node not rendered: %s", build.Content)
	}

	// A second refresh should reuse the valid access token for both config and
	// /me (2 requests) and not log in again.
	before := fake.loginCount
	if _, err := svc.RefreshUpstream(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if fake.loginCount != before {
		t.Fatalf("unexpected login: %d -> %d", before, fake.loginCount)
	}
}

func TestAPIAuthRefreshFallbackLogin(t *testing.T) {
	fake := &fakeAPI{tokens: map[string]bool{}, refresh: map[string]string{}, badRefresh: true}
	ts := httptest.NewServer(fake.handler())
	defer ts.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	box, err := secretbox.OpenOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(st, box)
	cfg := store.APIAuthConfig{
		Preset: "custom", LoginURL: ts.URL + "/auth/login", RefreshURL: ts.URL + "/auth/refresh",
		ConfigURL:     ts.URL + "/configuration",
		LoginBody:     map[string]string{"email": "{{email}}", "password": "{{password}}"},
		RefreshBody:   map[string]string{"refresh_token": "{{refresh_token}}"},
		LoginHeaders:  map[string]string{"User-Agent": "OK-Client"},
		ConfigHeaders: map[string]string{"User-Agent": "OK-Client", "app": "1.2.7"},
		ContentPath:   "data.content", FormatPath: "data.format", Idempotency: true,
	}
	cfg = NormalizeAPIConfig(cfg)
	// Pre-seed an expired access token and an invalid refresh token.
	enc, _, _, err := svc.PrepareAPIAuth("", cfg, store.APICredentials{Email: "user@example.com", Password: "secret"}, store.APIStatus{}, true)
	if err != nil {
		t.Fatal(err)
	}
	sec, _ := svc.decodeAPISecrets(enc)
	sec.AccessToken = "pa_expired"
	sec.AccessExpiresAt = 1
	sec.RefreshToken = "pr_bad"
	raw, _ := json.Marshal(sec)
	enc, _ = box.Seal(raw)
	id, err := st.CreateUpstream(&store.Upstream{
		Name: "API", Source: "api", Enabled: true, Format: "auto", RefreshInterval: 0,
		APIConfig: cfg, APISecrets: enc,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RefreshUpstream(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if fake.refreshCount == 0 || fake.loginCount == 0 {
		t.Fatalf("expected refresh and login fallback, got refresh=%d login=%d", fake.refreshCount, fake.loginCount)
	}
}

func TestAPIAuthBadSHA(t *testing.T) {
	fake := &fakeAPI{tokens: map[string]bool{}, refresh: map[string]string{}, badSHA: true}
	ts := httptest.NewServer(fake.handler())
	defer ts.Close()
	st, _ := store.Open(filepath.Join(t.TempDir(), "test.db"))
	defer st.Close()
	box, _ := secretbox.OpenOrCreate(filepath.Join(t.TempDir(), "secret.key"))
	svc := New(st, box)
	cfg := NormalizeAPIConfig(store.APIAuthConfig{
		Preset: "custom", LoginURL: ts.URL + "/auth/login", ConfigURL: ts.URL + "/configuration",
		LoginBody:     map[string]string{"email": "{{email}}", "password": "{{password}}"},
		ConfigHeaders: map[string]string{"User-Agent": "OK-Client", "app": "1.2.7"},
		ContentPath:   "data.content", FormatPath: "data.format", SHA256Path: "data.sha256",
		VerifyContent: true, Idempotency: true,
	})
	id := newAPIUpstream(t, st, svc, cfg, store.APICredentials{Email: "user@example.com", Password: "secret"})
	if _, err := svc.RefreshUpstream(context.Background(), id); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("expected sha error, got %v", err)
	}
}
