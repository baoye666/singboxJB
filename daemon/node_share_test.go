package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
)

type shareCase struct {
	typ    string
	scheme string
	fields map[string]any
}

func shareCaseNode(t *testing.T, c shareCase, name, server string) Node {
	t.Helper()
	if server == "" {
		server = c.typ + ".example.com"
	}
	node, err := manualNodeFromInput(ManualNodeInput{
		Type: c.typ, Name: name, Server: server, Fields: c.fields,
	})
	if err != nil {
		t.Fatalf("build manual node %s failed: %v", c.typ, err)
	}
	node.ID = "node_share_" + c.typ
	return node
}

func assertOutboundEquivalent(t *testing.T, want, got []byte) {
	t.Helper()
	var w, g any
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatalf("unmarshal want outbound failed: %v", err)
	}
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("unmarshal got outbound failed: %v", err)
	}
	if !canonicalJSONEqual(canonicalJSONValue(w), canonicalJSONValue(g)) {
		t.Fatalf("outbound mismatch: want=%s got=%s", string(want), string(got))
	}
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func TestBuildNodeShareURIRoundTripForAllProtocols(t *testing.T) {
	cases := []shareCase{
		{
			typ: "vless", scheme: "vless://",
			fields: map[string]any{
				"uuid": "11111111-1111-1111-1111-111111111111", "tls_mode": "tls", "tls_sni": "vless.example.com",
				"tls_alpn": "h2,http/1.1", "tls_fingerprint": "chrome",
				"transport_type": "ws", "transport_path": "/ws", "transport_host": "cdn.example.com",
			},
		},
		{
			typ: "vmess", scheme: "vmess://",
			fields: map[string]any{
				"uuid": "22222222-2222-2222-2222-222222222222", "tls_mode": "tls", "tls_sni": "vmess.example.com",
				"transport_type": "ws", "transport_path": "/ws", "transport_host": "cdn.example.com",
			},
		},
		{
			typ: "trojan", scheme: "trojan://",
			fields: map[string]any{
				"password": "p@ss:word/#?", "tls_mode": "tls", "tls_sni": "trojan.example.com",
				"transport_type": "grpc", "transport_service_name": "grpcsvc",
			},
		},
		{
			typ: "shadowsocks", scheme: "ss://",
			fields: map[string]any{
				"method": "aes-256-gcm", "password": "ss-pass",
				"plugin": "obfs-local", "plugin_opts": "obfs=http;obfs-host=example.com",
			},
		},
		{
			typ: "hysteria2", scheme: "hysteria2://",
			fields: map[string]any{
				"password": "hy2-pass", "tls_sni": "hy2.example.com", "tls_alpn": "h3",
				"obfs_type": "salamander", "obfs_password": "obfs-pass", "server_ports": "443,10000-20000",
			},
		},
		{
			typ: "tuic", scheme: "tuic://",
			fields: map[string]any{
				"uuid": "33333333-3333-3333-3333-333333333333", "password": "tuic-pass",
				"tls_sni": "tuic.example.com", "tls_alpn": "h3", "zero_rtt_handshake": true,
			},
		},
		{
			typ: "naive", scheme: "naive+https://",
			fields: map[string]any{
				"username": "naive-user", "password": "p@ss:word", "tls_sni": "naive.example.com",
			},
		},
		{
			typ: "anytls", scheme: "anytls://",
			fields: map[string]any{
				"password": "p@ss:word", "tls_sni": "anytls.example.com",
				"tls_insecure": true, "tls_alpn": "h2,http/1.1", "tls_fingerprint": "firefox",
			},
		},
		{
			typ: "socks", scheme: "socks5://",
			fields: map[string]any{"username": "sock-user", "password": "p@ss:word"},
		},
		{
			typ: "http", scheme: "https://",
			fields: map[string]any{
				"username": "http-user", "password": "p@ss:word",
				"tls_mode": "tls", "tls_sni": "http.example.com", "tls_insecure": true,
			},
		},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		seen[c.typ] = true
		t.Run(c.typ, func(t *testing.T) {
			node := shareCaseNode(t, c, "节点 "+c.typ+" A #1", "")
			res, err := BuildNodeShare(node)
			if err != nil {
				t.Fatalf("BuildNodeShare failed: %v", err)
			}
			if res.Format != nodeShareFormatURI {
				t.Fatalf("expected URI format, got %s (fallback_fields=%v)", res.Format, res.FallbackFields)
			}
			if len(res.FallbackFields) != 0 {
				t.Fatalf("URI share should have no fallback fields, got %v", res.FallbackFields)
			}
			if !strings.HasPrefix(res.Payload, c.scheme) {
				t.Fatalf("payload should start with %q, got %q", c.scheme, res.Payload)
			}
			if res.ID != node.ID || res.Name != node.Name || res.Type != node.Type {
				t.Fatalf("unexpected share metadata: %+v", res)
			}
			parsed, err := parseSingleShareURI(res.Payload)
			if err != nil {
				t.Fatalf("parse generated share URI failed: %v", err)
			}
			if parsed.Name != node.Name {
				t.Fatalf("share name mismatch: want %q got %q", node.Name, parsed.Name)
			}
			assertOutboundEquivalent(t, node.Outbound, parsed.Outbound)
		})
	}
	for _, typ := range []string{"vless", "vmess", "trojan", "shadowsocks", "hysteria2", "tuic", "naive", "anytls", "socks", "http"} {
		if !seen[typ] {
			t.Fatalf("missing share case for %s", typ)
		}
	}
}

func TestBuildNodeShareIPv6HostUsesBrackets(t *testing.T) {
	node := shareCaseNode(t, shareCase{
		typ: "vless",
		fields: map[string]any{
			"uuid": "11111111-1111-1111-1111-111111111111", "tls_mode": "tls", "tls_sni": "vless.example.com",
		},
	}, "IPv6 节点", "2001:db8::1")
	res, err := BuildNodeShare(node)
	if err != nil {
		t.Fatalf("BuildNodeShare failed: %v", err)
	}
	if res.Format != nodeShareFormatURI {
		t.Fatalf("expected URI format, got %s (%v)", res.Format, res.FallbackFields)
	}
	if !strings.Contains(res.Payload, "@[2001:db8::1]:443?") {
		t.Fatalf("IPv6 host should be bracketed, got %q", res.Payload)
	}
	parsed, err := parseSingleShareURI(res.Payload)
	if err != nil {
		t.Fatalf("parse IPv6 share URI failed: %v", err)
	}
	if parsed.Server != "2001:db8::1" {
		t.Fatalf("IPv6 server mismatch: %q", parsed.Server)
	}
	assertOutboundEquivalent(t, node.Outbound, parsed.Outbound)
}

func TestBuildNodeShareFallsBackToImportableJSON(t *testing.T) {
	cases := []struct {
		name           string
		typ            string
		nodeName       string
		fields         map[string]any
		wantFallback   []string
		mutateOutbound func(map[string]any)
	}{
		{
			name: "vless-multiplex", typ: "vless", nodeName: "带多路复用的节点",
			fields: map[string]any{
				"uuid": "11111111-1111-1111-1111-111111111111", "tls_mode": "tls", "tls_sni": "vless.example.com",
				"mux_enabled": true, "mux_protocol": "h2mux", "mux_max_connections": 8, "mux_padding": true,
			},
			wantFallback: []string{"multiplex"},
		},
		{
			name: "vmess-insecure", typ: "vmess", nodeName: "VMess 跳过校验",
			fields: map[string]any{
				"uuid": "22222222-2222-2222-2222-222222222222", "tls_mode": "tls", "tls_sni": "vmess.example.com",
				"tls_insecure": true,
			},
			wantFallback: []string{"tls.insecure"},
		},
		{
			name: "hysteria2-bandwidth", typ: "hysteria2", nodeName: "带带宽的 Hy2",
			fields: map[string]any{
				"password": "hy2-pass", "tls_sni": "hy2.example.com",
				"up_mbps": 20, "down_mbps": 50,
			},
			wantFallback: []string{"up_mbps", "down_mbps"},
		},
		{
			name: "naive-extensions", typ: "naive", nodeName: "Naive 扩展字段",
			fields: map[string]any{
				"username": "naive-user", "password": "naive-pass", "tls_sni": "naive.example.com",
				"quic": true, "quic_congestion_control": "bbr", "insecure_concurrency": 2,
				"udp_over_tcp": true, "extra_headers": "X-Test: 1",
			},
			wantFallback: []string{"extra_headers", "insecure_concurrency", "quic_congestion_control", "udp_over_tcp"},
		},
		{
			name: "http-tls-extensions", typ: "http", nodeName: "HTTP TLS 扩展",
			fields: map[string]any{
				"username": "http-user", "password": "http-pass", "tls_mode": "tls", "tls_sni": "http.example.com",
			},
			wantFallback: []string{"tls.alpn", "tls.utls"},
			mutateOutbound: func(out map[string]any) {
				tls := shareMap(out["tls"])
				tls["alpn"] = []any{"h2", "http/1.1"}
				tls["utls"] = map[string]any{"enabled": true, "fingerprint": "chrome"}
			},
		},
		{
			name: "name-with-plus", typ: "vless", nodeName: "A+B",
			fields: map[string]any{
				"uuid": "11111111-1111-1111-1111-111111111111", "tls_mode": "tls", "tls_sni": "vless.example.com",
			},
			wantFallback: []string{"name"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			node := shareCaseNode(t, shareCase{typ: c.typ, fields: c.fields}, c.nodeName, "")
			if c.mutateOutbound != nil {
				var out map[string]any
				if err := json.Unmarshal(node.Outbound, &out); err != nil {
					t.Fatalf("unmarshal outbound failed: %v", err)
				}
				c.mutateOutbound(out)
				raw, err := json.Marshal(out)
				if err != nil {
					t.Fatalf("marshal mutated outbound failed: %v", err)
				}
				node.Outbound = raw
			}
			res, err := BuildNodeShare(node)
			if err != nil {
				t.Fatalf("BuildNodeShare failed: %v", err)
			}
			if res.Format != nodeShareFormatSingBoxJSON {
				t.Fatalf("expected JSON fallback, got %s", res.Format)
			}
			for _, want := range c.wantFallback {
				if !containsString(res.FallbackFields, want) {
					t.Fatalf("fallback_fields %v should contain %q", res.FallbackFields, want)
				}
			}
			var payload map[string]any
			if err := json.Unmarshal([]byte(res.Payload), &payload); err != nil {
				t.Fatalf("fallback payload is not JSON: %v", err)
			}
			if got, _ := payload["tag"].(string); got != node.Name {
				t.Fatalf("fallback payload tag should be node name, got %q", got)
			}
			nodes, err := ParseImportContent(res.Payload)
			if err != nil {
				t.Fatalf("fallback payload cannot be imported: %v", err)
			}
			if len(nodes) != 1 {
				t.Fatalf("expected 1 imported node, got %d", len(nodes))
			}
			if nodes[0].Name != node.Name {
				t.Fatalf("imported name mismatch: want %q got %q", node.Name, nodes[0].Name)
			}
			assertOutboundEquivalent(t, node.Outbound, nodes[0].Outbound)
		})
	}
}

func TestManualNodeDetailEditableForFormNodes(t *testing.T) {
	for _, c := range manualMinimalCases() {
		t.Run(c.typ, func(t *testing.T) {
			node, err := manualNodeFromInput(ManualNodeInput{
				Type: c.typ, Name: "表单节点 " + c.typ, Server: c.typ + ".example.com", Port: c.port, Fields: c.fields,
			})
			if err != nil {
				t.Fatalf("build manual node failed: %v", err)
			}
			node.ID = "node_form_" + c.typ
			node.SubID = ManualSubID
			node.GroupName = ManualSubName
			detail, err := ManualFieldsForNode(node)
			if err != nil {
				t.Fatalf("ManualFieldsForNode failed: %v", err)
			}
			if !detail.Editable || len(detail.UnsupportedFields) != 0 {
				t.Fatalf("form-built node should be editable, unsupported=%v", detail.UnsupportedFields)
			}
		})
	}
}

func TestCloneNodePreservesStateAndDoesNotStartCore(t *testing.T) {
	svc, handler := manualTestServer(t)
	source, err := manualNodeFromInput(ManualNodeInput{
		Type: "vless", Name: "源节点 A", Server: "vless.example.com",
		Fields: map[string]any{
			"uuid": "11111111-1111-1111-1111-111111111111", "tls_mode": "tls", "tls_sni": "vless.example.com",
		},
	})
	if err != nil {
		t.Fatalf("build source node failed: %v", err)
	}
	source.RawURI = "vless://source.example.com"
	sub, _, err := svc.profiles.UpsertSubscription("", "分享测试订阅", "https://example.com/sub")
	if err != nil {
		t.Fatalf("create subscription failed: %v", err)
	}
	_, state, err := svc.profiles.ReplaceSubscriptionNodes(sub.ID, []Node{source})
	if err != nil {
		t.Fatalf("seed subscription node failed: %v", err)
	}
	var sourceID string
	for _, n := range state.Nodes {
		if n.Name == source.Name {
			sourceID = n.ID
		}
	}
	if sourceID == "" {
		t.Fatalf("seeded source node not found")
	}
	if _, err := svc.profiles.UpdateLatencies(map[string]LatencyResult{
		sourceID: LatencyResult{LatencyMs: 123},
	}), error(nil); err != nil {
		t.Fatalf("update latency failed: %v", err)
	}
	if _, err := svc.profiles.SetSelection(ModeRule, sourceID); err != nil {
		t.Fatalf("set selection failed: %v", err)
	}
	manualSource, err := manualNodeFromInput(ManualNodeInput{
		Type: "trojan", Name: "手动源节点", Server: "trojan.example.com",
		Fields: map[string]any{"password": "trojan-pass", "tls_sni": "trojan.example.com"},
	})
	if err != nil {
		t.Fatalf("build manual source failed: %v", err)
	}
	manualAdded, _, err := svc.profiles.AddManualNodes([]Node{manualSource})
	if err != nil || len(manualAdded) != 1 {
		t.Fatalf("seed manual source failed: %v", err)
	}

	sourceNode, err := svc.profiles.GetNode(sourceID)
	if err != nil {
		t.Fatalf("reload source failed: %v", err)
	}
	beforeState := svc.profiles.Snapshot()
	beforeConfig, err := os.ReadFile(svc.configPath)
	if err != nil {
		t.Fatalf("read config before clone failed: %v", err)
	}

	rec, body := manualRequest(t, handler, http.MethodPost, "/api/nodes/clone", map[string]any{"id": sourceID})
	if rec.Code != http.StatusOK {
		t.Fatalf("clone failed: status=%d body=%v", rec.Code, body)
	}
	nodeObj, _ := body["node"].(map[string]any)
	cloneID, _ := nodeObj["id"].(string)
	if cloneID == "" || cloneID == sourceID {
		t.Fatalf("clone should get a new id, got %v", nodeObj["id"])
	}
	if nodeObj["name"] != source.Name+" - 副本" {
		t.Fatalf("unexpected clone name: %v", nodeObj["name"])
	}
	if nodeObj["sub_id"] != ManualSubID || nodeObj["group_name"] != ManualSubName {
		t.Fatalf("clone should be in manual group: %v", nodeObj)
	}
	if nodeObj["type"] != source.Type || nodeObj["server"] != source.Server || int(nodeObj["port"].(float64)) != source.Port {
		t.Fatalf("clone metadata mismatch: %v", nodeObj)
	}
	if _, exists := nodeObj["outbound"]; exists {
		t.Fatalf("clone response must not include outbound")
	}
	cloned, err := svc.profiles.GetNode(cloneID)
	if err != nil {
		t.Fatalf("load clone failed: %v", err)
	}
	if cloned.Name != source.Name+" - 副本" || cloned.SubID != ManualSubID || cloned.GroupName != ManualSubName {
		t.Fatalf("stored clone metadata mismatch: %+v", cloned)
	}
	if cloned.RawURI != "" || cloned.LatencyMs != 0 || cloned.LatencyError != "" {
		t.Fatalf("clone should clear raw_uri/latency: %+v", cloned)
	}
	if !bytes.Equal(cloned.Outbound, sourceNode.Outbound) {
		t.Fatalf("clone outbound should be an exact deep copy")
	}
	if !reflect.DeepEqual(cloned.Outbound, sourceNode.Outbound) {
		t.Fatalf("clone outbound should be independent from source")
	}

	afterState := svc.profiles.Snapshot()
	if afterState.SelectedNodeID != beforeState.SelectedNodeID || afterState.Mode != beforeState.Mode {
		t.Fatalf("clone must not change selection/mode: before=%+v after=%+v", beforeState, afterState)
	}
	if len(afterState.Nodes) != len(beforeState.Nodes)+1 {
		t.Fatalf("clone should append exactly one node")
	}
	if svc.IsRunning() {
		t.Fatalf("clone must not start core")
	}
	afterConfig, err := os.ReadFile(svc.configPath)
	if err != nil {
		t.Fatalf("read config after clone failed: %v", err)
	}
	if !bytes.Equal(beforeConfig, afterConfig) {
		t.Fatalf("clone must not rewrite config.json")
	}
	status, _ := body["status"].(map[string]any)
	if running, _ := status["running"].(bool); running {
		t.Fatalf("clone response should report running=false")
	}

	rec, body = manualRequest(t, handler, http.MethodPost, "/api/nodes/clone", map[string]any{"id": sourceID})
	if rec.Code != http.StatusOK {
		t.Fatalf("second clone failed: status=%d body=%v", rec.Code, body)
	}
	nodeObj, _ = body["node"].(map[string]any)
	if nodeObj["name"] != source.Name+" - 副本 2" {
		t.Fatalf("second clone name should be deduplicated, got %v", nodeObj["name"])
	}

	rec, body = manualRequest(t, handler, http.MethodPost, "/api/nodes/clone", map[string]any{"id": manualAdded[0].ID})
	if rec.Code != http.StatusOK {
		t.Fatalf("manual clone failed: status=%d body=%v", rec.Code, body)
	}
	nodeObj, _ = body["node"].(map[string]any)
	if nodeObj["name"] != "手动源节点 - 副本" {
		t.Fatalf("manual clone name mismatch: %v", nodeObj["name"])
	}
	finalState := svc.profiles.Snapshot()
	if finalState.SelectedNodeID != beforeState.SelectedNodeID || finalState.Mode != beforeState.Mode {
		t.Fatalf("manual clone must not change selection/mode")
	}
	if len(finalState.Nodes) != len(beforeState.Nodes)+3 {
		t.Fatalf("expected 3 clones, got node count %d", len(finalState.Nodes))
	}

	countBefore := len(svc.profiles.Snapshot().Nodes)
	rec, _ = manualRequest(t, handler, http.MethodPost, "/api/nodes/clone", map[string]any{"id": "node_missing"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("clone of missing node should fail, got %d", rec.Code)
	}
	if len(svc.profiles.Snapshot().Nodes) != countBefore {
		t.Fatalf("failed clone must not add a node")
	}
}

func TestCloneUnsupportedFieldsDisablesEditing(t *testing.T) {
	svc, handler := manualTestServer(t)
	base, err := manualNodeFromInput(ManualNodeInput{
		Type: "vmess", Name: "带 global_padding 节点", Server: "vmess.example.com",
		Fields: map[string]any{
			"uuid": "22222222-2222-2222-2222-222222222222", "tls_mode": "tls", "tls_sni": "vmess.example.com",
		},
	})
	if err != nil {
		t.Fatalf("build base node failed: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(base.Outbound, &out); err != nil {
		t.Fatalf("unmarshal outbound failed: %v", err)
	}
	out["global_padding"] = true
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal outbound failed: %v", err)
	}
	base.Outbound = raw
	base.SubID = "sub_source"
	base.GroupName = "来源订阅"
	added, _, err := svc.profiles.AddManualNodes([]Node{base})
	if err != nil {
		t.Fatalf("seed source node failed: %v", err)
	}
	sourceID := added[0].ID

	rec, body := manualRequest(t, handler, http.MethodPost, "/api/nodes/clone", map[string]any{"id": sourceID})
	if rec.Code != http.StatusOK {
		t.Fatalf("clone of node with global_padding failed: status=%d body=%v", rec.Code, body)
	}
	nodeObj, _ := body["node"].(map[string]any)
	cloneID, _ := nodeObj["id"].(string)
	if cloneID == "" {
		t.Fatalf("clone id missing")
	}
	clonedBefore, err := svc.profiles.GetNode(cloneID)
	if err != nil {
		t.Fatalf("load clone failed: %v", err)
	}

	rec, body = manualRequest(t, handler, http.MethodGet, "/api/nodes/manual/detail?id="+cloneID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("detail failed: status=%d body=%v", rec.Code, body)
	}
	if editable, _ := body["editable"].(bool); editable {
		t.Fatalf("clone with global_padding should be non-editable")
	}
	unsupportedAny, _ := body["unsupported_fields"].([]any)
	unsupported := make([]string, 0, len(unsupportedAny))
	for _, item := range unsupportedAny {
		if s, ok := item.(string); ok {
			unsupported = append(unsupported, s)
		}
	}
	if !containsString(unsupported, "global_padding") {
		t.Fatalf("unsupported_fields %v should contain global_padding", unsupported)
	}
	fields, _ := body["fields"].(map[string]any)

	rec, body = manualRequest(t, handler, http.MethodPost, "/api/nodes/manual/save", map[string]any{
		"id": cloneID, "type": "vmess", "name": clonedBefore.Name, "server": clonedBefore.Server, "port": clonedBefore.Port,
		"fields": fields,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("editing non-editable node via manual save should be rejected, got status=%d body=%v", rec.Code, body)
	}
	clonedAfter, err := svc.profiles.GetNode(cloneID)
	if err != nil {
		t.Fatalf("reload clone failed: %v", err)
	}
	if !bytes.Equal(clonedAfter.Outbound, clonedBefore.Outbound) {
		t.Fatalf("rejected edit must not overwrite outbound")
	}
}

func TestShareNodeAPI(t *testing.T) {
	svc, handler := manualTestServer(t)
	node, err := manualNodeFromInput(ManualNodeInput{
		Type: "vless", Name: "分享接口节点", Server: "vless.example.com",
		Fields: map[string]any{
			"uuid": "11111111-1111-1111-1111-111111111111", "tls_mode": "tls", "tls_sni": "vless.example.com",
			"mux_enabled": true, "mux_protocol": "h2mux",
		},
	})
	if err != nil {
		t.Fatalf("build node failed: %v", err)
	}
	added, _, err := svc.profiles.AddManualNodes([]Node{node})
	if err != nil {
		t.Fatalf("seed node failed: %v", err)
	}
	nodeID := added[0].ID

	rec, body := manualRequest(t, handler, http.MethodGet, "/api/nodes/share?id="+nodeID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("share failed: status=%d body=%v", rec.Code, body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("share response must be non-cacheable, got %q", rec.Header().Get("Cache-Control"))
	}
	if body["format"] != nodeShareFormatSingBoxJSON || body["id"] != nodeID || body["type"] != "vless" {
		t.Fatalf("unexpected share response: %v", body)
	}
	payload, _ := body["payload"].(string)
	if payload == "" {
		t.Fatalf("share payload missing")
	}
	if _, err := ParseImportContent(payload); err != nil {
		t.Fatalf("share payload cannot be imported: %v", err)
	}
	if _, ok := body["fallback_fields"].([]any); !ok {
		t.Fatalf("fallback_fields should be an array")
	}

	rec, _ = manualRequest(t, handler, http.MethodGet, "/api/nodes/share", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("share without id should fail, got %d", rec.Code)
	}
	rec, _ = manualRequest(t, handler, http.MethodGet, "/api/nodes/share?id=node_missing", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("share of missing node should fail, got %d", rec.Code)
	}
}
