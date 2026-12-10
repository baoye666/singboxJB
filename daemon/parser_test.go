package main

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/sagernet/sing-box/experimental/deprecated"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"
)

func validateGeneratedConfig(t *testing.T, raw []byte) {
	t.Helper()
	ctx := include.Context(service.ContextWith(context.Background(), deprecated.NewStderrManager(log.StdLogger())))
	if _, err := json.UnmarshalExtendedContext[option.Options](ctx, raw); err != nil {
		t.Fatalf("sing-box rejected generated config: %v\nconfig:\n%s", err, string(raw))
	}
}

func TestParseAllShareProtocolsAndGenerateConfigs(t *testing.T) {
	vmessJSON := `{"v":"2","ps":"VMess-WS","add":"vm.example.com","port":"443","id":"11111111-1111-1111-1111-111111111111","aid":"0","scy":"auto","net":"ws","type":"none","host":"cdn.example.com","path":"/ws","tls":"tls","sni":"vm.example.com","fp":"chrome"}`
	vmessURI := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON))
	ssURI := "ss://" + base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:secretpass")) + "@ss.example.com:8388#SS-Node"

	lines := strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@vless.example.com:443?security=reality&sni=www.apple.com&fp=ios&pbk=pubkey123&sid=abcd&flow=xtls-rprx-vision#VLESS-Reality",
		vmessURI,
		"trojan://pass123@trojan.example.com:443?sni=trojan.example.com&allowInsecure=1&type=grpc&serviceName=grpc#Trojan-gRPC",
		ssURI,
		"hysteria2://hy2pass@hy2.example.com:443?sni=hy2.example.com&obfs=salamander&obfs-password=obfspass&mport=10000-20000#HY2-Node",
		"tuic://11111111-1111-1111-1111-111111111111:tuicpass@tuic.example.com:443?congestion_control=bbr&udp_relay_mode=native&alpn=h3&sni=tuic.example.com#TUIC-Node",
		"naive+https://alice:bobpass@naive.example.com:443?sni=naive.example.com#Naive-HTTPS",
		"naive+quic://alice:bobpass@naiveq.example.com:443?sni=naiveq.example.com&quic_congestion_control=bbr#Naive-QUIC",
		"anytls://anypass@any.example.com:443?sni=any.example.com#AnyTLS-Node",
		"socks5://user1:pass1@socks.example.com:1080#Socks5-Node",
		"https://u1:p1@http.example.com:443?sni=http.example.com#HTTPS-Node",
	}, "\n")

	nodes, err := ParseImportContent(lines)
	if err != nil {
		t.Fatalf("ParseImportContent failed: %v", err)
	}
	if len(nodes) != 11 {
		t.Fatalf("expected 11 parsed nodes, got %d", len(nodes))
	}

	for _, n := range nodes {
		for _, mode := range []string{ModeRule, ModeGlobal} {
			cfg, err := BuildConfigJSON(mode, &n)
			if err != nil {
				t.Fatalf("BuildConfigJSON(%s, %s) failed: %v", mode, n.Name, err)
			}
			cfgStr := string(cfg)
			if !strings.Contains(cfgStr, "fdfe:dcba:9876::1/126") || !strings.Contains(cfgStr, `"ipv4_only"`) || !strings.Contains(cfgStr, `"type": "tcp"`) {
				t.Fatalf("expected dual-stack tun, ipv4_only dns, and tcp remote-dns in %s config", mode)
			}
			validateGeneratedConfig(t, cfg)
		}
	}

	// 验证 Base64 订阅整体解码
	b64Sub := base64.StdEncoding.EncodeToString([]byte(lines))
	subNodes, err := ParseImportContent(b64Sub)
	if err != nil || len(subNodes) != 11 {
		t.Fatalf("Base64 subscription parse failed: count=%d err=%v", len(subNodes), err)
	}
}

func TestParseClashYAMLWithNaive(t *testing.T) {
	yamlText := `
proxies:
  - name: "NaiveHK"
    type: naive
    server: hk.naive.example
    port: 443
    username: u1
    password: p1
    sni: hk.naive.example
  - name: "VLESS-WS"
    type: vless
    server: vl.example
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
    tls: true
    servername: vl.example
    network: ws
    ws-opts:
      path: /ws
      headers:
        Host: vl.example
`
	nodes, err := ParseImportContent(yamlText)
	if err != nil {
		t.Fatalf("ParseImportContent YAML failed: %v", err)
	}
	if len(nodes) != 2 || nodes[0].Type != "naive" || nodes[1].Type != "vless" {
		t.Fatalf("unexpected YAML nodes: %+v", nodes)
	}
	for _, n := range nodes {
		cfg, err := BuildConfigJSON(ModeRule, &n)
		if err != nil {
			t.Fatalf("BuildConfigJSON failed for %s: %v", n.Name, err)
		}
		validateGeneratedConfig(t, cfg)
	}
}
