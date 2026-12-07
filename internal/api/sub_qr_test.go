package api_test

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"subhub/internal/store"
)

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
