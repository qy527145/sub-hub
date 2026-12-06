package subscription

import (
	"fmt"
	"strconv"
	"strings"
)

type SurgeParser struct{}

func (p *SurgeParser) Name() string { return "surge" }

func (p *SurgeParser) Parse(in ParseInput) ([]Node, error) {
	body := strings.ReplaceAll(string(cleanBody(in.Body)), "\r\n", "\n")
	lines := strings.Split(body, "\n")
	inProxy := false
	var nodes []Node
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inProxy = strings.EqualFold(strings.TrimSpace(trimmed), "[Proxy]")
			continue
		}
		if !inProxy || trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if strings.Contains(strings.ToLower(trimmed), "load-balance") ||
			strings.Contains(strings.ToLower(trimmed), "url-test") {
			continue
		}
		name, rest, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		n, err := parseSurgeProxy(strings.TrimSpace(name), strings.TrimSpace(rest))
		if err != nil {
			continue
		}
		n.Source = "surge"
		nodes = append(nodes, n)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("Surge config has no [Proxy] entries")
	}
	return nodes, nil
}

func parseSurgeProxy(name, value string) (Node, error) {
	parts := splitCSV(value)
	if len(parts) < 3 {
		return Node{}, fmt.Errorf("invalid Surge proxy line")
	}
	n := Node{Name: name, Type: normalizeType(strings.TrimSpace(parts[0]))}
	n.Server = strings.TrimSpace(parts[1])
	port, err := strconv.Atoi(strings.TrimSpace(parts[2]))
	if err != nil {
		return Node{}, fmt.Errorf("invalid Surge port")
	}
	n.Port = port
	opts := map[string]string{}
	for _, part := range parts[3:] {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		opts[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if v := opts[k]; v != "" {
				return v
			}
		}
		return ""
	}
	boolOpt := func(keys ...string) bool {
		v := strings.ToLower(get(keys...))
		return v == "true" || v == "1" || v == "yes"
	}
	n.TLS = boolOpt("tls", "over-tls")
	n.SNI = get("sni", "peer", "server-name")
	n.SkipCertVerify = boolOpt("skip-cert-verify", "insecure")
	n.Fingerprint = get("server-cert-fingerprint", "tls-cert-sha256")
	n.Flow = get("flow")
	if ws := boolOpt("ws", "websocket"); ws {
		n.Network = "ws"
	}
	if v := get("ws-path", "path"); v != "" {
		n.Path = v
	}
	if v := get("ws-headers", "host"); v != "" {
		if k, val, ok := strings.Cut(v, ":"); ok && strings.EqualFold(k, "host") {
			n.Host = strings.TrimSpace(val)
		} else {
			n.Host = v
		}
	}
	if v := get("obfs"); v != "" {
		n.Obfs = v
	}
	if v := get("obfs-password"); v != "" {
		n.ObfsPassword = v
	}
	switch n.Type {
	case "ss":
		n.Cipher = get("encrypt-method", "method")
		n.Password = get("password")
	case "ssr":
		n.Cipher = get("encrypt-method", "method")
		n.Password = get("password")
		n.Obfs = get("obfs")
		if n.Network == "" {
			n.Network = get("protocol")
		}
	case "vmess":
		n.UUID = get("username", "uuid")
		n.Security = first(get("encrypt-method", "method"), "auto")
		n.AlterID = asInt(get("alter-id"))
	case "vless":
		n.UUID = get("username", "uuid")
		n.Flow = get("flow")
	case "trojan":
		n.Password = get("password")
	case "hysteria", "hysteria2":
		n.Password = get("password", "auth")
		n.UpMbps = asInt(get("upload-bandwidth", "up"))
		n.DownMbps = asInt(get("download-bandwidth", "down"))
	case "socks5", "http":
		n.Username = get("username")
		n.Password = get("password")
	}
	return n, nil
}

func splitCSV(s string) []string {
	var out []string
	var current strings.Builder
	quoted := false
	for _, r := range s {
		switch r {
		case '"':
			quoted = !quoted
		case ',':
			if quoted {
				current.WriteRune(r)
			} else {
				out = append(out, strings.TrimSpace(current.String()))
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	out = append(out, strings.TrimSpace(current.String()))
	return out
}
