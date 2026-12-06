package subscription

import (
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type ClashParser struct{}

func (p *ClashParser) Name() string { return "clash" }

func (p *ClashParser) Parse(in ParseInput) ([]Node, error) {
	body := cleanBody(in.Body)
	var root any
	if err := yaml.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("parse Clash YAML: %w", err)
	}
	var proxies []any
	switch v := root.(type) {
	case map[string]any:
		if raw, ok := v["proxies"]; ok {
			proxies, _ = raw.([]any)
		}
	case []any:
		proxies = v
	}
	if len(proxies) == 0 {
		return nil, fmt.Errorf("Clash YAML has no proxies")
	}
	nodes := make([]Node, 0, len(proxies))
	for i, item := range proxies {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		n, err := parseClashProxy(m)
		if err != nil {
			continue
		}
		if n.Name == "" {
			n.Name = fmt.Sprintf("proxy-%d", i+1)
		}
		n.Raw = m
		n.Source = "clash"
		nodes = append(nodes, n)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("Clash YAML contains no parseable proxies")
	}
	return nodes, nil
}

func parseClashProxy(m map[string]any) (Node, error) {
	n := Node{
		Type:           normalizeType(asString(m["type"])),
		Name:           asString(m["name"]),
		Server:         asString(m["server"]),
		Port:           asInt(m["port"]),
		UUID:           asString(m["uuid"]),
		Password:       asString(m["password"]),
		Cipher:         asString(m["cipher"]),
		Username:       asString(m["username"]),
		AlterID:        asInt(m["alterId"]),
		Network:        asString(m["network"]),
		TLS:            asBool(m["tls"]),
		SNI:            first(asString(m["sni"]), asString(m["servername"]), asString(m["server-name"])),
		Flow:           asString(m["flow"]),
		SkipCertVerify: asBool(m["skip-cert-verify"]) || asBool(m["allow-insecure"]),
		UDP:            asBool(m["udp"]),
		Plugin:         asString(m["plugin"]),
		Obfs:           asString(m["obfs"]),
		ObfsPassword:   asString(m["obfs-password"]),
		Congestion:     asString(m["congestion-controller"]),
		UDPRelayMode:   asString(m["udp-relay-mode"]),
		Fingerprint:    asString(m["client-fingerprint"]),
	}
	if pluginOpts, ok := m["plugin-opts"].(map[string]any); ok {
		n.PluginOpts = map[string]string{}
		for k, v := range pluginOpts {
			n.PluginOpts[k] = fmt.Sprint(v)
		}
	}
	if alpn, ok := m["alpn"].([]any); ok {
		for _, a := range alpn {
			n.ALPN = append(n.ALPN, fmt.Sprint(a))
		}
	} else if alpn := asString(m["alpn"]); alpn != "" {
		for _, a := range strings.Split(alpn, ",") {
			if a = strings.TrimSpace(a); a != "" {
				n.ALPN = append(n.ALPN, a)
			}
		}
	}
	if ws, ok := m["ws-opts"].(map[string]any); ok {
		n.Network = "ws"
		if v := asString(ws["path"]); v != "" {
			n.Path = v
		}
		if h, ok := ws["headers"].(map[string]any); ok {
			n.Host = first(asString(h["Host"]), asString(h["host"]))
		}
	}
	if grpc, ok := m["grpc-opts"].(map[string]any); ok {
		n.Network = "grpc"
		n.ServiceName = asString(grpc["grpc-service-name"])
	}
	if h2, ok := m["h2-opts"].(map[string]any); ok {
		n.Network = "h2"
		n.Path = asString(h2["path"])
		if hosts, ok := h2["host"].([]any); ok && len(hosts) > 0 {
			n.Host = fmt.Sprint(hosts[0])
		}
	}
	if reality, ok := m["reality-opts"].(map[string]any); ok {
		n.Security = "reality"
		n.PublicKey = asString(reality["public-key"])
		n.ShortID = asString(reality["short-id"])
	}
	if sec := asString(m["security"]); sec != "" {
		if n.Security == "" {
			n.Security = sec
		}
		if sec == "tls" || sec == "reality" {
			n.TLS = true
		}
	}
	if n.Type == "vmess" {
		n.Security = first(asString(m["cipher"]), "auto")
		n.Cipher = ""
	}
	if up := asInt(m["up"]); up > 0 {
		n.UpMbps = up
	}
	if down := asInt(m["down"]); down > 0 {
		n.DownMbps = down
	}
	if n.Type == "hysteria2" && n.Network == "" {
		n.Network = ""
	}
	if n.Type == "tuic" {
		if n.UUID == "" {
			n.UUID = asString(m["uuid"])
		}
		if n.Password == "" {
			n.Password = asString(m["password"])
		}
	}
	if n.Type == "ss" && n.Cipher == "" {
		n.Cipher = asString(m["cipher"])
	}
	if n.Type == "wireguard" {
		n.Password = asString(m["private-key"])
	}
	// Preserve uncommon ports expressed as strings.
	if n.Port == 0 {
		if port := asString(m["port"]); port != "" {
			if v, err := strconv.Atoi(strings.TrimSpace(port)); err == nil {
				n.Port = v
			}
		}
	}
	return n, nil
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func asString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	default:
		return ""
	}
}

func asInt(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		fields := strings.Fields(t)
		if len(fields) > 0 {
			if n, err := strconv.Atoi(fields[0]); err == nil {
				return n
			}
		}
		if n, err := strconv.Atoi(t); err == nil {
			return n
		}
	}
	return 0
}

func asBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t == "true" || t == "1" || t == "yes"
	case int:
		return t != 0
	case float64:
		return t != 0
	}
	return false
}
