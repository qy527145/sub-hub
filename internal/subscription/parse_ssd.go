package subscription

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SSDParser supports the shadowsocksd (`ssd://`) subscription format used by
// some SS panels. It is also common for "airport" subscriptions to wrap a
// SIP008 document; SIP008Parser handles that.
type SSDParser struct{}

func (p *SSDParser) Name() string { return "ssd" }

type ssdServer struct {
	ID         json.RawMessage `json:"id"`
	Server     string          `json:"server"`
	Port       any             `json:"port"`
	Encryption string          `json:"encryption"`
	Password   string          `json:"password"`
	Remarks    string          `json:"remarks"`
	Name       string          `json:"name"`
	Ratio      any             `json:"ratio"`
}

func (p *SSDParser) Parse(in ParseInput) ([]Node, error) {
	body := strings.TrimSpace(string(cleanBody(in.Body)))
	body = strings.TrimPrefix(body, "ssd://")
	decoded, err := decodeBase64(body)
	if err != nil {
		return nil, fmt.Errorf("invalid ssd payload: %w", err)
	}
	var root struct {
		Airport    string      `json:"airport"`
		Port       any         `json:"port"`
		Encryption string      `json:"encryption"`
		Password   string      `json:"password"`
		Servers    []ssdServer `json:"servers"`
	}
	if err := json.Unmarshal(decoded, &root); err != nil {
		return nil, fmt.Errorf("invalid ssd JSON: %w", err)
	}
	nodes := make([]Node, 0, len(root.Servers))
	for i, s := range root.Servers {
		port := asInt(s.Port)
		if port == 0 {
			port = asInt(root.Port)
		}
		name := first(s.Remarks, s.Name)
		if name == "" {
			name = fmt.Sprintf("%s-%d", root.Airport, i+1)
		}
		cipher := first(s.Encryption, root.Encryption)
		password := first(s.Password, root.Password)
		n := Node{
			Type: "ss", Name: name, Server: s.Server, Port: port,
			Cipher: cipher, Password: password, Source: "ssd",
		}
		if err := n.Normalize(); err != nil {
			continue
		}
		nodes = append(nodes, n)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("ssd subscription has no usable servers")
	}
	return nodes, nil
}

type SIP008Parser struct{}

func (p *SIP008Parser) Name() string { return "sip008" }

type sip008Server struct {
	ID         json.RawMessage `json:"id"`
	Remarks    string          `json:"remarks"`
	Name       string          `json:"name"`
	Server     string          `json:"server"`
	ServerPort any             `json:"server_port"`
	Port       any             `json:"port"`
	Method     string          `json:"method"`
	Password   string          `json:"password"`
}

func (p *SIP008Parser) Parse(in ParseInput) ([]Node, error) {
	body := cleanBody(in.Body)
	var root struct {
		Version int            `json:"version"`
		Servers []sip008Server `json:"servers"`
		Configs []sip008Server `json:"configs"`
	}
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("invalid SIP008 JSON: %w", err)
	}
	servers := root.Servers
	if len(servers) == 0 {
		servers = root.Configs
	}
	nodes := make([]Node, 0, len(servers))
	for i, s := range servers {
		port := asInt(s.ServerPort)
		if port == 0 {
			port = asInt(s.Port)
		}
		name := first(s.Remarks, s.Name)
		if name == "" {
			name = fmt.Sprintf("ss-%d", i+1)
		}
		n := Node{
			Type: "ss", Name: name, Server: s.Server, Port: port,
			Cipher: s.Method, Password: s.Password, Source: "sip008",
		}
		if err := n.Normalize(); err != nil {
			continue
		}
		nodes = append(nodes, n)
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("SIP008 document has no usable servers")
	}
	return nodes, nil
}
