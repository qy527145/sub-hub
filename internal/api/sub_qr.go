package api

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

// handleSubQR renders the PNG QR code of a subscription URL. The info page and
// the quick-import buttons both point at it, so the QR and the buttons always
// encode the same link.
func (s *Server) handleSubQR(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	// Clients often append the file extension to the share link they were
	// handed; strip it rather than 404 on an otherwise valid token.
	token = strings.TrimSuffix(token, ".png")
	if token == "" || !validTokenFormat(token) {
		http.Error(w, "invalid token", http.StatusForbidden)
		return
	}
	size := 480
	if v, err := strconv.Atoi(r.URL.Query().Get("size")); err == nil && v >= 128 && v <= 1024 {
		size = v
	}
	png, err := qrcode.Encode(s.subURL(r, token), qrcode.Medium, size)
	if err != nil {
		http.Error(w, "qr generation failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(png)
}

func (s *Server) qrURL(r *http.Request, token string) string {
	return s.baseURL(r) + "/sub-qr/" + url.PathEscape(token) + "?size=480"
}

// clientImportSchemes mirrors the quick-import buttons in the admin UI.
func clientImportSchemes(link, remark string) []struct{ Label, Hint, Href string } {
	encoded := url.QueryEscape(link)
	if remark == "" {
		remark = "SubHub 订阅"
	}
	return []struct{ Label, Hint, Href string }{
		{"Clash", "Clash Verge / Clash Meta", "clash://install-config?url=" + encoded},
		{"Stash", "Stash", "stash://install-config?url=" + encoded},
		{"Shadowrocket", "小火箭", "shadowrocket://add/sub://" + base64.StdEncoding.EncodeToString([]byte(link)) + "?remark=" + url.QueryEscape(remark)},
		{"sing-box", "SFI / SFA", "sing-box://import-remote-profile?url=" + encoded + "#" + url.QueryEscape(remark)},
		{"Surge", "Surge", "surge:///install-config?url=" + encoded},
	}
}
