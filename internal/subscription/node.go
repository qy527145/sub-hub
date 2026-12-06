package subscription

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// Node is the internal representation every parser normalizes to. It covers
// the common fields of ss/ssr/vmess/vless/trojan/hysteria/tuic and carries Raw
// so format-specific options survive a round trip where possible.
type Node struct {
	Type           string            `json:"type"`
	Name           string            `json:"name"`
	Server         string            `json:"server"`
	Port           int               `json:"port"`
	UUID           string            `json:"uuid,omitempty"`
	Password       string            `json:"password,omitempty"`
	Cipher         string            `json:"cipher,omitempty"`
	Username       string            `json:"username,omitempty"`
	AlterID        int               `json:"alter_id,omitempty"`
	Network        string            `json:"network,omitempty"`
	TLS            bool              `json:"tls,omitempty"`
	SNI            string            `json:"sni,omitempty"`
	Host           string            `json:"host,omitempty"`
	Path           string            `json:"path,omitempty"`
	ServiceName    string            `json:"service_name,omitempty"`
	Flow           string            `json:"flow,omitempty"`
	Security       string            `json:"security,omitempty"`
	PublicKey      string            `json:"public_key,omitempty"`
	ShortID        string            `json:"short_id,omitempty"`
	Fingerprint    string            `json:"fingerprint,omitempty"`
	SkipCertVerify bool              `json:"skip_cert_verify,omitempty"`
	UDP            bool              `json:"udp,omitempty"`
	Plugin         string            `json:"plugin,omitempty"`
	PluginOpts     map[string]string `json:"plugin_opts,omitempty"`
	ALPN           []string          `json:"alpn,omitempty"`
	Obfs           string            `json:"obfs,omitempty"`
	ObfsPassword   string            `json:"obfs_password,omitempty"`
	UpMbps         int               `json:"up_mbps,omitempty"`
	DownMbps       int               `json:"down_mbps,omitempty"`
	Congestion     string            `json:"congestion,omitempty"`
	UDPRelayMode   string            `json:"udp_relay_mode,omitempty"`
	RawURI         string            `json:"raw_uri,omitempty"`
	Info           bool              `json:"info,omitempty"`
	Raw            map[string]any    `json:"raw,omitempty"`
	Extra          map[string]any    `json:"extra,omitempty"`
	Source         string            `json:"source,omitempty"`
	UpstreamID     int64             `json:"upstream_id,omitempty"`
	UpstreamName   string            `json:"upstream_name,omitempty"`
}

func normalizeType(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	switch t {
	case "shadowsocks", "ss":
		return "ss"
	case "shadowsocksr", "ssr":
		return "ssr"
	case "vmess":
		return "vmess"
	case "vless":
		return "vless"
	case "trojan", "trojan-go":
		return "trojan"
	case "hysteria":
		return "hysteria"
	case "hysteria2", "hy2":
		return "hysteria2"
	case "tuic":
		return "tuic"
	case "socks", "socks5":
		return "socks5"
	case "http", "https":
		return "http"
	case "wireguard", "wg":
		return "wireguard"
	default:
		return t
	}
}

func (n *Node) Normalize() error {
	n.Type = normalizeType(n.Type)
	n.Name = strings.TrimSpace(n.Name)
	n.Server = strings.TrimSpace(n.Server)
	if n.Name == "" {
		n.Name = fmt.Sprintf("%s-%s:%d", n.Type, n.Server, n.Port)
	}
	if n.Type == "" {
		return fmt.Errorf("node type is empty")
	}
	if n.Server == "" {
		return fmt.Errorf("node %q has no server", n.Name)
	}
	if n.Port <= 0 || n.Port > 65535 {
		return fmt.Errorf("node %q has invalid port %d", n.Name, n.Port)
	}
	// If a Clash node carries a hostname with a trailing dot or brackets,
	// normalize it so URI rendering stays valid.
	if strings.HasPrefix(n.Server, "[") && strings.HasSuffix(n.Server, "]") {
		n.Server = strings.Trim(n.Server, "[]")
	}
	ip := net.ParseIP(n.Server)
	if ip != nil {
		n.Server = ip.String()
	}
	switch n.Type {
	case "ss":
		if n.Cipher == "" {
			return fmt.Errorf("node %q (ss) has no cipher", n.Name)
		}
		if n.Password == "" {
			return fmt.Errorf("node %q (ss) has no password", n.Name)
		}
	case "ssr":
		if n.Cipher == "" || n.Password == "" {
			return fmt.Errorf("node %q (ssr) is missing cipher/password", n.Name)
		}
	case "vmess":
		if n.UUID == "" {
			return fmt.Errorf("node %q (vmess) has no uuid", n.Name)
		}
	case "vless":
		if n.UUID == "" {
			return fmt.Errorf("node %q (vless) has no uuid", n.Name)
		}
	case "trojan":
		if n.Password == "" {
			return fmt.Errorf("node %q (trojan) has no password", n.Name)
		}
	case "hysteria", "hysteria2":
		if n.Password == "" && n.UUID == "" {
			return fmt.Errorf("node %q (%s) has no auth", n.Name, n.Type)
		}
	case "tuic":
		if n.UUID == "" && n.Password == "" {
			return fmt.Errorf("node %q (tuic) has no uuid/password", n.Name)
		}
	}
	return nil
}

func (n Node) DedupeKey() string {
	cred := n.UUID
	if n.Password != "" {
		cred = n.Password
	}
	return strings.ToLower(fmt.Sprintf("%s|%s|%d|%s|%s", n.Type, n.Server, n.Port, cred, n.Cipher))
}

func (n Node) URI() string {
	if n.RawURI != "" && (n.Source == "uri" || n.Source == "base64") {
		return replaceURIFragment(n.RawURI, n.Name)
	}
	switch n.Type {
	case "ss":
		return n.ssURI()
	case "ssr":
		return n.ssrURI()
	case "vmess":
		return n.vmessURI()
	case "vless":
		return n.vlessURI()
	case "trojan":
		return n.trojanURI()
	case "hysteria":
		return n.hysteriaURI()
	case "hysteria2":
		return n.hysteria2URI()
	case "tuic":
		return n.tuicURI()
	case "socks5":
		return n.userPassURI("socks5")
	case "http":
		return n.userPassURI("http")
	default:
		return n.RawURI
	}
}

// escapeName percent-encodes a node name for a URI fragment. QueryEscape is
// used for its full escaping table, but spaces must be %20 rather than "+":
// many clients treat the fragment literally and display the plus sign.
func escapeName(name string) string {
	return strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
}

func (n Node) fragment() string {
	return escapeName(n.Name)
}

func replaceURIFragment(raw, name string) string {
	if i := strings.LastIndex(raw, "#"); i >= 0 {
		raw = raw[:i]
	}
	return raw + "#" + escapeName(name)
}

func hostPort(n Node) string {
	host := n.Server
	if strings.Contains(host, ":") {
		host = "[" + strings.Trim(host, "[]") + "]"
	}
	return host + ":" + strconv.Itoa(n.Port)
}

func (n Node) ssURI() string {
	userinfo := base64.RawURLEncoding.EncodeToString([]byte(n.Cipher + ":" + n.Password))
	u := "ss://" + userinfo + "@" + hostPort(n)
	var q url.Values
	if n.Plugin != "" {
		plugin := n.Plugin
		opts := n.PluginOpts
		if n.Plugin == "obfs" {
			// Clash calls this "obfs"; SIP002 calls it obfs-local.
			plugin = "obfs-local"
			mapped := map[string]string{}
			for k, v := range opts {
				switch k {
				case "mode":
					mapped["obfs"] = v
				case "host":
					mapped["obfs-host"] = v
				default:
					mapped[k] = v
				}
			}
			opts = mapped
		}
		if len(opts) > 0 {
			parts := []string{}
			for k, v := range opts {
				if v == "" {
					parts = append(parts, k)
				} else {
					parts = append(parts, k+"="+v)
				}
			}
			plugin += ";" + strings.Join(parts, ";")
		}
		q = url.Values{"plugin": []string{plugin}}
	}
	if q != nil {
		u += "?" + q.Encode()
	}
	return u + "#" + n.fragment()
}

func (n Node) ssrURI() string {
	// SSR links are base64url(server:port:protocol:method:obfs:base64(password)/?params)
	protocol := n.Network
	if protocol == "" {
		protocol = "origin"
	}
	obfs := n.Obfs
	if obfs == "" {
		obfs = "plain"
	}
	pass := base64.RawURLEncoding.EncodeToString([]byte(n.Password))
	head := fmt.Sprintf("%s:%d:%s:%s:%s:%s", n.Server, n.Port, protocol, n.Cipher, obfs, pass)
	params := url.Values{}
	params.Set("remarks", base64.RawURLEncoding.EncodeToString([]byte(n.Name)))
	if n.PluginOpts != nil {
		for k, v := range n.PluginOpts {
			params.Set(k, base64.RawURLEncoding.EncodeToString([]byte(v)))
		}
	}
	return "ssr://" + base64.RawURLEncoding.EncodeToString([]byte(head+"/?"+params.Encode()))
}

func (n Node) vmessURI() string {
	vm := map[string]any{
		"v":    "2",
		"ps":   n.Name,
		"add":  n.Server,
		"port": strconv.Itoa(n.Port),
		"id":   n.UUID,
		"aid":  strconv.Itoa(n.AlterID),
		"net":  defaultString(n.Network, "tcp"),
		"type": "none",
		"host": n.Host,
		"path": n.Path,
		"tls":  ternary(n.TLS, "tls", ""),
		"sni":  n.SNI,
		"scy":  defaultString(n.Security, "auto"),
	}
	if n.Fingerprint != "" {
		vm["fp"] = n.Fingerprint
	}
	if len(n.ALPN) > 0 {
		vm["alpn"] = strings.Join(n.ALPN, ",")
	}
	b, _ := jsonMarshal(vm)
	return "vmess://" + base64.StdEncoding.EncodeToString(b)
}

func (n Node) vlessURI() string {
	q := url.Values{}
	q.Set("encryption", "none")
	q.Set("type", defaultString(n.Network, "tcp"))
	if n.Security != "" {
		q.Set("security", n.Security)
	} else if n.TLS {
		q.Set("security", "tls")
	}
	if n.SNI != "" {
		q.Set("sni", n.SNI)
	}
	if n.Host != "" {
		q.Set("host", n.Host)
	}
	if n.Path != "" {
		q.Set("path", n.Path)
	}
	if n.ServiceName != "" {
		q.Set("serviceName", n.ServiceName)
	}
	if n.Flow != "" {
		q.Set("flow", n.Flow)
	}
	if n.PublicKey != "" {
		q.Set("pbk", n.PublicKey)
	}
	if n.ShortID != "" {
		q.Set("sid", n.ShortID)
	}
	if n.Fingerprint != "" {
		q.Set("fp", n.Fingerprint)
	}
	if n.SkipCertVerify {
		q.Set("allowInsecure", "1")
	}
	if len(n.ALPN) > 0 {
		q.Set("alpn", strings.Join(n.ALPN, ","))
	}
	return "vless://" + url.PathEscape(n.UUID) + "@" + hostPort(n) + "?" + q.Encode() + "#" + n.fragment()
}

func (n Node) trojanURI() string {
	q := url.Values{}
	q.Set("type", defaultString(n.Network, "tcp"))
	if n.SNI != "" {
		q.Set("sni", n.SNI)
	}
	if n.Host != "" {
		q.Set("host", n.Host)
	}
	if n.Path != "" {
		q.Set("path", n.Path)
	}
	if n.ServiceName != "" {
		q.Set("serviceName", n.ServiceName)
	}
	if n.SkipCertVerify {
		q.Set("allowInsecure", "1")
	}
	if n.Security == "reality" {
		q.Set("security", "reality")
		q.Set("pbk", n.PublicKey)
		q.Set("sid", n.ShortID)
		q.Set("fp", n.Fingerprint)
	}
	if len(n.ALPN) > 0 {
		q.Set("alpn", strings.Join(n.ALPN, ","))
	}
	return "trojan://" + url.QueryEscape(n.Password) + "@" + hostPort(n) + "?" + q.Encode() + "#" + n.fragment()
}

func (n Node) hysteriaURI() string {
	q := url.Values{}
	if n.Password != "" {
		q.Set("auth", n.Password)
	}
	if n.SNI != "" {
		q.Set("peer", n.SNI)
	}
	if n.UpMbps > 0 {
		q.Set("upmbps", strconv.Itoa(n.UpMbps))
	}
	if n.DownMbps > 0 {
		q.Set("downmbps", strconv.Itoa(n.DownMbps))
	}
	if n.Obfs != "" {
		q.Set("obfs", n.Obfs)
	}
	if n.ObfsPassword != "" {
		q.Set("obfsParam", n.ObfsPassword)
	}
	if n.SkipCertVerify {
		q.Set("insecure", "1")
	}
	if len(n.ALPN) > 0 {
		q.Set("alpn", strings.Join(n.ALPN, ","))
	}
	return "hysteria://" + hostPort(n) + "?" + q.Encode() + "#" + n.fragment()
}

func (n Node) hysteria2URI() string {
	q := url.Values{}
	if n.SNI != "" {
		q.Set("sni", n.SNI)
	}
	if n.SkipCertVerify {
		q.Set("insecure", "1")
	}
	if n.Obfs != "" {
		q.Set("obfs", n.Obfs)
	}
	if n.ObfsPassword != "" {
		q.Set("obfs-password", n.ObfsPassword)
	}
	if len(n.ALPN) > 0 {
		q.Set("alpn", strings.Join(n.ALPN, ","))
	}
	pass := n.Password
	if pass == "" {
		pass = n.UUID
	}
	return "hysteria2://" + url.QueryEscape(pass) + "@" + hostPort(n) + "?" + q.Encode() + "#" + n.fragment()
}

func (n Node) tuicURI() string {
	q := url.Values{}
	if n.SNI != "" {
		q.Set("sni", n.SNI)
	}
	if n.Congestion != "" {
		q.Set("congestion_control", n.Congestion)
	}
	if n.UDPRelayMode != "" {
		q.Set("udp_relay_mode", n.UDPRelayMode)
	}
	if n.SkipCertVerify {
		q.Set("allow_insecure", "1")
	}
	if len(n.ALPN) > 0 {
		q.Set("alpn", strings.Join(n.ALPN, ","))
	}
	user := n.UUID
	if user == "" {
		user = n.Password
	}
	return "tuic://" + url.PathEscape(user) + ":" + url.PathEscape(n.Password) + "@" + hostPort(n) + "?" + q.Encode() + "#" + n.fragment()
}

func (n Node) userPassURI(scheme string) string {
	auth := ""
	if n.Username != "" || n.Password != "" {
		auth = url.QueryEscape(n.Username) + ":" + url.QueryEscape(n.Password) + "@"
	}
	return scheme + "://" + auth + hostPort(n) + "#" + n.fragment()
}

func decodeBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	s = strings.TrimRight(s, "=")
	encodings := []*base64.Encoding{
		base64.RawURLEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.StdEncoding,
	}
	var lastErr error
	for _, enc := range encodings {
		b, err := enc.DecodeString(s)
		if err == nil {
			return b, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func encodeBase64(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

func defaultString(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func ternary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func queryInt(q url.Values, keys ...string) int {
	for _, k := range keys {
		if v := q.Get(k); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				return n
			}
		}
	}
	return 0
}

func queryBool(q url.Values, keys ...string) bool {
	for _, k := range keys {
		v := strings.ToLower(q.Get(k))
		if v == "1" || v == "true" || v == "yes" || v == "on" {
			return true
		}
	}
	return false
}
