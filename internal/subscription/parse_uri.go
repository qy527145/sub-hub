package subscription

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type URIListParser struct{}

func (p *URIListParser) Name() string { return "uri" }

func (p *URIListParser) Parse(in ParseInput) ([]Node, error) {
	return parseURIList(string(cleanBody(in.Body)), "uri")
}

type Base64Parser struct{}

func (p *Base64Parser) Name() string { return "base64" }

func (p *Base64Parser) Parse(in ParseInput) ([]Node, error) {
	raw := strings.TrimSpace(string(cleanBody(in.Body)))
	decoded, err := decodeBase64(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid base64 subscription: %w", err)
	}
	if !isText(decoded) {
		return nil, fmt.Errorf("base64 payload is not text")
	}
	inner := ParseInput{Body: decoded, ContentType: in.ContentType, URL: in.URL, Headers: in.Headers}
	// Occasionally an airport base64-wraps a Clash/sing-box/Surge document
	// instead of a URI list. Recurse once so those still work.
	switch DetectFormat(inner) {
	case "clash":
		return (&ClashParser{}).Parse(inner)
	case "singbox":
		return (&SingBoxParser{}).Parse(inner)
	case "v2ray":
		return (&V2RayParser{}).Parse(inner)
	case "surge":
		return (&SurgeParser{}).Parse(inner)
	}
	return parseURIList(string(decoded), "base64")
}

func parseURIList(body, source string) ([]Node, error) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var nodes []Node
	var firstErr error
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		n, err := parseURI(line)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		n.Source = source
		n.RawURI = line
		nodes = append(nodes, *n)
	}
	if len(nodes) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, fmt.Errorf("no proxy URIs found")
	}
	return nodes, nil
}

func parseURI(raw string) (*Node, error) {
	raw = strings.TrimSpace(raw)
	schemeEnd := strings.Index(raw, "://")
	if schemeEnd < 0 {
		return nil, fmt.Errorf("not a URI: %s", truncateForError(raw))
	}
	scheme := strings.ToLower(raw[:schemeEnd])
	rest := raw[schemeEnd+3:]
	base, name := splitFragment(rest)
	n := &Node{Name: name}
	var err error
	switch scheme {
	case "ss":
		err = parseSS(n, base)
	case "ssr":
		err = parseSSR(n, base)
	case "vmess":
		err = parseVMess(n, base)
	case "vless":
		err = parseVLESS(n, raw)
	case "trojan", "trojan-go":
		err = parseTrojan(n, raw)
	case "hysteria":
		err = parseHysteria(n, raw, false)
	case "hysteria2", "hy2":
		err = parseHysteria(n, raw, true)
	case "tuic":
		err = parseTUIC(n, raw)
	case "socks5", "socks":
		err = parseSimpleProxy(n, raw, "socks5")
	case "http", "https":
		err = parseSimpleProxy(n, raw, "http")
	default:
		return nil, fmt.Errorf("unsupported scheme %q", scheme)
	}
	if err != nil {
		return nil, err
	}
	return n, nil
}

func splitFragment(s string) (base, name string) {
	if i := strings.LastIndex(s, "#"); i >= 0 {
		name = unescape(s[i+1:])
		s = s[:i]
	}
	return s, name
}

func parseSS(n *Node, rest string) error {
	n.Type = "ss"
	query := ""
	if i := strings.Index(rest, "?"); i >= 0 {
		query = rest[i+1:]
		rest = rest[:i]
	}
	userinfo := ""
	hostport := rest
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		userinfo = rest[:i]
		hostport = rest[i+1:]
	}
	if userinfo == "" {
		// Legacy format: ss://base64(method:password@host:port)
		decoded, err := decodeBase64(rest)
		if err != nil {
			return fmt.Errorf("invalid ss link: %w", err)
		}
		full := string(decoded)
		if i := strings.LastIndex(full, "@"); i >= 0 {
			userinfo = full[:i]
			hostport = full[i+1:]
		} else {
			return fmt.Errorf("invalid ss link: missing userinfo")
		}
	}
	decodedUser, err := decodeBase64(userinfo)
	if err != nil || !strings.Contains(string(decodedUser), ":") {
		decodedUser = []byte(unescape(userinfo))
	}
	method, password, ok := strings.Cut(string(decodedUser), ":")
	if !ok {
		return fmt.Errorf("invalid ss credential")
	}
	n.Cipher = method
	n.Password = password
	host, port, err := splitHostPort(hostport)
	if err != nil {
		return err
	}
	n.Server, n.Port = host, port
	if query != "" {
		q, err := url.ParseQuery(query)
		if err == nil {
			if plugin := q.Get("plugin"); plugin != "" {
				applySSPlugin(n, plugin)
			}
		}
	}
	return nil
}

func applySSPlugin(n *Node, plugin string) {
	parts := strings.Split(plugin, ";")
	n.Plugin = parts[0]
	opts := map[string]string{}
	for _, part := range parts[1:] {
		k, v, ok := strings.Cut(part, "=")
		if ok {
			opts[k] = v
		} else if part != "" {
			opts[part] = ""
		}
	}
	if len(opts) > 0 {
		n.PluginOpts = opts
	}
	switch n.Plugin {
	case "obfs-local", "simple-obfs":
		n.Plugin = "obfs"
		if n.PluginOpts == nil {
			n.PluginOpts = map[string]string{}
		}
		if v, ok := n.PluginOpts["obfs"]; ok {
			n.PluginOpts["mode"] = v
			delete(n.PluginOpts, "obfs")
		}
		if v, ok := n.PluginOpts["obfs-host"]; ok {
			n.PluginOpts["host"] = v
			delete(n.PluginOpts, "obfs-host")
		}
	}
}

func parseSSR(n *Node, rest string) error {
	n.Type = "ssr"
	decoded, err := decodeBase64(rest)
	if err != nil {
		return fmt.Errorf("invalid ssr link: %w", err)
	}
	full := string(decoded)
	head, paramsRaw, _ := strings.Cut(full, "/?")
	parts := strings.SplitN(head, ":", 6)
	if len(parts) != 6 {
		return fmt.Errorf("invalid ssr payload")
	}
	host, port := parts[0], parts[1]
	n.Server = host
	if v, err := strconv.Atoi(port); err == nil {
		n.Port = v
	}
	n.Network = parts[2]
	n.Cipher = parts[3]
	n.Obfs = parts[4]
	if pass, err := decodeBase64(parts[5]); err == nil {
		n.Password = string(pass)
	}
	if paramsRaw != "" {
		q, _ := url.ParseQuery(paramsRaw)
		if remarks := q.Get("remarks"); remarks != "" {
			if v, err := decodeBase64(remarks); err == nil {
				n.Name = string(v)
			}
		}
		opts := map[string]string{}
		for k, vals := range q {
			if k == "remarks" || len(vals) == 0 {
				continue
			}
			if v, err := decodeBase64(vals[0]); err == nil {
				opts[k] = string(v)
			}
		}
		if len(opts) > 0 {
			n.PluginOpts = opts
		}
	}
	return nil
}

func parseVMess(n *Node, rest string) error {
	n.Type = "vmess"
	decoded, err := decodeBase64(rest)
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(decoded)), "{") {
		// Newer "vmess://uuid@host:port?..." form.
		if err2 := parseURLStyleVMess(n, "vmess://"+rest); err2 == nil {
			return nil
		}
		return fmt.Errorf("invalid vmess link")
	}
	var m map[string]any
	if err := json.Unmarshal(decoded, &m); err != nil {
		return fmt.Errorf("invalid vmess JSON: %w", err)
	}
	n.Name = asString(m["ps"])
	n.Server = asString(m["add"])
	n.Port = asInt(m["port"])
	n.UUID = asString(m["id"])
	n.AlterID = asInt(m["aid"])
	n.Network = asString(m["net"])
	n.Security = first(asString(m["scy"]), "auto")
	n.Host = asString(m["host"])
	n.Path = asString(m["path"])
	n.SNI = asString(m["sni"])
	n.Fingerprint = asString(m["fp"])
	if tls := strings.ToLower(asString(m["tls"])); tls == "tls" || tls == "reality" {
		n.TLS = true
	}
	if alpn := asString(m["alpn"]); alpn != "" {
		n.ALPN = strings.Split(alpn, ",")
	}
	if n.Network == "grpc" && n.ServiceName == "" {
		n.ServiceName = n.Path
	}
	return nil
}

func parseURLStyleVMess(n *Node, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	n.UUID = u.User.Username()
	if pass, ok := u.User.Password(); ok && n.UUID == "" {
		n.UUID = pass
	}
	host, port, err := splitHostPort(u.Host)
	if err != nil {
		return err
	}
	n.Server, n.Port = host, port
	q := u.Query()
	n.Network = first(q.Get("type"), "tcp")
	n.Security = first(q.Get("encryption"), q.Get("scy"), "auto")
	if q.Get("security") == "tls" || q.Get("tls") == "tls" {
		n.TLS = true
	}
	n.SNI = q.Get("sni")
	n.Host = q.Get("host")
	n.Path = q.Get("path")
	if n.Name == "" {
		n.Name = u.Fragment
	}
	return nil
}

func parseVLESS(n *Node, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid vless link: %w", err)
	}
	n.Type = "vless"
	n.UUID = u.User.Username()
	host, port, err := splitHostPort(u.Host)
	if err != nil {
		return err
	}
	n.Server, n.Port = host, port
	q := u.Query()
	n.Network = first(q.Get("type"), "tcp")
	n.Security = q.Get("security")
	n.TLS = n.Security == "tls" || n.Security == "reality"
	n.SNI = q.Get("sni")
	n.Host = q.Get("host")
	n.Path = q.Get("path")
	n.ServiceName = q.Get("serviceName")
	n.Flow = q.Get("flow")
	n.PublicKey = q.Get("pbk")
	n.ShortID = q.Get("sid")
	n.Fingerprint = q.Get("fp")
	n.SkipCertVerify = queryBool(q, "allowInsecure", "insecure")
	if alpn := q.Get("alpn"); alpn != "" {
		n.ALPN = strings.Split(alpn, ",")
	}
	if n.Name == "" {
		n.Name = u.Fragment
	}
	return nil
}

func parseTrojan(n *Node, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid trojan link: %w", err)
	}
	n.Type = "trojan"
	if u.User != nil {
		n.Password = u.User.Username()
	}
	host, port, err := splitHostPort(u.Host)
	if err != nil {
		return err
	}
	n.Server, n.Port = host, port
	q := u.Query()
	n.Network = first(q.Get("type"), "tcp")
	n.SNI = first(q.Get("sni"), q.Get("peer"))
	n.Host = q.Get("host")
	n.Path = q.Get("path")
	n.ServiceName = q.Get("serviceName")
	n.Flow = q.Get("flow")
	n.Security = q.Get("security")
	n.TLS = n.Security != "none"
	n.PublicKey = q.Get("pbk")
	n.ShortID = q.Get("sid")
	n.Fingerprint = q.Get("fp")
	n.SkipCertVerify = queryBool(q, "allowInsecure", "insecure")
	if alpn := q.Get("alpn"); alpn != "" {
		n.ALPN = strings.Split(alpn, ",")
	}
	if n.Name == "" {
		n.Name = u.Fragment
	}
	return nil
}

func parseHysteria(n *Node, raw string, v2 bool) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid hysteria link: %w", err)
	}
	if v2 {
		n.Type = "hysteria2"
	} else {
		n.Type = "hysteria"
	}
	if u.User != nil {
		n.Password = u.User.Username()
	}
	host, port, err := splitHostPort(u.Host)
	if err != nil {
		return err
	}
	n.Server, n.Port = host, port
	q := u.Query()
	n.SNI = first(q.Get("sni"), q.Get("peer"))
	n.Obfs = q.Get("obfs")
	n.ObfsPassword = first(q.Get("obfs-password"), q.Get("obfsParam"))
	n.SkipCertVerify = queryBool(q, "insecure", "allowInsecure")
	n.UpMbps = queryInt(q, "upmbps", "up")
	n.DownMbps = queryInt(q, "downmbps", "down")
	if n.Password == "" {
		n.Password = q.Get("auth")
	}
	if alpn := q.Get("alpn"); alpn != "" {
		n.ALPN = strings.Split(alpn, ",")
	}
	if n.Name == "" {
		n.Name = u.Fragment
	}
	return nil
}

func parseTUIC(n *Node, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid tuic link: %w", err)
	}
	n.Type = "tuic"
	if u.User != nil {
		n.UUID = u.User.Username()
		n.Password, _ = u.User.Password()
	}
	host, port, err := splitHostPort(u.Host)
	if err != nil {
		return err
	}
	n.Server, n.Port = host, port
	q := u.Query()
	n.SNI = q.Get("sni")
	n.Congestion = q.Get("congestion_control")
	n.UDPRelayMode = q.Get("udp_relay_mode")
	n.SkipCertVerify = queryBool(q, "allow_insecure", "insecure")
	if alpn := q.Get("alpn"); alpn != "" {
		n.ALPN = strings.Split(alpn, ",")
	}
	if n.Name == "" {
		n.Name = u.Fragment
	}
	return nil
}

func parseSimpleProxy(n *Node, raw, kind string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid %s link: %w", kind, err)
	}
	n.Type = kind
	if u.User != nil {
		n.Username = u.User.Username()
		n.Password, _ = u.User.Password()
	}
	host, port, err := splitHostPort(u.Host)
	if err != nil {
		return err
	}
	n.Server, n.Port = host, port
	if n.Name == "" {
		n.Name = u.Fragment
	}
	if kind == "http" && strings.EqualFold(u.Scheme, "https") {
		n.TLS = true
	}
	return nil
}

func splitHostPort(raw string) (string, int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", 0, fmt.Errorf("empty host:port")
	}
	if strings.HasPrefix(raw, "[") {
		end := strings.Index(raw, "]")
		if end < 0 {
			return "", 0, fmt.Errorf("invalid IPv6 host")
		}
		host := raw[1:end]
		rest := strings.TrimPrefix(raw[end+1:], ":")
		port, err := strconv.Atoi(strings.Split(rest, "/")[0])
		if err != nil {
			return "", 0, fmt.Errorf("invalid port")
		}
		return host, port, nil
	}
	// Drop any path suffix before finding the port.
	raw = strings.Split(raw, "/")[0]
	i := strings.LastIndex(raw, ":")
	if i < 0 {
		return "", 0, fmt.Errorf("missing port in %q", raw)
	}
	host := strings.TrimSpace(raw[:i])
	port, err := strconv.Atoi(strings.TrimSpace(raw[i+1:]))
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, fmt.Errorf("invalid port in %q", raw)
	}
	return host, port, nil
}

func unescape(s string) string {
	if v, err := url.QueryUnescape(s); err == nil {
		return v
	}
	return s
}

func truncateForError(s string) string {
	if len(s) > 80 {
		return s[:80] + "…"
	}
	return s
}
