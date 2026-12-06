package subscription

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Parser is the compile-time extension point. Add a parser package, implement
// this interface and register it in NewRegistry to support a new upstream
// format natively. Runtime formats use the JavaScript adapter instead.
type Parser interface {
	Name() string
	Parse(in ParseInput) ([]Node, error)
}

type Registry struct {
	parsers map[string]Parser
	order   []string
}

func NewRegistry() *Registry {
	r := &Registry{parsers: map[string]Parser{}}
	r.Register(&ClashParser{})
	r.Register(&URIListParser{})
	r.Register(&Base64Parser{})
	r.Register(&SingBoxParser{})
	r.Register(&V2RayParser{})
	r.Register(&SurgeParser{})
	r.Register(&SSDParser{})
	r.Register(&SIP008Parser{})
	return r
}

func (r *Registry) Register(p Parser) {
	name := strings.ToLower(p.Name())
	r.parsers[name] = p
	r.order = append(r.order, name)
	switch name {
	case "clash":
		r.parsers["clash-meta"] = p
		r.parsers["stash"] = p
		r.parsers["yaml"] = p
	case "base64":
		r.parsers["v2ray"] = p
		r.parsers["v2rayn"] = p
		r.parsers["v2rayng"] = p
		r.parsers["general"] = p
	case "uri":
		r.parsers["list"] = p
		r.parsers["plain"] = p
	case "singbox":
		r.parsers["sing-box"] = p
	case "surge":
		r.parsers["surfboard"] = p
	case "sip008":
		r.parsers["ssconf"] = p
	}
}

func (r *Registry) Has(format string) bool {
	_, ok := r.parsers[strings.ToLower(strings.TrimSpace(format))]
	return ok
}

// Parse parses one upstream body. format may be "auto", a built-in name, or
// "custom" with a JavaScript adapter script. The returned format is the
// detected/used parser name.
func (r *Registry) Parse(format string, adapterScript string, in ParseInput) ([]Node, string, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "auto"
	}
	body := cleanBody(in.Body)
	if len(body) == 0 {
		return nil, format, fmt.Errorf("upstream body is empty")
	}

	if format == "custom" || format == "js" {
		if strings.TrimSpace(adapterScript) == "" {
			return nil, "custom", fmt.Errorf("custom format requires an adapter script")
		}
		nodes, err := ParseCustomScript(adapterScript, in)
		return nodes, "custom", err
	}

	if format != "auto" {
		p, ok := r.parsers[format]
		if !ok {
			return nil, format, fmt.Errorf("unknown upstream format %q", format)
		}
		nodes, err := p.Parse(in)
		if err != nil {
			return nil, p.Name(), err
		}
		nodes, err = normalizeNodes(nodes, p.Name())
		return nodes, p.Name(), err
	}

	// Auto: content sniffing first, then a fallback sweep so slightly
	// non-standard files still have a chance.
	detected := DetectFormat(in)
	candidates := []string{}
	if detected != "" && detected != "auto" {
		candidates = append(candidates, detected)
	}
	for _, name := range []string{"clash", "base64", "uri", "singbox", "v2ray", "surge", "ssd", "sip008"} {
		if !contains(candidates, name) {
			candidates = append(candidates, name)
		}
	}
	var lastErr error
	for _, name := range candidates {
		p, ok := r.parsers[name]
		if !ok {
			continue
		}
		nodes, err := p.Parse(in)
		if err != nil {
			if lastErr == nil {
				lastErr = err
			}
			continue
		}
		nodes, err = normalizeNodes(nodes, p.Name())
		if err == nil && len(nodes) > 0 {
			return nodes, p.Name(), nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no supported proxies found in subscription")
	}
	return nil, detected, fmt.Errorf("auto detection failed: %w", lastErr)
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func normalizeNodes(nodes []Node, source string) ([]Node, error) {
	out := make([]Node, 0, len(nodes))
	var firstErr error
	for i := range nodes {
		n := nodes[i]
		if n.Source == "" {
			n.Source = source
		}
		if err := n.Normalize(); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, fmt.Errorf("no valid proxies found")
	}
	return out, nil
}

// DetectFormat inspects content without fully parsing it. It returns "auto"
// when it cannot decide.
func DetectFormat(in ParseInput) string {
	body := strings.TrimSpace(string(cleanBody(in.Body)))
	lower := strings.ToLower(body)
	ct := strings.ToLower(in.ContentType)

	if strings.HasPrefix(strings.ToLower(body), "ssd://") {
		return "ssd"
	}
	if strings.HasPrefix(body, "{") {
		var probe map[string]any
		if json.Unmarshal([]byte(body), &probe) == nil {
			if _, ok := probe["outbounds"]; !ok {
				if _, servers := probe["servers"]; servers {
					return "sip008"
				}
				if _, configs := probe["configs"]; configs {
					return "sip008"
				}
			}
			if _, ok := probe["outbounds"]; ok {
				if bs, err := json.Marshal(probe); err == nil {
					s := string(bs)
					if strings.Contains(s, `"type":"`) || strings.Contains(s, `"type": "`) {
						return "singbox"
					}
					if strings.Contains(s, `"protocol":`) || strings.Contains(s, `"protocol" :`) {
						return "v2ray"
					}
				}
				return "v2ray"
			}
			if _, ok := probe["proxies"]; ok {
				return "clash"
			}
		}
	}
	if strings.Contains(lower, "[proxy]") || strings.Contains(lower, "[general]") {
		return "surge"
	}
	if strings.Contains(lower, "proxies:") || strings.Contains(lower, "proxy-groups:") {
		return "clash"
	}
	if strings.HasPrefix(body, "- ") && strings.Contains(lower, "server:") {
		return "clash"
	}
	if looksLikeURIList(body) {
		return "uri"
	}
	if ct != "" && strings.Contains(ct, "json") {
		return "v2ray"
	}
	// Base64 is the most common opaque subscription format. Require the
	// decoded payload to look like a URI list so arbitrary base64 blobs do
	// not pass detection.
	if decoded, err := decodeBase64(body); err == nil {
		decodedText := strings.TrimSpace(string(decoded))
		if looksLikeURIList(decodedText) ||
			strings.Contains(strings.ToLower(decodedText), "proxies:") ||
			strings.Contains(strings.ToLower(decodedText), "[proxy]") ||
			strings.HasPrefix(decodedText, "{") {
			return "base64"
		}
	}
	if looksLikeURIList(string(body)) {
		return "uri"
	}
	return "auto"
}
