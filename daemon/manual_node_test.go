package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func manualTestServer(t *testing.T) (*Service, http.Handler) {
	t.Helper()
	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	t.Cleanup(func() {
		_ = svc.Stop()
		svc.Logs().Close()
	})
	return svc, NewAPIHandler(svc)
}

func manualRequest(t *testing.T, handler http.Handler, method, path string, payload any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload failed: %v", err)
		}
		body = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(method, path, body))
	var decoded map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &decoded)
	}
	return rec, decoded
}

func manualCheckField(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with field %q", want)
	}
	var fe *manualFieldError
	if !errors.As(err, &fe) {
		t.Fatalf("expected manualFieldError, got %T: %v", err, err)
	}
	if fe.Field != want {
		t.Fatalf("expected field %q, got %q (%v)", want, fe.Field, err)
	}
}

type manualCase struct {
	name   string
	typ    string
	port   int
	fields map[string]any
}

func manualMinimalCases() []manualCase {
	return []manualCase{
		{name: "vless", typ: "vless", fields: map[string]any{"uuid": "11111111-1111-1111-1111-111111111111", "tls_mode": "tls", "tls_sni": "vless.example.com"}},
		{name: "vmess", typ: "vmess", fields: map[string]any{"uuid": "22222222-2222-2222-2222-222222222222", "tls_mode": "tls", "tls_sni": "vmess.example.com"}},
		{name: "trojan", typ: "trojan", fields: map[string]any{"password": "trojan-pass"}},
		{name: "shadowsocks", typ: "shadowsocks", port: 8388, fields: map[string]any{"method": "aes-256-gcm", "password": "ss-pass"}},
		{name: "hysteria2", typ: "hysteria2", fields: map[string]any{"password": "hy2-pass", "server_ports": "443,10000-20000"}},
		{name: "tuic", typ: "tuic", fields: map[string]any{"uuid": "33333333-3333-3333-3333-333333333333", "password": "tuic-pass"}},
		{name: "naive", typ: "naive", fields: map[string]any{}},
		{name: "anytls", typ: "anytls", fields: map[string]any{"password": "anytls-pass"}},
		{name: "socks", typ: "socks", port: 1080, fields: map[string]any{}},
		{name: "http", typ: "http", port: 80, fields: map[string]any{}},
	}
}

func TestManualBuildAllProtocols(t *testing.T) {
	svc, _ := manualTestServer(t)
	for _, tc := range manualMinimalCases() {
		t.Run(tc.name, func(t *testing.T) {
			port := tc.port
			if port == 0 {
				port = 443
			}
			out, err := BuildManualOutbound(tc.typ, tc.name+".example.com", port, tc.fields)
			if err != nil {
				t.Fatalf("BuildManualOutbound failed: %v", err)
			}
			raw, err := json.Marshal(out)
			if err != nil {
				t.Fatalf("marshal outbound failed: %v", err)
			}
			node := Node{Type: tc.typ, Name: tc.name, Server: tc.name + ".example.com", Port: port, Outbound: raw}
			valid, err := svc.ValidateNodes([]Node{node})
			if err != nil || len(valid) != 1 {
				t.Fatalf("ValidateNodes failed: valid=%d err=%v out=%s", len(valid), err, raw)
			}
			if out["type"] != tc.typ {
				t.Fatalf("expected type %q, got %v", tc.typ, out["type"])
			}
			if out["server"] != tc.name+".example.com" {
				t.Fatalf("expected server, got %v", out["server"])
			}
		})
	}
}

func TestManualHysteria2KeepsServerPortAndPorts(t *testing.T) {
	out, err := BuildManualOutbound("hysteria2", "hy2.example.com", 443, map[string]any{
		"password":     "hy2-pass",
		"server_ports": "443,10000-20000",
	})
	if err != nil {
		t.Fatalf("BuildManualOutbound failed: %v", err)
	}
	if out["server_port"] != 443 {
		t.Fatalf("expected server_port=443, got %v", out["server_port"])
	}
	ports, ok := out["server_ports"].([]string)
	if !ok || len(ports) != 2 || ports[1] != "10000:20000" {
		t.Fatalf("unexpected server_ports: %#v", out["server_ports"])
	}
	raw, _ := json.Marshal(out)
	svc, _ := manualTestServer(t)
	if _, err := svc.ValidateNodes([]Node{{Type: "hysteria2", Name: "hy2", Server: "hy2.example.com", Port: 443, Outbound: raw}}); err != nil {
		t.Fatalf("sing-box rejected server_port + server_ports: %v", err)
	}
}

func TestManualRealityDefaultsToChromeUTLS(t *testing.T) {
	pk := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	out, err := BuildManualOutbound("vless", "reality.example.com", 443, map[string]any{
		"uuid":                   "44444444-4444-4444-4444-444444444444",
		"tls_mode":               "reality",
		"tls_sni":                "cdn.example.com",
		"tls_reality_public_key": pk,
	})
	if err != nil {
		t.Fatalf("BuildManualOutbound failed: %v", err)
	}
	tls, ok := out["tls"].(map[string]any)
	if !ok {
		t.Fatalf("missing tls: %#v", out)
	}
	utls, ok := tls["utls"].(map[string]any)
	if !ok || utls["enabled"] != true || utls["fingerprint"] != "chrome" {
		t.Fatalf("expected chrome utls fallback, got %#v", tls["utls"])
	}
	reality, ok := tls["reality"].(map[string]any)
	if !ok || reality["enabled"] != true || reality["public_key"] != pk {
		t.Fatalf("unexpected reality: %#v", tls["reality"])
	}
}

func TestManualVLESSVisionRequiresTCPAndTLS(t *testing.T) {
	pk := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32))
	base := map[string]any{
		"uuid":                   "55555555-5555-5555-5555-555555555555",
		"flow":                   "xtls-rprx-vision",
		"tls_mode":               "reality",
		"tls_sni":                "cdn.example.com",
		"tls_reality_public_key": pk,
	}
	ws := map[string]any{"transport_type": "ws", "transport_path": "/ws"}
	for k, v := range base {
		ws[k] = v
	}
	_, err := BuildManualOutbound("vless", "vision.example.com", 443, ws)
	manualCheckField(t, err, "transport_type")

	noTLS := map[string]any{"uuid": base["uuid"], "flow": "xtls-rprx-vision"}
	_, err = BuildManualOutbound("vless", "vision.example.com", 443, noTLS)
	manualCheckField(t, err, "flow")
}

func TestManualRejectsCrossProtocolFields(t *testing.T) {
	_, err := BuildManualOutbound("vless", "cross.example.com", 443, map[string]any{
		"uuid":     "66666666-6666-6666-6666-666666666666",
		"password": "should-not-be-here",
	})
	manualCheckField(t, err, "password")
}

func TestManualFieldValidationMatrix(t *testing.T) {
	validUUID := "77777777-7777-7777-7777-777777777777"
	pk := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))
	cases := []struct {
		name   string
		typ    string
		fields map[string]any
		field  string
	}{
		{name: "vless uuid", typ: "vless", fields: map[string]any{}, field: "uuid"},
		{name: "vmess uuid", typ: "vmess", fields: map[string]any{}, field: "uuid"},
		{name: "trojan password", typ: "trojan", fields: map[string]any{}, field: "password"},
		{name: "ss password", typ: "shadowsocks", fields: map[string]any{"method": "aes-256-gcm"}, field: "password"},
		{name: "hy2 password", typ: "hysteria2", fields: map[string]any{}, field: "password"},
		{name: "tuic uuid", typ: "tuic", fields: map[string]any{"password": "p"}, field: "uuid"},
		{name: "anytls password", typ: "anytls", fields: map[string]any{}, field: "password"},
		{name: "reality sni", typ: "vless", fields: map[string]any{"uuid": validUUID, "tls_mode": "reality", "tls_reality_public_key": pk}, field: "tls_sni"},
		{name: "reality key", typ: "vless", fields: map[string]any{"uuid": validUUID, "tls_mode": "reality", "tls_sni": "a.com", "tls_reality_public_key": "short"}, field: "tls_reality_public_key"},
		{name: "reality insecure", typ: "trojan", fields: map[string]any{"password": "p", "tls_mode": "reality", "tls_sni": "a.com", "tls_reality_public_key": pk, "tls_insecure": true}, field: "tls_insecure"},
		{name: "hy2 half bandwidth", typ: "hysteria2", fields: map[string]any{"password": "p", "up_mbps": 20}, field: "up_mbps"},
		{name: "hy2 bad port range", typ: "hysteria2", fields: map[string]any{"password": "p", "server_ports": "abc"}, field: "server_ports"},
		{name: "tuic congestion", typ: "tuic", fields: map[string]any{"uuid": validUUID, "password": "p", "congestion_control": "fast"}, field: "congestion_control"},
		{name: "ss plugin opts without plugin", typ: "shadowsocks", fields: map[string]any{"password": "p", "plugin_opts": "obfs=http"}, field: "plugin_opts"},
		{name: "vless packet encoding", typ: "vless", fields: map[string]any{"uuid": validUUID, "packet_encoding": "bad"}, field: "packet_encoding"},
		{name: "http transport", typ: "http", fields: map[string]any{"transport_type": "ws"}, field: "transport_type"},
		{name: "unknown type", typ: "wireguard", fields: map[string]any{}, field: "type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := BuildManualOutbound(tc.typ, "x.example.com", 443, tc.fields)
			manualCheckField(t, err, tc.field)
		})
	}
}

func manualRoundtripCases() []manualCase {
	pk := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x2a}, 32))
	return []manualCase{
		{name: "vless-reality-tcp", typ: "vless", fields: map[string]any{
			"uuid": "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "flow": "xtls-rprx-vision",
			"packet_encoding": "xudp", "transport_type": "tcp", "tls_mode": "reality",
			"tls_sni": "cdn.example.com", "tls_fingerprint": "firefox", "tls_alpn": "h2,http/1.1",
			"tls_reality_public_key": pk, "tls_reality_short_id": "0a1b",
			"mux_enabled": true, "mux_protocol": "h2mux", "mux_max_connections": 4, "mux_padding": false,
		}},
		{name: "vmess-ws-mux", typ: "vmess", fields: map[string]any{
			"uuid": "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", "security": "aes-128-gcm", "alter_id": 2,
			"transport_type": "ws", "transport_path": "/ws", "transport_host": "ws.example.com",
			"transport_early_data": 2048, "transport_early_data_header": "X-Early",
			"tls_mode": "tls", "tls_sni": "vmess.example.com", "tls_insecure": true,
			"mux_enabled": true, "mux_protocol": "smux", "mux_max_connections": 8, "mux_padding": true,
			"mux_brutal_enabled": true, "mux_brutal_up": 20, "mux_brutal_down": 100,
		}},
		{name: "trojan-grpc-reality", typ: "trojan", fields: map[string]any{
			"password": "trojan-secret", "transport_type": "grpc", "transport_service_name": "grpcsvc",
			"tls_mode": "reality", "tls_sni": "trojan.example.com", "tls_reality_public_key": pk,
			"tls_reality_short_id": "abcd", "tls_fingerprint": "chrome",
			"mux_enabled": true, "mux_protocol": "yamux", "mux_max_connections": 16,
		}},
		{name: "ss-plugin", typ: "shadowsocks", port: 8388, fields: map[string]any{
			"method": "chacha20-ietf-poly1305", "password": "ss-secret", "plugin": "obfs-local",
			"plugin_opts": "obfs=http;obfs-host=bing.com", "mux_enabled": true, "mux_protocol": "h2mux",
		}},
		{name: "hy2-ports", typ: "hysteria2", fields: map[string]any{
			"password": "hy2-secret", "up_mbps": 30, "down_mbps": 300, "obfs_type": "salamander",
			"obfs_password": "obfs-secret", "server_ports": "443,10000-20000", "hop_interval": "30s",
			"tls_sni": "hy2.example.com", "tls_insecure": true, "tls_alpn": "h3",
		}},
		{name: "tuic", typ: "tuic", fields: map[string]any{
			"uuid": "cccccccc-cccc-cccc-cccc-cccccccccccc", "password": "tuic-secret",
			"congestion_control": "cubic", "udp_relay_mode": "quic", "zero_rtt_handshake": true,
			"tls_sni": "tuic.example.com", "tls_alpn": "h3",
		}},
		{name: "naive", typ: "naive", fields: map[string]any{
			"username": "alice", "password": "naive-secret", "quic": true, "quic_congestion_control": "bbr2",
			"insecure_concurrency": 4, "udp_over_tcp": true, "tls_sni": "naive.example.com",
			"extra_headers": "Alpha: 1",
		}},
		{name: "anytls", typ: "anytls", fields: map[string]any{
			"password": "anytls-secret", "tls_sni": "anytls.example.com", "tls_insecure": true,
			"tls_alpn": "h2,http/1.1", "tls_fingerprint": "ios",
		}},
		{name: "socks", typ: "socks", port: 1080, fields: map[string]any{"username": "u", "password": "p"}},
		{name: "http-tls", typ: "http", port: 8080, fields: map[string]any{
			"username": "u", "password": "p", "tls_mode": "tls", "tls_sni": "http.example.com", "tls_insecure": true,
		}},
	}
}

func normalizeJSON(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	return out
}

func TestManualFieldsRoundTrip(t *testing.T) {
	for _, tc := range manualRoundtripCases() {
		t.Run(tc.name, func(t *testing.T) {
			port := tc.port
			if port == 0 {
				port = 443
			}
			out, err := BuildManualOutbound(tc.typ, tc.name+".example.com", port, tc.fields)
			if err != nil {
				t.Fatalf("initial build failed: %v", err)
			}
			fields := ManualFieldsFromOutbound(tc.typ, out)
			rebuilt, err := BuildManualOutbound(tc.typ, tc.name+".example.com", port, fields)
			if err != nil {
				t.Fatalf("rebuild from extracted fields failed: %v (fields=%#v)", err, fields)
			}
			if !reflect.DeepEqual(normalizeJSON(t, out), normalizeJSON(t, rebuilt)) {
				got, _ := json.MarshalIndent(rebuilt, "", "  ")
				want, _ := json.MarshalIndent(out, "", "  ")
				t.Fatalf("round-trip mismatch\nwant: %s\n got: %s\nfields: %#v", want, got, fields)
			}
		})
	}
}

func TestAPIManualNodeSaveEditDelete(t *testing.T) {
	svc, handler := manualTestServer(t)
	before, err := svc.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}

	savePayload := map[string]any{
		"type": "vless", "name": "API VLESS", "server": "api-vless.example.com", "port": 443,
		"fields": map[string]any{"uuid": "dddddddd-dddd-dddd-dddd-dddddddddddd", "tls_mode": "tls", "tls_sni": "api-vless.example.com"},
	}
	rec, resp := manualRequest(t, handler, http.MethodPost, "/api/nodes/manual/save", savePayload)
	if rec.Code != http.StatusOK || resp["saved"] != true {
		t.Fatalf("save failed (%d): %s", rec.Code, rec.Body.String())
	}
	detail, _ := resp["node"].(map[string]any)
	summary, _ := detail["node"].(map[string]any)
	nodeID, _ := summary["id"].(string)
	if nodeID == "" {
		t.Fatalf("missing node id: %s", rec.Body.String())
	}
	state, _ := resp["state"].(map[string]any)
	if got, _ := state["selected_node_id"].(string); got != "" {
		t.Fatalf("new manual node must not auto-select, got %q", got)
	}
	after, _ := svc.ReadConfig()
	if before != after {
		t.Fatalf("saving a new manual node must not rewrite config")
	}

	rec, _ = manualRequest(t, handler, http.MethodGet, "/api/nodes/manual/detail?id="+nodeID, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "uuid") || strings.Contains(rec.Body.String(), "outbound") {
		t.Fatalf("detail failed (%d): %s", rec.Code, rec.Body.String())
	}

	rec, _ = manualRequest(t, handler, http.MethodPost, "/api/selection", map[string]any{"mode": "rule", "node_id": nodeID})
	if rec.Code != http.StatusOK {
		t.Fatalf("selection failed (%d): %s", rec.Code, rec.Body.String())
	}

	editPayload := map[string]any{
		"id": nodeID, "type": "vless", "name": "API VLESS Edited", "server": "edited-vless.example.com", "port": 8443,
		"fields": map[string]any{"uuid": "dddddddd-dddd-dddd-dddd-dddddddddddd", "tls_mode": "tls", "tls_sni": "edited-vless.example.com"},
	}
	rec, resp = manualRequest(t, handler, http.MethodPost, "/api/nodes/manual/save", editPayload)
	if rec.Code != http.StatusOK || resp["saved"] != true {
		t.Fatalf("edit failed (%d): %s", rec.Code, rec.Body.String())
	}
	if restarted, _ := resp["restarted"].(bool); restarted {
		t.Fatalf("stopped service must not restart on edit")
	}
	cfg, _ := svc.ReadConfig()
	if !strings.Contains(cfg, "edited-vless.example.com") || strings.Contains(cfg, "api-vless.example.com") {
		t.Fatalf("selected node edit did not rewrite config: %s", cfg)
	}

	rec, resp = manualRequest(t, handler, http.MethodPost, "/api/nodes/delete", map[string]any{"id": nodeID})
	if rec.Code != http.StatusOK {
		t.Fatalf("delete failed (%d): %s", rec.Code, rec.Body.String())
	}
	state, _ = resp["state"].(map[string]any)
	if got, _ := state["selected_node_id"].(string); got != "" {
		t.Fatalf("deleting selected manual node must clear selection, got %q", got)
	}
	if stopped, _ := resp["stopped_core"].(bool); stopped {
		t.Fatalf("stopped service should not report stopped_core")
	}
	if nodes, _ := state["nodes"].([]any); len(nodes) != 0 {
		t.Fatalf("expected no nodes after delete, got %d", len(nodes))
	}
}

func TestAPIManualSaveFieldError(t *testing.T) {
	_, handler := manualTestServer(t)
	rec, resp := manualRequest(t, handler, http.MethodPost, "/api/nodes/manual/save", map[string]any{
		"type": "vless", "server": "bad.example.com", "port": 443, "fields": map[string]any{},
	})
	if rec.Code != http.StatusBadRequest || resp["field"] != "uuid" {
		t.Fatalf("expected 400 field=uuid, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAPIManualCannotEditSubscriptionNode(t *testing.T) {
	_, handler := manualTestServer(t)
	subServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("naive+https://alice:bob@sub-naive.example.com:443?sni=sub-naive.example.com#SubNaive"))
	}))
	defer subServer.Close()
	rec, imported := manualRequest(t, handler, http.MethodPost, "/api/subscriptions/save", map[string]any{
		"name": "TestSub", "url": subServer.URL, "fetch_now": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("subscription save failed (%d): %s", rec.Code, rec.Body.String())
	}
	state, _ := imported["state"].(map[string]any)
	nodes, _ := state["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("expected subscription node")
	}
	first, _ := nodes[0].(map[string]any)
	nodeID, _ := first["id"].(string)
	rec, resp := manualRequest(t, handler, http.MethodPost, "/api/nodes/manual/save", map[string]any{
		"id": nodeID, "type": "naive", "name": "Hijack", "server": "sub-naive.example.com", "port": 443, "fields": map[string]any{},
	})
	if rec.Code != http.StatusBadRequest || resp["field"] != "id" {
		t.Fatalf("expected 400 field=id, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestDeleteRunningSelectedManualNodeStopsCore(t *testing.T) {
	svc, _ := manualTestServer(t)
	result, err := svc.SaveManualNode(ManualNodeInput{
		Type: "vless", Name: "Running VLESS", Server: "running.example.com", Port: 443,
		Fields: map[string]any{"uuid": "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee", "tls_mode": "tls", "tls_sni": "running.example.com"},
	})
	if err != nil {
		t.Fatalf("SaveManualNode failed: %v", err)
	}
	nodeID := result.Node.Node.ID
	mixedOnly := "{\"log\":{\"level\":\"info\"},\"inbounds\":[{\"type\":\"mixed\",\"tag\":\"mixed-in\",\"listen\":\"127.0.0.1\",\"listen_port\":0}],\"outbounds\":[{\"type\":\"direct\",\"tag\":\"direct\"}]}"
	if _, err := svc.Start(mixedOnly, true); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if _, err := svc.profiles.SetSelection(ModeCustom, nodeID); err != nil {
		t.Fatalf("SetSelection failed: %v", err)
	}
	deleted, err := svc.DeleteManualNode(nodeID)
	if err != nil {
		t.Fatalf("DeleteManualNode failed: %v", err)
	}
	if !deleted.Stopped || svc.IsRunning() {
		t.Fatalf("expected running core stopped, stopped=%v running=%v", deleted.Stopped, svc.IsRunning())
	}
	if deleted.State.SelectedNodeID != "" {
		t.Fatalf("expected cleared selection, got %q", deleted.State.SelectedNodeID)
	}
	if _, err := os.Stat(svc.configPath); err != nil {
		t.Fatalf("config file missing: %v", err)
	}
}
