package subscription

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

const sampleClash = `port: 7890
proxies:
  - name: HK-01
    type: ss
    server: 203.0.113.10
    port: 443
    cipher: aes-128-gcm
    password: demo-pass
    udp: true
  - name: JP-WebSocket
    type: vmess
    server: 198.51.100.20
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    alterId: 0
    cipher: auto
    tls: true
    servername: example.com
    network: ws
    ws-opts:
      path: /ray
      headers:
        Host: example.com
  - name: Expire-Notice
    type: trojan
    server: 198.51.100.30
    port: 443
    password: trojan-pass
    sni: example.com
`

func TestClashParser(t *testing.T) {
	p := &ClashParser{}
	nodes, err := p.Parse(ParseInput{Body: []byte(sampleClash)})
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 3 {
		t.Fatalf("expected 3 nodes, got %d", len(nodes))
	}
	byName := map[string]Node{}
	for _, n := range nodes {
		byName[n.Name] = n
	}
	ws := byName["JP-WebSocket"]
	if ws.Network != "ws" || ws.Path != "/ray" || ws.Host != "example.com" || !ws.TLS || ws.SNI != "example.com" {
		t.Fatalf("unexpected vmess fields: %+v", ws)
	}
	trojan := byName["Expire-Notice"]
	if trojan.Password != "trojan-pass" || trojan.SNI != "example.com" {
		t.Fatalf("unexpected trojan fields: %+v", trojan)
	}
}

func TestParseURI(t *testing.T) {
	vmessJSON, _ := json.Marshal(map[string]string{
		"v": "2", "ps": "vmess-node", "add": "198.51.100.9", "port": "443",
		"id": "11111111-2222-3333-4444-555555555555", "aid": "0", "net": "ws",
		"path": "/ws", "host": "example.com", "tls": "tls", "sni": "example.com",
	})
	cases := []struct {
		name    string
		uri     string
		typ     string
		server  string
		port    int
		uuid    string
		pass    string
		network string
		tls     bool
		sni     string
	}{
		{"ss", "ss://YWVzLTEyOC1nY206cGFzcw@203.0.113.1:8388#SS", "ss", "203.0.113.1", 8388, "", "pass", "", false, ""},
		{"vmess", "vmess://" + base64.StdEncoding.EncodeToString(vmessJSON), "vmess", "198.51.100.9", 443, "11111111-2222-3333-4444-555555555555", "", "ws", true, "example.com"},
		{"vless", "vless://11111111-2222-3333-4444-555555555555@203.0.113.2:443?encryption=none&security=reality&sni=example.com&pbk=pubkey&sid=abcd&type=grpc&serviceName=svc&flow=xtls-rprx-vision#VLESS", "vless", "203.0.113.2", 443, "11111111-2222-3333-4444-555555555555", "", "grpc", true, "example.com"},
		{"trojan", "trojan://secret@203.0.113.3:443?sni=example.com&type=ws&path=%2Ftj&host=cdn.example.com#Trojan", "trojan", "203.0.113.3", 443, "", "secret", "ws", true, "example.com"},
		{"hysteria2", "hysteria2://hy-pass@203.0.113.4:8443?sni=example.com&insecure=1&obfs=salamander&obfs-password=ob#HY2", "hysteria2", "203.0.113.4", 8443, "", "hy-pass", "", false, "example.com"},
		{"tuic", "tuic://uuid-1:pass-1@203.0.113.5:443?sni=example.com&congestion_control=bbr&udp_relay_mode=native#TUIC", "tuic", "203.0.113.5", 443, "uuid-1", "pass-1", "", false, "example.com"},
	}
	for _, tc := range cases {
		n, err := parseURI(tc.uri)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if err := n.Normalize(); err != nil {
			t.Fatalf("%s normalize: %v", tc.name, err)
		}
		if n.Type != tc.typ || n.Server != tc.server || n.Port != tc.port {
			t.Fatalf("%s: got %s %s:%d", tc.name, n.Type, n.Server, n.Port)
		}
		if tc.uuid != "" && n.UUID != tc.uuid {
			t.Fatalf("%s: uuid %q", tc.name, n.UUID)
		}
		if tc.pass != "" && n.Password != tc.pass {
			t.Fatalf("%s: password %q", tc.name, n.Password)
		}
		if tc.network != "" && n.Network != tc.network {
			t.Fatalf("%s: network %q", tc.name, n.Network)
		}
		if tc.sni != "" && n.SNI != tc.sni {
			t.Fatalf("%s: sni %q", tc.name, n.SNI)
		}
	}
}

func TestBase64Subscription(t *testing.T) {
	plain := "ss://YWVzLTEyOC1nY206cGFzcw@203.0.113.1:8388#SS\n" +
		"trojan://secret@203.0.113.3:443?sni=example.com#Trojan\n"
	body := base64.StdEncoding.EncodeToString([]byte(plain))
	nodes, format, err := NewRegistry().Parse("auto", "", ParseInput{Body: []byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	if format != "base64" || len(nodes) != 2 {
		t.Fatalf("format=%s nodes=%d", format, len(nodes))
	}
}

func TestBase64WrappedClash(t *testing.T) {
	body := base64.StdEncoding.EncodeToString([]byte(sampleClash))
	nodes, format, err := NewRegistry().Parse("auto", "", ParseInput{Body: []byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	if format != "base64" || len(nodes) != 3 {
		t.Fatalf("format=%s nodes=%d", format, len(nodes))
	}
}

func TestDetectFormats(t *testing.T) {
	singbox := `{"outbounds":[{"type":"shadowsocks","tag":"ss","server":"1.2.3.4","server_port":8388,"method":"aes-128-gcm","password":"p"}]}`
	v2ray := `{"outbounds":[{"protocol":"vmess","tag":"v","settings":{"vnext":[{"address":"1.2.3.4","port":443,"users":[{"id":"11111111-2222-3333-4444-555555555555","alterId":0}]}]},"streamSettings":{"network":"ws","security":"tls","tlsSettings":{"serverName":"example.com"},"wsSettings":{"path":"/w","headers":{"Host":"example.com"}}}}]}`
	surge := "[Proxy]\nHK = ss, 1.2.3.4, 8388, encrypt-method=aes-128-gcm, password=p\n"
	tests := []struct {
		name   string
		body   string
		format string
	}{
		{"clash", sampleClash, "clash"},
		{"base64", base64.StdEncoding.EncodeToString([]byte("ss://YWVzLTEyOC1nY206cGFzcw@1.2.3.4:8388#SS")), "base64"},
		{"singbox", singbox, "singbox"},
		{"v2ray", v2ray, "v2ray"},
		{"surge", surge, "surge"},
	}
	for _, tc := range tests {
		nodes, format, err := NewRegistry().Parse("auto", "", ParseInput{Body: []byte(tc.body)})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if format != tc.format {
			t.Fatalf("%s: detected %q", tc.name, format)
		}
		if len(nodes) == 0 {
			t.Fatalf("%s: no nodes", tc.name)
		}
	}
}

func TestParseSingBoxAndV2Ray(t *testing.T) {
	singbox := `{"outbounds":[
	{"type":"vless","tag":"vless","server":"1.2.3.4","server_port":443,"uuid":"11111111-2222-3333-4444-555555555555","flow":"xtls-rprx-vision","tls":{"enabled":true,"server_name":"example.com","reality":{"enabled":true,"public_key":"pk","short_id":"sid"},"utls":{"enabled":true,"fingerprint":"chrome"}},"transport":{"type":"grpc","service_name":"svc"}},
	{"type":"direct","tag":"direct"}]}`
	nodes, err := (&SingBoxParser{}).Parse(ParseInput{Body: []byte(singbox)})
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node got %d", len(nodes))
	}
	if err := nodes[0].Normalize(); err != nil {
		t.Fatal(err)
	}
	if nodes[0].Security != "reality" || nodes[0].ServiceName != "svc" || nodes[0].Fingerprint != "chrome" {
		t.Fatalf("unexpected node: %+v", nodes[0])
	}

	v2ray := `{"outbounds":[{"protocol":"vmess","tag":"v2","settings":{"vnext":[{"address":"1.1.1.1","port":443,"users":[{"id":"11111111-2222-3333-4444-555555555555","alterId":0,"security":"auto"}]}]},"streamSettings":{"network":"ws","security":"tls","tlsSettings":{"serverName":"example.com"},"wsSettings":{"path":"/ws","headers":{"Host":"example.com"}}}}]}`
	nodes, err = (&V2RayParser{}).Parse(ParseInput{Body: []byte(v2ray)})
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].Path != "/ws" || nodes[0].Host != "example.com" || !nodes[0].TLS {
		t.Fatalf("unexpected v2ray node: %+v", nodes)
	}
}

func TestSSDAndSIP008(t *testing.T) {
	ssdJSON := `{"airport":"Demo","port":8388,"encryption":"aes-128-gcm","password":"p","servers":[{"server":"1.1.1.1","remarks":"SSD-1"}]}`
	ssd := "ssd://" + base64.StdEncoding.EncodeToString([]byte(ssdJSON))
	nodes, format, err := NewRegistry().Parse("auto", "", ParseInput{Body: []byte(ssd)})
	if err != nil {
		t.Fatal(err)
	}
	if format != "ssd" || len(nodes) != 1 || nodes[0].Password != "p" {
		t.Fatalf("unexpected ssd parse: format=%s nodes=%+v", format, nodes)
	}
	sip := `{"version":1,"servers":[{"remarks":"SIP-1","server":"2.2.2.2","server_port":8389,"method":"aes-128-gcm","password":"q"}]}`
	nodes, format, err = NewRegistry().Parse("auto", "", ParseInput{Body: []byte(sip)})
	if err != nil {
		t.Fatal(err)
	}
	if format != "sip008" || len(nodes) != 1 || nodes[0].Name != "SIP-1" {
		t.Fatalf("unexpected sip008 parse: format=%s nodes=%+v", format, nodes)
	}
}

func TestFiltersAndRender(t *testing.T) {
	nodes, err := (&ClashParser{}).Parse(ParseInput{Body: []byte(sampleClash)})
	if err != nil {
		t.Fatal(err)
	}
	filtered, err := ApplyFilters(nodes, FilterOptions{
		Include:      "HK|JP",
		Exclude:      "",
		Rename:       []RenameRule{{Pattern: "^JP-", Replacement: "日本 · "}},
		Prefix:       "",
		Dedupe:       true,
		IncludeTypes: []string{"vmess", "ss"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 2 {
		t.Fatalf("expected 2 filtered nodes, got %d", len(filtered))
	}
	if filtered[1].Name != "日本 · WebSocket" {
		t.Fatalf("rename failed: %q", filtered[1].Name)
	}

	rendered, err := Render(filtered, "test", "clash")
	if err != nil {
		t.Fatal(err)
	}
	text := string(rendered.Content)
	if !strings.Contains(text, "proxy-groups:") || !strings.Contains(text, "日本 · WebSocket") ||
		!strings.Contains(text, "节点选择") {
		t.Fatalf("unexpected clash output:\n%s", text)
	}
	if _, err := Render(filtered, "test", "singbox"); err != nil {
		t.Fatal(err)
	}
	base, err := Render(filtered, "test", "base64")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(base.Content)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(decoded), "ss://") || !strings.Contains(string(decoded), "vmess://") {
		t.Fatalf("unexpected base64 payload: %s", decoded)
	}
	if _, err := Render(filtered, "test", "surge"); err != nil {
		t.Fatal(err)
	}
}

func TestSingBoxRenderTLSImplied(t *testing.T) {
	nodes, err := (&ClashParser{}).Parse(ParseInput{Body: []byte(sampleClash)})
	if err != nil {
		t.Fatal(err)
	}
	filtered, err := ApplyFilters(nodes, FilterOptions{IncludeTypes: []string{"trojan"}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := Render(filtered, "test", "singbox")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(out.Content, &doc); err != nil {
		t.Fatal(err)
	}
	var trojan map[string]any
	for _, o := range doc.Outbounds {
		if o["type"] == "trojan" {
			trojan = o
		}
	}
	if trojan == nil {
		t.Fatal("trojan outbound missing")
	}
	tls, ok := trojan["tls"].(map[string]any)
	if !ok || tls["enabled"] != true {
		t.Fatalf("trojan TLS not enabled: %+v", trojan)
	}
}

func TestCustomAdapter(t *testing.T) {
	script := `
function parse(ctx) {
  const data = JSON.parse(ctx.body);
  return data.list.map(function (p) {
    return { type: ctx.kind || "ss", name: p.name, server: p.host, port: p.port, cipher: "aes-128-gcm", password: b64decode(p.pass) };
  });
}`
	body := `{"list":[{"name":"custom-1","host":"1.2.3.4","port":8388,"pass":"cGFzcw"}]}`
	nodes, err := ParseCustomScript(script, ParseInput{Body: []byte(body), ContentType: "application/json"})
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].Name != "custom-1" || nodes[0].Password != "pass" {
		t.Fatalf("unexpected custom nodes: %+v", nodes)
	}
	if _, err := ParseCustomScript("function parse(){throw new Error('boom')}", ParseInput{Body: []byte("{}")}); err == nil {
		t.Fatal("expected error")
	}
}

func TestURIFragmentRename(t *testing.T) {
	nodes, err := parseURIList("ss://YWVzLTEyOC1nY206cGFzcw@1.2.3.4:8388#OldName\n", "uri")
	if err != nil {
		t.Fatal(err)
	}
	filtered, err := ApplyFilters(nodes, FilterOptions{
		Rename: []RenameRule{{Pattern: "OldName", Replacement: "新名字"}},
		Dedupe: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := Render(filtered, "test", "base64")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out.Content)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(decoded), "%E6%96%B0%E5%90%8D%E5%AD%97") {
		t.Fatalf("URI fragment was not renamed: %s", decoded)
	}
	if strings.Contains(string(decoded), "#OldName") {
		t.Fatalf("old fragment leaked: %s", decoded)
	}
}

func TestURIFragmentKeepsSpaces(t *testing.T) {
	n := Node{Type: "trojan", Name: "HK 01", Server: "1.2.3.4", Port: 443, Password: "pass"}
	uri := n.URI()
	if !strings.Contains(uri, "#HK%2001") {
		t.Fatalf("space was not encoded as %%20: %s", uri)
	}
	if strings.Contains(uri, "HK+01") {
		t.Fatalf("space was encoded as plus: %s", uri)
	}
	if got := replaceURIFragment("ss://abc@1.2.3.4:8388#Old", "HK 01"); !strings.HasSuffix(got, "#HK%2001") {
		t.Fatalf("renamed fragment lost the space: %s", got)
	}
}

func TestDedupeKeepsInfoNodes(t *testing.T) {
	base := Node{Type: "ss", Server: "1.2.3.4", Port: 8388, Cipher: "aes-128-gcm", Password: "p"}
	real := base
	real.Name = "real-1"
	dup := base
	dup.Name = "real-dup"
	quota := base
	quota.Name = "剩余流量：1.00 GB"
	quota.Info = true
	expiry := base
	expiry.Name = "套餐到期：长期有效"
	expiry.Info = true

	out, err := ApplyFilters([]Node{real, dup, quota, expiry}, FilterOptions{Dedupe: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 {
		t.Fatalf("info nodes were deduped away: %+v", out)
	}
	names := []string{out[0].Name, out[1].Name, out[2].Name}
	if !strings.Contains(strings.Join(names, "|"), "剩余流量") || !strings.Contains(strings.Join(names, "|"), "套餐到期") {
		t.Fatalf("missing info nodes: %v", names)
	}
}

func TestUniqueNames(t *testing.T) {
	nodes := []Node{
		{Type: "ss", Name: "same", Server: "1.1.1.1", Port: 1, Cipher: "aes-128-gcm", Password: "a"},
		{Type: "ss", Name: "same", Server: "2.2.2.2", Port: 2, Cipher: "aes-128-gcm", Password: "b"},
		{Type: "ss", Name: "same", Server: "3.3.3.3", Port: 3, Cipher: "aes-128-gcm", Password: "c"},
	}
	EnsureUniqueNames(nodes)
	if nodes[0].Name != "same" || nodes[1].Name != "same #2" || nodes[2].Name != "same #3" {
		t.Fatalf("unexpected names: %q %q %q", nodes[0].Name, nodes[1].Name, nodes[2].Name)
	}
}
