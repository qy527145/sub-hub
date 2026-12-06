package subscription

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type FilterOptions struct {
	Include      string
	Exclude      string
	IncludeTypes []string
	ExcludeTypes []string
	Rename       []RenameRule
	Prefix       string
	Dedupe       bool
}

type RenameRule struct {
	Pattern     string `json:"pattern"`
	Replacement string `json:"replacement"`
}

func ApplyFilters(nodes []Node, opts FilterOptions) ([]Node, error) {
	var include, exclude *regexp.Regexp
	var err error
	if strings.TrimSpace(opts.Include) != "" {
		include, err = regexp.Compile(opts.Include)
		if err != nil {
			return nil, fmt.Errorf("invalid include regex: %w", err)
		}
	}
	if strings.TrimSpace(opts.Exclude) != "" {
		exclude, err = regexp.Compile(opts.Exclude)
		if err != nil {
			return nil, fmt.Errorf("invalid exclude regex: %w", err)
		}
	}
	includeTypes := map[string]bool{}
	for _, t := range opts.IncludeTypes {
		includeTypes[normalizeType(t)] = true
	}
	excludeTypes := map[string]bool{}
	for _, t := range opts.ExcludeTypes {
		excludeTypes[normalizeType(t)] = true
	}
	type renameRule struct {
		re   *regexp.Regexp
		repl string
	}
	var renames []renameRule
	for _, rule := range opts.Rename {
		if strings.TrimSpace(rule.Pattern) == "" {
			continue
		}
		re, err := regexp.Compile(rule.Pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid rename regex %q: %w", rule.Pattern, err)
		}
		renames = append(renames, renameRule{re: re, repl: rule.Replacement})
	}

	out := make([]Node, 0, len(nodes))
	seen := map[string]bool{}
	for _, n := range nodes {
		if include != nil && !include.MatchString(n.Name) {
			continue
		}
		if exclude != nil && exclude.MatchString(n.Name) {
			continue
		}
		if len(includeTypes) > 0 && !includeTypes[n.Type] {
			continue
		}
		if excludeTypes[n.Type] {
			continue
		}
		for _, r := range renames {
			n.Name = r.re.ReplaceAllString(n.Name, r.repl)
		}
		if opts.Prefix != "" {
			n.Name = opts.Prefix + n.Name
		}
		if opts.Dedupe && !n.Info {
			key := n.DedupeKey()
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		out = append(out, n)
	}
	EnsureUniqueNames(out)
	return out, nil
}

// EnsureUniqueNames makes proxy names safe for Clash and Surge, both of which
// address proxies by name.
func EnsureUniqueNames(nodes []Node) {
	used := map[string]bool{}
	for i := range nodes {
		base := strings.TrimSpace(nodes[i].Name)
		if base == "" {
			base = fmt.Sprintf("%s-%s:%d", nodes[i].Type, nodes[i].Server, nodes[i].Port)
		}
		name := base
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s #%d", base, n)
		}
		used[name] = true
		nodes[i].Name = name
	}
}

type RenderResult struct {
	Content     []byte
	ContentType string
	Extension   string
	Target      string
}

func Render(nodes []Node, profileName, target string) (*RenderResult, error) {
	target = normalizeTarget(target)
	switch target {
	case "clash":
		b, err := renderClash(nodes, profileName, false)
		if err != nil {
			return nil, err
		}
		return &RenderResult{Content: b, ContentType: "text/yaml; charset=utf-8", Extension: "yaml", Target: "clash"}, nil
	case "clash-provider":
		b, err := renderClash(nodes, profileName, true)
		if err != nil {
			return nil, err
		}
		return &RenderResult{Content: b, ContentType: "text/yaml; charset=utf-8", Extension: "yaml", Target: "clash-provider"}, nil
	case "singbox":
		b, err := renderSingBox(nodes, profileName)
		if err != nil {
			return nil, err
		}
		return &RenderResult{Content: b, ContentType: "application/json; charset=utf-8", Extension: "json", Target: "singbox"}, nil
	case "surge":
		b, err := renderSurge(nodes, profileName)
		if err != nil {
			return nil, err
		}
		return &RenderResult{Content: b, ContentType: "text/plain; charset=utf-8", Extension: "conf", Target: "surge"}, nil
	case "uri":
		lines := uriLines(nodes)
		if len(lines) == 0 {
			return nil, fmt.Errorf("no nodes can be represented as URIs")
		}
		return &RenderResult{Content: []byte(strings.Join(lines, "\n") + "\n"), ContentType: "text/plain; charset=utf-8", Extension: "txt", Target: "uri"}, nil
	case "base64", "v2ray":
		lines := uriLines(nodes)
		if len(lines) == 0 {
			return nil, fmt.Errorf("no nodes can be represented as URIs")
		}
		content := encodeBase64([]byte(strings.Join(lines, "\n") + "\n"))
		return &RenderResult{Content: []byte(content + "\n"), ContentType: "text/plain; charset=utf-8", Extension: "txt", Target: "base64"}, nil
	default:
		return nil, fmt.Errorf("unsupported output target %q", target)
	}
}

func normalizeTarget(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	switch t {
	case "", "auto":
		return ""
	case "clash-meta", "clashmeta", "stash", "yaml":
		return "clash"
	case "clash-provider", "provider":
		return "clash-provider"
	case "sing-box", "singbox":
		return "singbox"
	case "surfboard":
		return "surge"
	case "v2ray", "v2rayn", "v2rayng", "general", "list", "plain", "mixed":
		return "base64"
	default:
		return t
	}
}

// ResolveTarget applies the profile default and UA detection. requested (query
// parameter) wins, then an explicit profile target, then the UA.
func ResolveTarget(profileTarget, requested, userAgent string) string {
	if t := normalizeTarget(requested); t != "" {
		return t
	}
	if t := normalizeTarget(profileTarget); t != "" {
		return t
	}
	ua := strings.ToLower(userAgent)
	switch {
	case strings.Contains(ua, "clash"), strings.Contains(ua, "stash"), strings.Contains(ua, "meta"), strings.Contains(ua, "flclash"):
		return "clash"
	case strings.Contains(ua, "sing-box"), strings.Contains(ua, "singbox"), strings.Contains(ua, "sfa"), strings.Contains(ua, "sfi"), strings.Contains(ua, "sft"), strings.Contains(ua, "hiddify"):
		return "singbox"
	case strings.Contains(ua, "surge"), strings.Contains(ua, "surfboard"):
		return "surge"
	default:
		return "base64"
	}
}

func uriLines(nodes []Node) []string {
	lines := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if uri := n.URI(); uri != "" {
			lines = append(lines, uri)
		}
	}
	return lines
}

type clashGroup struct {
	Name      string   `yaml:"name"`
	Type      string   `yaml:"type"`
	URL       string   `yaml:"url,omitempty"`
	Interval  int      `yaml:"interval,omitempty"`
	Tolerance int      `yaml:"tolerance,omitempty"`
	Proxies   []string `yaml:"proxies"`
}

type clashConfig struct {
	MixedPort   int              `yaml:"mixed-port"`
	AllowLan    bool             `yaml:"allow-lan"`
	Mode        string           `yaml:"mode"`
	LogLevel    string           `yaml:"log-level"`
	Proxies     []map[string]any `yaml:"proxies"`
	ProxyGroups []clashGroup     `yaml:"proxy-groups,omitempty"`
	Rules       []string         `yaml:"rules,omitempty"`
}

func renderClash(nodes []Node, profileName string, providerOnly bool) ([]byte, error) {
	proxies := make([]map[string]any, 0, len(nodes))
	names := make([]string, 0, len(nodes))
	autoNames := make([]string, 0, len(nodes))
	for _, n := range nodes {
		m := clashProxy(n)
		if m == nil {
			continue
		}
		proxies = append(proxies, m)
		names = append(names, n.Name)
		if !n.Info {
			autoNames = append(autoNames, n.Name)
		}
	}
	if len(autoNames) == 0 {
		autoNames = names
	}
	if len(proxies) == 0 {
		return nil, fmt.Errorf("none of the selected nodes can be rendered for Clash")
	}
	if providerOnly {
		doc := map[string]any{"proxies": proxies}
		return yaml.Marshal(doc)
	}
	selectGroup := "节点选择"
	autoGroup := "自动选择"
	cfg := clashConfig{
		MixedPort: 7890,
		AllowLan:  false,
		Mode:      "rule",
		LogLevel:  "info",
		Proxies:   proxies,
		ProxyGroups: []clashGroup{
			{Name: selectGroup, Type: "select", Proxies: append([]string{autoGroup, "DIRECT"}, names...)},
			{Name: autoGroup, Type: "url-test", URL: "http://www.gstatic.com/generate_204", Interval: 300, Tolerance: 50, Proxies: autoNames},
		},
		Rules: []string{
			"DOMAIN-SUFFIX,local,DIRECT",
			"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
			"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
			"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
			"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
			"GEOIP,CN,DIRECT",
			"MATCH," + selectGroup,
		},
	}
	_ = profileName
	return yaml.Marshal(cfg)
}

func clashProxy(n Node) map[string]any {
	if n.Source == "clash" && len(n.Raw) > 0 {
		m := make(map[string]any, len(n.Raw))
		for k, v := range n.Raw {
			m[k] = v
		}
		m["name"] = n.Name
		return m
	}
	m := map[string]any{
		"name":   n.Name,
		"type":   n.Type,
		"server": n.Server,
		"port":   n.Port,
	}
	switch n.Type {
	case "ss":
		m["cipher"] = n.Cipher
		m["password"] = n.Password
		if n.Plugin != "" {
			m["plugin"] = n.Plugin
			if len(n.PluginOpts) > 0 {
				m["plugin-opts"] = n.PluginOpts
			}
		}
	case "ssr":
		m["cipher"] = n.Cipher
		m["password"] = n.Password
		m["protocol"] = defaultString(n.Network, "origin")
		m["obfs"] = defaultString(n.Obfs, "plain")
		if len(n.PluginOpts) > 0 {
			m["protocol-param"] = first(n.PluginOpts["protocol-param"], n.PluginOpts["protoparam"])
			m["obfs-param"] = first(n.PluginOpts["obfs-param"], n.PluginOpts["obfsparam"])
		}
	case "vmess":
		m["uuid"] = n.UUID
		m["alterId"] = n.AlterID
		m["cipher"] = defaultString(n.Security, "auto")
	case "vless":
		m["uuid"] = n.UUID
		if n.Flow != "" {
			m["flow"] = n.Flow
		}
	case "trojan":
		m["password"] = n.Password
	case "hysteria":
		m["auth-str"] = n.Password
		if n.UpMbps > 0 {
			m["up"] = fmt.Sprintf("%d Mbps", n.UpMbps)
		}
		if n.DownMbps > 0 {
			m["down"] = fmt.Sprintf("%d Mbps", n.DownMbps)
		}
		if n.Obfs != "" {
			m["obfs"] = n.Obfs
		}
	case "hysteria2":
		m["password"] = n.Password
		if n.Obfs != "" {
			m["obfs"] = n.Obfs
		}
		if n.ObfsPassword != "" {
			m["obfs-password"] = n.ObfsPassword
		}
	case "tuic":
		m["uuid"] = n.UUID
		m["password"] = n.Password
		if n.Congestion != "" {
			m["congestion-controller"] = n.Congestion
		}
		if n.UDPRelayMode != "" {
			m["udp-relay-mode"] = n.UDPRelayMode
		}
	case "socks5":
		if n.Username != "" {
			m["username"] = n.Username
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
	case "http":
		if n.Username != "" {
			m["username"] = n.Username
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
		if n.TLS {
			m["tls"] = true
		}
	case "wireguard":
		if n.Source == "wireguard" {
			m["private-key"] = n.Password
			m["public-key"] = n.UUID
		} else {
			return nil
		}
	default:
		return nil
	}
	if n.TLS && n.Type != "trojan" && n.Type != "hysteria" && n.Type != "hysteria2" && n.Type != "tuic" {
		m["tls"] = true
	}
	if n.SNI != "" {
		m["sni"] = n.SNI
	}
	if n.SkipCertVerify {
		m["skip-cert-verify"] = true
	}
	if n.Fingerprint != "" {
		m["client-fingerprint"] = n.Fingerprint
	}
	if len(n.ALPN) > 0 {
		m["alpn"] = n.ALPN
	}
	if n.Network != "" {
		m["network"] = n.Network
	}
	switch n.Network {
	case "ws":
		ws := map[string]any{"path": defaultString(n.Path, "/")}
		if n.Host != "" {
			ws["headers"] = map[string]any{"Host": n.Host}
		}
		m["ws-opts"] = ws
	case "grpc":
		m["grpc-opts"] = map[string]any{"grpc-service-name": n.ServiceName}
	case "h2", "http":
		h2 := map[string]any{}
		if n.Path != "" {
			h2["path"] = n.Path
		}
		if n.Host != "" {
			h2["host"] = []string{n.Host}
		}
		m["h2-opts"] = h2
	}
	if n.Security == "reality" {
		m["reality-opts"] = map[string]any{
			"public-key": n.PublicKey,
			"short-id":   n.ShortID,
		}
	}
	if n.UDP {
		m["udp"] = true
	}
	return m
}

func renderSingBox(nodes []Node, profileName string) ([]byte, error) {
	outbounds := make([]map[string]any, 0, len(nodes)+2)
	tags := make([]string, 0, len(nodes))
	defaultTag := ""
	for _, n := range nodes {
		var ob map[string]any
		if n.Source == "singbox" && len(n.Raw) > 0 {
			ob = cloneMap(n.Raw)
			ob["tag"] = n.Name
		} else {
			ob = singBoxOutbound(n)
		}
		if ob == nil {
			continue
		}
		outbounds = append(outbounds, ob)
		tags = append(tags, n.Name)
		if defaultTag == "" && !n.Info {
			defaultTag = n.Name
		}
	}
	if defaultTag == "" && len(tags) > 0 {
		defaultTag = tags[0]
	}
	if len(outbounds) == 0 {
		return nil, fmt.Errorf("none of the selected nodes can be rendered for sing-box")
	}
	selector := map[string]any{
		"type":      "selector",
		"tag":       "节点选择",
		"outbounds": append([]string{}, tags...),
		"default":   defaultTag,
	}
	direct := map[string]any{"type": "direct", "tag": "DIRECT"}
	outbounds = append(outbounds, selector, direct)
	doc := map[string]any{
		"outbounds": outbounds,
		"route": map[string]any{
			"final":                 "节点选择",
			"auto_detect_interface": true,
		},
	}
	_ = profileName
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func singBoxOutbound(n Node) map[string]any {
	m := map[string]any{
		"tag":         n.Name,
		"server":      n.Server,
		"server_port": n.Port,
	}
	tls := map[string]any{}
	if n.TLS {
		tls["enabled"] = true
	}
	switch n.Type {
	case "trojan", "hysteria", "hysteria2", "tuic":
		// These protocols are TLS-based even when the source format does not
		// spell it out (Clash trojan entries have no `tls:` key, for example).
		tls["enabled"] = true
	}
	if n.SNI != "" {
		tls["server_name"] = n.SNI
	}
	if n.SkipCertVerify {
		tls["insecure"] = true
	}
	if len(n.ALPN) > 0 {
		tls["alpn"] = n.ALPN
	}
	if n.Fingerprint != "" {
		tls["utls"] = map[string]any{"enabled": true, "fingerprint": n.Fingerprint}
	}
	if n.Security == "reality" {
		tls["reality"] = map[string]any{
			"enabled":    true,
			"public_key": n.PublicKey,
			"short_id":   n.ShortID,
		}
	}
	switch n.Type {
	case "ss":
		m["type"] = "shadowsocks"
		m["method"] = n.Cipher
		m["password"] = n.Password
		if n.Plugin != "" {
			if n.Plugin == "obfs" {
				m["plugin"] = "obfs-local"
				opts := map[string]string{}
				if v := n.PluginOpts["mode"]; v != "" {
					opts["obfs"] = v
				}
				if v := n.PluginOpts["host"]; v != "" {
					opts["obfs-host"] = v
				}
				for k, v := range n.PluginOpts {
					if k != "mode" && k != "host" {
						opts[k] = v
					}
				}
				if len(opts) > 0 {
					m["plugin_opts"] = pluginOptsString(opts)
				}
			} else {
				m["plugin"] = n.Plugin
				if len(n.PluginOpts) > 0 {
					m["plugin_opts"] = pluginOptsString(n.PluginOpts)
				}
			}
		}
	case "vmess":
		m["type"] = "vmess"
		m["uuid"] = n.UUID
		m["security"] = defaultString(n.Security, "auto")
		m["alter_id"] = n.AlterID
	case "vless":
		m["type"] = "vless"
		m["uuid"] = n.UUID
		if n.Flow != "" {
			m["flow"] = n.Flow
		}
	case "trojan":
		m["type"] = "trojan"
		m["password"] = n.Password
	case "hysteria":
		m["type"] = "hysteria"
		m["auth_str"] = n.Password
		if n.UpMbps > 0 {
			m["up_mbps"] = n.UpMbps
		}
		if n.DownMbps > 0 {
			m["down_mbps"] = n.DownMbps
		}
		if n.Obfs != "" {
			m["obfs"] = n.Obfs
		}
	case "hysteria2":
		m["type"] = "hysteria2"
		m["password"] = n.Password
		if n.Obfs != "" {
			m["obfs"] = map[string]any{"type": n.Obfs, "password": n.ObfsPassword}
		}
	case "tuic":
		m["type"] = "tuic"
		m["uuid"] = n.UUID
		m["password"] = n.Password
		if n.Congestion != "" {
			m["congestion_control"] = n.Congestion
		}
		if n.UDPRelayMode != "" {
			m["udp_relay_mode"] = n.UDPRelayMode
		}
	case "socks5":
		m["type"] = "socks"
		m["version"] = "5"
		if n.Username != "" {
			m["username"] = n.Username
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
	case "http":
		m["type"] = "http"
		if n.Username != "" {
			m["username"] = n.Username
		}
		if n.Password != "" {
			m["password"] = n.Password
		}
	default:
		return nil
	}
	if len(tls) > 0 {
		m["tls"] = tls
	}
	if transport := singBoxTransport(n); transport != nil {
		m["transport"] = transport
	}
	return m
}

func singBoxTransport(n Node) map[string]any {
	switch n.Network {
	case "ws":
		t := map[string]any{"type": "ws", "path": defaultString(n.Path, "/")}
		if n.Host != "" {
			t["headers"] = map[string]any{"Host": n.Host}
		}
		return t
	case "grpc":
		return map[string]any{"type": "grpc", "service_name": n.ServiceName}
	case "h2", "http":
		t := map[string]any{"type": "http", "path": defaultString(n.Path, "/")}
		if n.Host != "" {
			t["host"] = []string{n.Host}
		}
		return t
	case "httpupgrade":
		t := map[string]any{"type": "httpupgrade", "path": defaultString(n.Path, "/")}
		if n.Host != "" {
			t["host"] = n.Host
		}
		return t
	}
	return nil
}

func pluginOptsString(opts map[string]string) string {
	keys := make([]string, 0, len(opts))
	for k := range opts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if opts[k] == "" {
			parts = append(parts, k)
		} else {
			parts = append(parts, k+"="+opts[k])
		}
	}
	return strings.Join(parts, ";")
}

func renderSurge(nodes []Node, profileName string) ([]byte, error) {
	var lines []string
	names := make([]string, 0, len(nodes))
	autoNames := make([]string, 0, len(nodes))
	for _, n := range nodes {
		line := surgeProxy(n)
		if line == "" {
			continue
		}
		lines = append(lines, line)
		names = append(names, surgeName(n.Name))
		if !n.Info {
			autoNames = append(autoNames, surgeName(n.Name))
		}
	}
	if len(autoNames) == 0 {
		autoNames = names
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("none of the selected nodes can be rendered for Surge")
	}
	groupName := "Proxy"
	var b strings.Builder
	fmt.Fprintf(&b, "#!MANAGED-CONFIG %s\n\n", profileName)
	b.WriteString("[Proxy]\n")
	for _, line := range lines {
		b.WriteString(line)
		b.WriteString("\n")
	}
	b.WriteString("\n[Proxy Group]\n")
	b.WriteString(groupName + " = select, " + strings.Join(names, ", ") + ", DIRECT\n")
	b.WriteString("Auto = url-test, " + strings.Join(names, ", ") + ", url = http://www.gstatic.com/generate_204, interval = 300\n")
	b.WriteString("\n[Rule]\nFINAL," + groupName + "\n")
	return []byte(b.String()), nil
}

func surgeName(name string) string {
	name = strings.ReplaceAll(name, ",", "，")
	name = strings.ReplaceAll(name, "\n", " ")
	return strings.TrimSpace(name)
}

func surgeProxy(n Node) string {
	name := surgeName(n.Name)
	var parts []string
	switch n.Type {
	case "ss":
		parts = []string{name, "ss", n.Server, fmt.Sprint(n.Port), "encrypt-method=" + n.Cipher, "password=" + n.Password, "udp-relay=true"}
	case "vmess":
		parts = []string{name, "vmess", n.Server, fmt.Sprint(n.Port), "username=" + n.UUID, "encrypt-method=" + defaultString(n.Security, "auto")}
		if n.TLS {
			parts = append(parts, "tls=true")
		}
		if n.SNI != "" {
			parts = append(parts, "sni="+n.SNI)
		}
		if n.SkipCertVerify {
			parts = append(parts, "skip-cert-verify=true")
		}
		if n.Network == "ws" {
			parts = append(parts, "ws=true", "ws-path="+defaultString(n.Path, "/"))
			if n.Host != "" {
				parts = append(parts, "ws-headers=Host:"+n.Host)
			}
		}
	case "trojan":
		parts = []string{name, "trojan", n.Server, fmt.Sprint(n.Port), "password=" + n.Password}
		if n.SNI != "" {
			parts = append(parts, "sni="+n.SNI)
		}
		if n.SkipCertVerify {
			parts = append(parts, "skip-cert-verify=true")
		}
		if n.Network == "ws" {
			parts = append(parts, "ws=true", "ws-path="+defaultString(n.Path, "/"))
			if n.Host != "" {
				parts = append(parts, "ws-headers=Host:"+n.Host)
			}
		}
	case "hysteria2":
		parts = []string{name, "hysteria2", n.Server, fmt.Sprint(n.Port), "password=" + n.Password}
		if n.SNI != "" {
			parts = append(parts, "sni="+n.SNI)
		}
		if n.SkipCertVerify {
			parts = append(parts, "skip-cert-verify=true")
		}
	case "hysteria":
		parts = []string{name, "hysteria", n.Server, fmt.Sprint(n.Port), "auth=" + n.Password}
		if n.SNI != "" {
			parts = append(parts, "sni="+n.SNI)
		}
	case "tuic":
		parts = []string{name, "tuic", n.Server, fmt.Sprint(n.Port), "uuid=" + n.UUID, "password=" + n.Password}
		if n.SNI != "" {
			parts = append(parts, "sni="+n.SNI)
		}
	case "socks5":
		parts = []string{name, "socks5", n.Server, fmt.Sprint(n.Port)}
		if n.Username != "" {
			parts = append(parts, "username="+n.Username, "password="+n.Password)
		}
	case "http":
		parts = []string{name, "http", n.Server, fmt.Sprint(n.Port)}
		if n.Username != "" {
			parts = append(parts, "username="+n.Username, "password="+n.Password)
		}
		if n.TLS {
			parts = append(parts, "tls=true")
		}
	default:
		return ""
	}
	return strings.Join(parts, ", ")
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
