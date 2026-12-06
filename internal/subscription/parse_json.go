package subscription

import (
	"encoding/json"
	"fmt"
	"strings"
)

type SingBoxParser struct{}

func (p *SingBoxParser) Name() string { return "singbox" }

func (p *SingBoxParser) Parse(in ParseInput) ([]Node, error) {
	body := cleanBody(in.Body)
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("parse sing-box JSON: %w", err)
	}
	var outbounds []any
	switch v := root.(type) {
	case map[string]any:
		outbounds, _ = v["outbounds"].([]any)
	case []any:
		outbounds = v
	}
	if len(outbounds) == 0 {
		return nil, fmt.Errorf("sing-box JSON has no outbounds")
	}
	var nodes []Node
	for _, item := range outbounds {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		outType := normalizeType(asString(m["type"]))
		switch outType {
		case "direct", "block", "dns", "selector", "urltest", "":
			continue
		}
		n, err := parseSingBoxOutbound(m)
		if err != nil {
			continue
		}
		n.Raw = m
		n.Source = "singbox"
		nodes = append(nodes, n)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("sing-box JSON has no proxy outbounds")
	}
	return nodes, nil
}

func parseSingBoxOutbound(m map[string]any) (Node, error) {
	n := Node{
		Type:         normalizeType(asString(m["type"])),
		Name:         asString(m["tag"]),
		Server:       asString(m["server"]),
		Port:         asInt(m["server_port"]),
		UUID:         asString(m["uuid"]),
		Password:     asString(m["password"]),
		Cipher:       asString(m["method"]),
		Username:     asString(m["username"]),
		AlterID:      asInt(m["alter_id"]),
		Flow:         asString(m["flow"]),
		Congestion:   asString(m["congestion_control"]),
		UDPRelayMode: asString(m["udp_relay_mode"]),
		Plugin:       asString(m["plugin"]),
	}
	if n.Type == "vmess" {
		n.Security = first(asString(m["security"]), "auto")
	}
	if n.Type == "hysteria" {
		if n.Password == "" {
			n.Password = asString(m["auth_str"])
		}
		n.UpMbps = asInt(m["up_mbps"])
		n.DownMbps = asInt(m["down_mbps"])
		if obfs, ok := m["obfs"].(string); ok {
			n.Obfs = obfs
		}
	}
	if n.Type == "hysteria2" {
		if obfs, ok := m["obfs"].(map[string]any); ok {
			n.Obfs = asString(obfs["type"])
			n.ObfsPassword = asString(obfs["password"])
		}
	}
	if n.Type == "tuic" {
		if n.UUID == "" {
			n.UUID = asString(m["uuid"])
		}
	}
	if pluginOpts := asString(m["plugin_opts"]); pluginOpts != "" {
		n.PluginOpts = parsePluginOptsString(pluginOpts)
	}
	if tls, ok := m["tls"].(map[string]any); ok && asBool(tls["enabled"]) {
		n.TLS = true
		n.SNI = asString(tls["server_name"])
		n.SkipCertVerify = asBool(tls["insecure"])
		if alpn, ok := tls["alpn"].([]any); ok {
			for _, a := range alpn {
				n.ALPN = append(n.ALPN, asString(a))
			}
		}
		if utls, ok := tls["utls"].(map[string]any); ok {
			n.Fingerprint = asString(utls["fingerprint"])
		}
		if reality, ok := tls["reality"].(map[string]any); ok && asBool(reality["enabled"]) {
			n.Security = "reality"
			n.PublicKey = asString(reality["public_key"])
			n.ShortID = asString(reality["short_id"])
		}
	}
	if transport, ok := m["transport"].(map[string]any); ok {
		n.Network = asString(transport["type"])
		switch n.Network {
		case "ws", "httpupgrade":
			n.Path = asString(transport["path"])
			if headers, ok := transport["headers"].(map[string]any); ok {
				n.Host = first(asString(headers["Host"]), asString(headers["host"]))
			}
		case "grpc":
			n.ServiceName = asString(transport["service_name"])
		case "http", "h2":
			n.Path = asString(transport["path"])
			if hosts, ok := transport["host"].([]any); ok && len(hosts) > 0 {
				n.Host = asString(hosts[0])
			}
		}
	}
	if n.Type == "wireguard" {
		n.Password = asString(m["private_key"])
		n.UUID = asString(m["public_key"])
		n.Server = asString(m["server"])
		n.Port = asInt(m["server_port"])
	}
	if n.Port == 0 {
		// Sing-box hysteria supports "server_ports" ranges; take the first
		// numeric value as a best effort.
		if ports, ok := m["server_ports"].([]any); ok && len(ports) > 0 {
			firstPort := strings.Split(asString(ports[0]), ":")[0]
			n.Port = asInt(firstPort)
		}
	}
	return n, nil
}

func parsePluginOptsString(s string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if ok {
			out[k] = v
		} else {
			out[k] = ""
		}
	}
	return out
}

type V2RayParser struct{}

func (p *V2RayParser) Name() string { return "v2ray" }

func (p *V2RayParser) Parse(in ParseInput) ([]Node, error) {
	body := cleanBody(in.Body)
	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("parse v2ray JSON: %w", err)
	}
	outbounds, _ := root["outbounds"].([]any)
	if len(outbounds) == 0 {
		return nil, fmt.Errorf("v2ray JSON has no outbounds")
	}
	var nodes []Node
	for _, item := range outbounds {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		protocol := normalizeType(asString(m["protocol"]))
		switch protocol {
		case "", "freedom", "blackhole", "dns":
			continue
		}
		n, err := parseV2RayOutbound(m)
		if err != nil {
			continue
		}
		n.Raw = m
		n.Source = "v2ray"
		nodes = append(nodes, n)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("v2ray JSON has no proxy outbounds")
	}
	return nodes, nil
}

func parseV2RayOutbound(m map[string]any) (Node, error) {
	n := Node{
		Type: normalizeType(asString(m["protocol"])),
		Name: asString(m["tag"]),
	}
	settings, _ := m["settings"].(map[string]any)
	switch n.Type {
	case "vmess", "vless":
		vnext, _ := settings["vnext"].([]any)
		if len(vnext) == 0 {
			return n, fmt.Errorf("missing vnext")
		}
		server, _ := vnext[0].(map[string]any)
		n.Server = asString(server["address"])
		n.Port = asInt(server["port"])
		users, _ := server["users"].([]any)
		if len(users) > 0 {
			user, _ := users[0].(map[string]any)
			n.UUID = asString(user["id"])
			n.AlterID = asInt(user["alterId"])
			if n.Type == "vmess" {
				n.Security = first(asString(user["security"]), "auto")
			}
			n.Flow = asString(user["flow"])
			if asString(user["encryption"]) != "" {
				n.Cipher = asString(user["encryption"])
			}
		}
	case "trojan":
		servers, _ := settings["servers"].([]any)
		if len(servers) == 0 {
			return n, fmt.Errorf("missing trojan servers")
		}
		server, _ := servers[0].(map[string]any)
		n.Server = asString(server["address"])
		n.Port = asInt(server["port"])
		n.Password = asString(server["password"])
	case "ss":
		servers, _ := settings["servers"].([]any)
		if len(servers) == 0 {
			return n, fmt.Errorf("missing shadowsocks servers")
		}
		server, _ := servers[0].(map[string]any)
		n.Server = asString(server["address"])
		n.Port = asInt(server["port"])
		n.Cipher = asString(server["method"])
		n.Password = asString(server["password"])
	case "socks5", "http":
		servers, _ := settings["servers"].([]any)
		if len(servers) == 0 {
			return n, fmt.Errorf("missing servers")
		}
		server, _ := servers[0].(map[string]any)
		n.Server = asString(server["address"])
		n.Port = asInt(server["port"])
		users, _ := server["users"].([]any)
		if len(users) > 0 {
			user, _ := users[0].(map[string]any)
			n.Username = first(asString(user["user"]), asString(user["username"]))
			n.Password = first(asString(user["pass"]), asString(user["password"]))
		}
	}
	applyV2RayStream(&n, m)
	return n, nil
}

func applyV2RayStream(n *Node, m map[string]any) {
	stream, _ := m["streamSettings"].(map[string]any)
	if stream == nil {
		return
	}
	n.Network = asString(stream["network"])
	security := asString(stream["security"])
	switch security {
	case "tls":
		n.TLS = true
		if tls, ok := stream["tlsSettings"].(map[string]any); ok {
			n.SNI = asString(tls["serverName"])
			n.SkipCertVerify = asBool(tls["allowInsecure"])
			n.Fingerprint = asString(tls["fingerprint"])
			if alpn, ok := tls["alpn"].([]any); ok {
				for _, a := range alpn {
					n.ALPN = append(n.ALPN, asString(a))
				}
			}
		}
	case "reality":
		n.TLS = true
		n.Security = "reality"
		if reality, ok := stream["realitySettings"].(map[string]any); ok {
			n.SNI = asString(reality["serverName"])
			n.PublicKey = asString(reality["publicKey"])
			n.ShortID = asString(reality["shortId"])
			n.Fingerprint = asString(reality["fingerprint"])
		}
	}
	switch n.Network {
	case "ws":
		if ws, ok := stream["wsSettings"].(map[string]any); ok {
			n.Path = asString(ws["path"])
			if headers, ok := ws["headers"].(map[string]any); ok {
				n.Host = asString(headers["Host"])
			}
		}
	case "grpc":
		if grpc, ok := stream["grpcSettings"].(map[string]any); ok {
			n.ServiceName = asString(grpc["serviceName"])
		}
	case "http", "h2":
		if h, ok := stream["httpSettings"].(map[string]any); ok {
			n.Path = asString(h["path"])
			if hosts, ok := h["host"].([]any); ok && len(hosts) > 0 {
				n.Host = asString(hosts[0])
			}
		}
	case "tcp":
		if tcp, ok := stream["tcpSettings"].(map[string]any); ok {
			if header, ok := tcp["header"].(map[string]any); ok {
				if request, ok := header["request"].(map[string]any); ok {
					if path, ok := request["path"].([]any); ok && len(path) > 0 {
						n.Path = asString(path[0])
					}
					if headers, ok := request["headers"].(map[string]any); ok {
						if host, ok := headers["Host"].([]any); ok && len(host) > 0 {
							n.Host = asString(host[0])
						}
					}
				}
			}
		}
	}
}
