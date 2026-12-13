package api_test

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"subhub/internal/store"
)

// TestClientUpdateRefetchesUpstream rejects relying on the background
// scheduler: a client "update subscription" must see the provider's current
// nodes even when the upstream has no auto refresh interval and its cache is
// already populated.
func TestClientUpdateRefetchesUpstream(t *testing.T) {
	var mu sync.Mutex
	body := testClash
	hits := 0
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		hits++
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, body)
	}))
	defer origin.Close()

	env := newTestEnv(t)
	env.login()

	resp, data := env.do("POST", "/api/upstreams", map[string]any{
		"name": "Provider", "source": "url", "url": origin.URL, "format": "auto",
		"enabled": true, "refresh_interval": 0,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create upstream: %d %s", resp.StatusCode, data)
	}
	up := decodeJSON[store.Upstream](t, data)
	// URL upstreams refresh asynchronously right after creation; wait for it so
	// the later assertions are about the subscribe-time refetch, not this one.
	deadline := time.Now().Add(5 * time.Second)
	for {
		fetched, _ := env.store.GetUpstream(up.ID)
		if fetched != nil && fetched.NodeCount == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("initial upstream refresh did not land: %+v", fetched)
		}
		time.Sleep(20 * time.Millisecond)
	}
	resp, data = env.do("POST", "/api/profiles", map[string]any{
		"name": "Fresh", "upstream_ids": []int64{up.ID}, "target": "base64", "enabled": true,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile: %d %s", resp.StatusCode, data)
	}
	profile := decodeJSON[store.Profile](t, data)

	// Provider publishes a new node.
	mu.Lock()
	body = strings.Replace(testClash, "- name: HK-01", "- name: JP-NEW\n    type: ss\n    server: 203.0.113.99\n    port: 443\n    cipher: aes-128-gcm\n    password: pw\n  - name: HK-01", 1)
	mu.Unlock()

	resp, sub := rawGet(env.server.URL + "/sub/" + profile.Token)
	if resp.StatusCode != 200 {
		t.Fatalf("subscription: %d %s", resp.StatusCode, sub)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sub)))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.Contains(string(decoded), "JP-NEW") {
		t.Fatalf("client update did not pull the new upstream node; hits=%d body=\n%s", hits, decoded)
	}
	if hits < 2 {
		t.Fatalf("expected a refetch on subscribe, origin hit %d time(s)", hits)
	}

	// A provider outage must not break delivery: the cached copy still serves
	// and the info page explains why it is stale.
	origin.Close()
	resp, sub = rawGet(env.server.URL + "/sub/" + profile.Token)
	if decoded, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sub))); resp.StatusCode != 200 || !bytes.Contains(decoded, []byte("JP-NEW")) {
		t.Fatalf("expected cached subscription on outage, got %d", resp.StatusCode)
	}
	req, _ := http.NewRequest("GET", env.server.URL+"/sub/"+profile.Token+"?view=info", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	pageResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(pageResp.Body)
	pageResp.Body.Close()
	if !strings.Contains(string(page), "上游拉取失败，已使用缓存节点") || !strings.Contains(string(page), "Provider:") {
		t.Fatalf("info page did not report the fetch failure:\n%s", page)
	}
}

func TestSubInfoPageHasQRAndImportLinks(t *testing.T) {
	env := newTestEnv(t)
	env.login()

	resp, body := env.do("POST", "/api/upstreams", map[string]any{
		"name": "Demo", "source": "content", "content": testClash, "format": "clash",
		"enabled": true, "refresh_interval": 0,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create upstream: %d %s", resp.StatusCode, body)
	}
	up := decodeJSON[store.Upstream](t, body)

	resp, body = env.do("POST", "/api/profiles", map[string]any{
		"name": "KTM", "upstream_ids": []int64{up.ID}, "target": "auto", "enabled": true,
	}, true)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile: %d %s", resp.StatusCode, body)
	}
	profile := decodeJSON[store.Profile](t, body)

	req, _ := http.NewRequest("GET", env.server.URL+"/sub/"+profile.Token+"?view=info", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	pageResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(pageResp.Body)
	pageResp.Body.Close()
	if pageResp.StatusCode != 200 {
		t.Fatalf("info page: %d %s", pageResp.StatusCode, page)
	}
	html := string(page)
	for _, want := range []string{
		"/sub-qr/" + profile.Token,
		"clash://install-config?url=",
		"stash://install-config?url=",
		"shadowrocket://add/sub://",
		"sing-box://import-remote-profile?url=",
		"surge:///install-config?url=",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("info page missing %q", want)
		}
	}

	qrResp, qr := rawGet(env.server.URL + "/sub-qr/" + profile.Token + "?size=256")
	if qrResp.StatusCode != 200 {
		t.Fatalf("qr: %d %s", qrResp.StatusCode, qr)
	}
	if ct := qrResp.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("qr content-type %q", ct)
	}
	if !bytes.HasPrefix(qr, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("qr is not a PNG")
	}

	badResp, _ := rawGet(env.server.URL + "/sub-qr/not-a-valid-token-!!!!!!!!")
	if badResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for bad token, got %d", badResp.StatusCode)
	}
}
