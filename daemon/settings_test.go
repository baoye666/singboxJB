package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newSettingsTestService(t *testing.T) (*Service, string) {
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
	return svc, tmp
}

func settingsRequest(t *testing.T, handler http.Handler, method, path string, body []byte) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(method, path, reader))
	return rec.Code, rec.Body.Bytes()
}

func settingsJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal settings failed: %v", err)
	}
	return raw
}

func decodeSettingsView(t *testing.T, raw []byte) SettingsView {
	t.Helper()
	var view SettingsView
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatalf("decode settings view failed: %v (%s)", err, string(raw))
	}
	return view
}

func decodeConfigMap(t *testing.T, raw any) map[string]any {
	t.Helper()
	var data []byte
	switch value := raw.(type) {
	case []byte:
		data = value
	case string:
		data = []byte(value)
	default:
		t.Fatalf("decode config: unsupported type %T", raw)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("decode config failed: %v", err)
	}
	return cfg
}

func configMap(t *testing.T, value any, key string) map[string]any {
	t.Helper()
	m, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("expected object at %q, got %T", key, value)
	}
	return m
}

func configSlice(t *testing.T, value any, key string) []any {
	t.Helper()
	arr, ok := value.([]any)
	if !ok {
		t.Fatalf("expected array at %q, got %T", key, value)
	}
	return arr
}

func configString(t *testing.T, m map[string]any, key string) string {
	t.Helper()
	s, ok := m[key].(string)
	if !ok {
		t.Fatalf("expected string %q, got %T", key, m[key])
	}
	return s
}

func serverByTag(t *testing.T, dns map[string]any, tag string) map[string]any {
	t.Helper()
	for _, item := range configSlice(t, dns["servers"], "servers") {
		server, ok := item.(map[string]any)
		if ok && server["tag"] == tag {
			return server
		}
	}
	t.Fatalf("dns server tag %q not found", tag)
	return nil
}

func inboundByType(t *testing.T, cfg map[string]any, typ string) map[string]any {
	t.Helper()
	for _, item := range configSlice(t, cfg["inbounds"], "inbounds") {
		inbound, ok := item.(map[string]any)
		if ok && inbound["type"] == typ {
			return inbound
		}
	}
	t.Fatalf("inbound type %q not found", typ)
	return nil
}

func testProxyNode() *Node {
	return &Node{
		Name:     "Test Socks",
		Type:     "socks",
		Server:   "127.0.0.1",
		Port:     1080,
		Outbound: json.RawMessage(`{"type":"socks","tag":"proxy","server":"127.0.0.1","server_port":1080}`),
	}
}

func buildSettingsTestConfig(t *testing.T, mode string, settings Settings, rules []RoutingRule) ([]byte, map[string]any) {
	t.Helper()
	raw, err := BuildConfigJSONWithSettings(mode, testProxyNode(), rules, nil, settings)
	if err != nil {
		t.Fatalf("BuildConfigJSONWithSettings(%s) failed: %v", mode, err)
	}
	if _, _, err := (&Service{}).parseAndFormatConfig(raw); err != nil {
		t.Fatalf("generated %s config failed sing-box structural validation: %v\n%s", mode, err, string(raw))
	}
	return raw, decodeConfigMap(t, raw)
}

func TestSettingsDefaultsFreshInstall(t *testing.T) {
	svc, root := newSettingsTestService(t)
	if got := svc.settingsSnapshot(); got != DefaultSettings() {
		t.Fatalf("fresh settings mismatch: got %+v, want %+v", got, DefaultSettings())
	}
	want := DefaultSettings()
	if want.MixedEnabled || want.MixedPort != 10808 {
		t.Fatalf("fresh defaults must have mixed disabled on 10808, got %+v", want)
	}
	if _, err := os.Stat(filepath.Join(root, "db", settingsFileName)); err != nil {
		t.Fatalf("fresh settings.json not persisted: %v", err)
	}

	status := svc.Status()
	if status.Running || status.MixedEnabled || status.MixedPort != 10808 || status.SettingsRestartRequired {
		t.Fatalf("unexpected fresh status: %+v", status)
	}

	cfgRaw, err := svc.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}
	if strings.Contains(string(cfgRaw), `"stack"`) || strings.Contains(string(cfgRaw), "127.0.0.1:7890") {
		t.Fatalf("default config must not contain deprecated stack or hardcoded 7890: %s", string(cfgRaw))
	}
	cfg := decodeConfigMap(t, cfgRaw)
	if _, ok := cfg["experimental"]; ok {
		t.Fatalf("default config must not contain experimental cache settings")
	}
	tun := inboundByType(t, cfg, "tun")
	if tun["mtu"].(float64) != 1500 {
		t.Fatalf("expected default mtu 1500, got %v", tun["mtu"])
	}
	if addresses := configSlice(t, tun["address"], "address"); len(addresses) != 2 || addresses[0] != "172.19.0.1/30" || addresses[1] != "fdfe:dcba:9876::1/126" {
		t.Fatalf("unexpected default TUN addresses: %v", addresses)
	}
	foundMixed := false
	for _, item := range configSlice(t, cfg["inbounds"], "inbounds") {
		if item.(map[string]any)["type"] == "mixed" {
			foundMixed = true
		}
	}
	if foundMixed {
		t.Fatalf("fresh default config must omit mixed inbound when disabled")
	}
	dns := configMap(t, cfg["dns"], "dns")
	if dns["final"] != "local-dns" || dns["strategy"] != "ipv4_only" {
		t.Fatalf("unexpected default DNS: %+v", dns)
	}
	local := serverByTag(t, dns, "local-dns")
	if local["type"] != "udp" || local["server"] != "223.5.5.5" || local["server_port"].(float64) != 53 {
		t.Fatalf("unexpected default local DNS server: %+v", local)
	}
	if len(configSlice(t, dns["servers"], "servers")) != 1 {
		t.Fatalf("default direct mode should only configure local DNS")
	}
	route := configMap(t, cfg["route"], "route")
	if route["final"] != "direct" || len(configSlice(t, route["rules"], "rules")) != 3 {
		t.Fatalf("unexpected default direct route: %+v", route)
	}
}

func TestSettingsLegacyUpgradeDetection(t *testing.T) {
	tmp := t.TempDir()
	db := filepath.Join(tmp, "db")
	logDir := filepath.Join(tmp, "log")
	first, err := NewService(db, logDir)
	if err != nil {
		t.Fatalf("first NewService failed: %v", err)
	}
	first.Logs().Close()
	if err := os.Remove(filepath.Join(db, settingsFileName)); err != nil {
		t.Fatalf("remove settings.json failed: %v", err)
	}

	upgraded, err := NewService(db, filepath.Join(tmp, "log2"))
	if err != nil {
		t.Fatalf("upgrade NewService failed: %v", err)
	}
	t.Cleanup(func() { upgraded.Logs().Close() })
	snap := upgraded.settingsSnapshot()
	if !snap.MixedEnabled || snap.MixedPort != 7890 {
		t.Fatalf("legacy upgrade must keep mixed enabled on 7890, got %+v", snap)
	}
	if snap.MTU != 1500 || snap.FakeIPEnabled || snap.MixedAllowLAN {
		t.Fatalf("legacy upgrade should keep other defaults, got %+v", snap)
	}
	cfgRaw, err := upgraded.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}
	cfg := decodeConfigMap(t, cfgRaw)
	mixed := inboundByType(t, cfg, "mixed")
	if mixed["listen"] != "127.0.0.1" || mixed["listen_port"].(float64) != 7890 {
		t.Fatalf("legacy upgrade config mixed inbound mismatch: %+v", mixed)
	}
	status := upgraded.Status()
	if !status.MixedEnabled || status.MixedPort != 7890 || status.MixedListen != "127.0.0.1" {
		t.Fatalf("legacy status mismatch: %+v", status)
	}

	next := DefaultSettings()
	if _, err := upgraded.SaveSettings(next); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	upgraded.Logs().Close()
	restarted, err := NewService(db, filepath.Join(tmp, "log3"))
	if err != nil {
		t.Fatalf("restart NewService failed: %v", err)
	}
	t.Cleanup(func() { restarted.Logs().Close() })
	if restarted.settingsSnapshot() != DefaultSettings() {
		t.Fatalf("existing settings.json must be loaded instead of legacy upgrade, got %+v", restarted.settingsSnapshot())
	}
}

func TestSettingsAPISaveValidationAndCustomMode(t *testing.T) {
	svc, _ := newSettingsTestService(t)
	handler := NewAPIHandler(svc)

	code, body := settingsRequest(t, handler, http.MethodGet, "/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/settings failed: %d %s", code, string(body))
	}
	view := decodeSettingsView(t, body)
	if view.Settings != DefaultSettings() || view.RestartRequired {
		t.Fatalf("unexpected initial settings view: %+v", view)
	}

	code, body = settingsRequest(t, handler, http.MethodPut, "/api/settings", []byte(`{"unknown_field":true}`))
	if code != http.StatusBadRequest {
		t.Fatalf("unknown field should be rejected with 400, got %d %s", code, string(body))
	}
	if strings.Contains(string(body), "unknown_field") {
		t.Fatalf("decode error must be generic, got %s", string(body))
	}

	invalidCases := []struct {
		name   string
		field  string
		mutate func(*Settings)
	}{
		{"mtu", "mtu", func(s *Settings) { s.MTU = 1279 }},
		{"log_level", "log_level", func(s *Settings) { s.LogLevel = "trace" }},
		{"ipv6_mode", "ipv6_mode", func(s *Settings) { s.IPv6Mode = "whatever" }},
		{"local_dns_leak", "local_dns", func(s *Settings) {
			s.LocalDNS = "https://secret-user:secret-pass@dns.example.com/dns-query?token=topsecret"
		}},
		{"remote_dns_scheme", "remote_dns", func(s *Settings) { s.RemoteDNS = "ftp://secret-host.example.com" }},
		{"ping_concurrency", "ping_concurrency", func(s *Settings) { s.PingConcurrency = 13 }},
		{"reserved_mixed_port", "mixed_port", func(s *Settings) { s.MixedPort = 19099 }},
		{"subscription_interval", "subscription_refresh_interval_hours", func(s *Settings) {
			s.SubscriptionRefreshIntervalHours = 8
		}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			next := DefaultSettings()
			tc.mutate(&next)
			code, body := settingsRequest(t, handler, http.MethodPut, "/api/settings", settingsJSON(t, next))
			if code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d %s", code, string(body))
			}
			var payload map[string]any
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("decode error payload failed: %v", err)
			}
			if payload["field"] != tc.field {
				t.Fatalf("expected field %q, got %v (%s)", tc.field, payload["field"], string(body))
			}
			if msg, _ := payload["error"].(string); msg == "" {
				t.Fatalf("expected non-empty error message")
			}
			if strings.Contains(string(body), "secret") || strings.Contains(string(body), "dns.example.com") || strings.Contains(string(body), "ftp://") {
				t.Fatalf("error response leaked raw DNS input: %s", string(body))
			}
			if svc.settingsSnapshot() != DefaultSettings() {
				t.Fatalf("invalid PUT must not modify persisted settings")
			}
		})
	}

	// 占住一个本地端口，验证 PUT 校验只做结构解析，不会绑定该端口。
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve local port failed: %v", err)
	}
	defer listener.Close()
	reservedPort := listener.Addr().(*net.TCPAddr).Port

	next := DefaultSettings()
	next.MTU = 1400
	next.LogLevel = "debug"
	next.BypassLAN = false
	next.SniffEnabled = false
	next.IPv6Mode = settingsIPv6ModePreferIPv6
	next.LocalDNS = "https://dns.alidns.com/dns-query"
	next.RemoteDNS = "tls://dns.google:853"
	next.FakeIPEnabled = true
	next.PingConcurrency = 3
	next.MixedEnabled = true
	next.MixedPort = reservedPort
	next.MixedAllowLAN = true
	next.NetworkSelfHeal = false
	next.SubscriptionAutoRefresh = false
	next.SubscriptionRefreshIntervalHours = 24

	code, body = settingsRequest(t, handler, http.MethodPut, "/api/settings", settingsJSON(t, next))
	if code != http.StatusOK {
		t.Fatalf("PUT /api/settings failed (%d): %s", code, string(body))
	}
	view = decodeSettingsView(t, body)
	if view.Settings != next || view.RestartRequired {
		t.Fatalf("unexpected saved settings view: %+v", view)
	}
	if svc.IsRunning() {
		t.Fatalf("saving settings must never start the core")
	}
	if svc.settingsSnapshot() != next {
		t.Fatalf("settings snapshot mismatch after save: %+v", svc.settingsSnapshot())
	}
	status := svc.Status()
	if status.Running || !status.MixedEnabled || status.MixedListen != "0.0.0.0" || status.MixedPort != reservedPort || status.SettingsRestartRequired {
		t.Fatalf("unexpected status after save: %+v", status)
	}
	conn, dialErr := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
	if dialErr != nil {
		t.Fatalf("reserved listener was disrupted during validation: %v", dialErr)
	}
	_ = conn.Close()

	cfgRaw, err := svc.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}
	if strings.Contains(string(cfgRaw), `"stack"`) {
		t.Fatalf("config must not contain deprecated stack: %s", string(cfgRaw))
	}
	cfg := decodeConfigMap(t, cfgRaw)
	logSection := configMap(t, cfg["log"], "log")
	if logSection["level"] != "debug" || logSection["timestamp"] != false {
		t.Fatalf("unexpected log config: %+v", logSection)
	}
	tun := inboundByType(t, cfg, "tun")
	if tun["mtu"].(float64) != 1400 {
		t.Fatalf("expected mtu 1400, got %v", tun["mtu"])
	}
	if addresses := configSlice(t, tun["address"], "address"); len(addresses) != 2 {
		t.Fatalf("prefer_ipv6 should keep dual-stack TUN, got %v", addresses)
	}
	mixed := inboundByType(t, cfg, "mixed")
	if mixed["listen"] != "0.0.0.0" || mixed["listen_port"].(float64) != float64(reservedPort) {
		t.Fatalf("mixed inbound mismatch: %+v", mixed)
	}
	route := configMap(t, cfg["route"], "route")
	if route["final"] != "direct" || route["default_domain_resolver"] != "bootstrap-dns" {
		t.Fatalf("unexpected direct route: %+v", route)
	}
	routeRules := configSlice(t, route["rules"], "rules")
	if len(routeRules) != 1 {
		t.Fatalf("sniff disabled + bypass LAN disabled should leave only hijack-dns, got %v", routeRules)
	}
	onlyRule := routeRules[0].(map[string]any)
	if onlyRule["protocol"] != "dns" || onlyRule["action"] != "hijack-dns" {
		t.Fatalf("unexpected remaining route rule: %+v", onlyRule)
	}
	if _, exists := onlyRule["sniff"]; exists {
		t.Fatalf("sniff rule should be omitted when sniff disabled")
	}

	dns := configMap(t, cfg["dns"], "dns")
	if dns["final"] != "local-dns" || dns["strategy"] != "prefer_ipv6" {
		t.Fatalf("unexpected direct DNS config: %+v", dns)
	}
	if len(configSlice(t, dns["servers"], "servers")) != 2 {
		t.Fatalf("direct mode should include local DNS + bootstrap only")
	}
	local := serverByTag(t, dns, "local-dns")
	if local["type"] != "https" || local["server"] != "dns.alidns.com" || local["server_port"].(float64) != 443 || local["path"] != "/dns-query" || local["domain_resolver"] != "bootstrap-dns" {
		t.Fatalf("unexpected DoH local server: %+v", local)
	}
	if _, hasDetour := local["detour"]; hasDetour {
		t.Fatalf("local primary DNS must not use proxy detour: %+v", local)
	}
	if tlsCfg, ok := local["tls"].(map[string]any); !ok || tlsCfg["enabled"] != true {
		t.Fatalf("DoH local server must enable tls: %+v", local)
	}
	bootstrap := serverByTag(t, dns, "bootstrap-dns")
	if bootstrap["type"] != "udp" || bootstrap["server"] != "223.5.5.5" || bootstrap["server_port"].(float64) != 53 {
		t.Fatalf("unexpected bootstrap DNS server: %+v", bootstrap)
	}

	// Custom 模式：设置保存/重置都不得改写 config.json，也不得切换代理模式。
	custom := `{"log":{"level":"warn"},"inbounds":[{"type":"mixed","tag":"mixed-in","listen":"127.0.0.1","listen_port":7890}],"outbounds":[{"type":"direct","tag":"direct"}]}`
	if _, err := svc.SaveConfig(custom); err != nil {
		t.Fatalf("SaveConfig custom failed: %v", err)
	}
	before, err := os.ReadFile(svc.configPath)
	if err != nil {
		t.Fatalf("read custom config failed: %v", err)
	}
	customSettings := DefaultSettings()
	customSettings.MixedEnabled = true
	customSettings.MixedPort = 12345
	customSettings.SubscriptionAutoRefresh = false
	customSettings.SubscriptionRefreshIntervalHours = 12
	code, body = settingsRequest(t, handler, http.MethodPut, "/api/settings", settingsJSON(t, customSettings))
	if code != http.StatusOK {
		t.Fatalf("PUT settings in custom mode failed (%d): %s", code, string(body))
	}
	view = decodeSettingsView(t, body)
	if view.Settings != customSettings || view.RestartRequired {
		t.Fatalf("unexpected custom mode view: %+v", view)
	}
	after, err := os.ReadFile(svc.configPath)
	if err != nil {
		t.Fatalf("read custom config after save failed: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("saving settings must not rewrite custom config")
	}
	if svc.IsRunning() {
		t.Fatalf("custom mode settings save must not start core")
	}
	status = svc.Status()
	if status.Mode != ModeCustom || !status.MixedEnabled || status.MixedPort != 7890 || status.MixedListen != "127.0.0.1" {
		t.Fatalf("custom status must reflect custom config, got %+v", status)
	}

	code, body = settingsRequest(t, handler, http.MethodPost, "/api/settings/reset", nil)
	if code != http.StatusOK {
		t.Fatalf("POST /api/settings/reset failed (%d): %s", code, string(body))
	}
	view = decodeSettingsView(t, body)
	if view.Settings != DefaultSettings() || view.RestartRequired {
		t.Fatalf("unexpected reset view: %+v", view)
	}
	afterReset, err := os.ReadFile(svc.configPath)
	if err != nil {
		t.Fatalf("read custom config after reset failed: %v", err)
	}
	if !bytes.Equal(before, afterReset) {
		t.Fatalf("reset settings must not rewrite custom config")
	}
	status = svc.Status()
	if status.Mode != ModeCustom || status.MixedPort != 7890 || status.SettingsRestartRequired {
		t.Fatalf("custom status after reset mismatch: %+v", status)
	}
	if svc.IsRunning() {
		t.Fatalf("reset settings must not start core")
	}
}

func TestSettingsResetPreservesProfilesAndRules(t *testing.T) {
	svc, _ := newSettingsTestService(t)
	nodeRaw := json.RawMessage(`{"type":"socks","tag":"proxy","server":"127.0.0.1","server_port":1080}`)
	added, _, err := svc.profiles.AddManualNodes([]Node{{
		Name: "Test Socks", Type: "socks", Server: "127.0.0.1", Port: 1080, Outbound: nodeRaw,
	}})
	if err != nil || len(added) != 1 {
		t.Fatalf("AddManualNodes failed: %v", err)
	}
	rules := []RoutingRule{{
		ID: "rule_test_domain", Enabled: true, MatchType: RuleMatchDomain, Value: "example.org", Action: RuleActionDirect,
	}}
	if _, err := svc.profiles.SetRoutingRules(rules); err != nil {
		t.Fatalf("SetRoutingRules failed: %v", err)
	}

	next := DefaultSettings()
	next.MTU = 1380
	next.FakeIPEnabled = true
	next.MixedEnabled = true
	next.MixedPort = 10820
	if view, err := svc.SaveSettings(next); err != nil || !view.Settings.FakeIPEnabled {
		t.Fatalf("SaveSettings failed: %v %+v", err, view)
	}
	view, err := svc.ResetSettings()
	if err != nil {
		t.Fatalf("ResetSettings failed: %v", err)
	}
	if view.Settings != DefaultSettings() {
		t.Fatalf("reset must restore default settings, got %+v", view.Settings)
	}
	state := svc.profiles.Snapshot()
	if state.Mode != ModeRule || len(state.Nodes) != 1 || len(state.RoutingRules) != 1 || state.RoutingRules[0].Value != "example.org" {
		t.Fatalf("reset settings must preserve profiles, nodes and rules: %+v", state)
	}

	cfgRaw, err := svc.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}
	cfg := decodeConfigMap(t, cfgRaw)
	tun := inboundByType(t, cfg, "tun")
	if tun["mtu"].(float64) != 1500 {
		t.Fatalf("reset should regenerate config with default mtu 1500, got %v", tun["mtu"])
	}
	for _, item := range configSlice(t, cfg["inbounds"], "inbounds") {
		if item.(map[string]any)["type"] == "mixed" {
			t.Fatalf("reset should omit disabled mixed inbound")
		}
	}
	dns := configMap(t, cfg["dns"], "dns")
	for _, item := range configSlice(t, dns["servers"], "servers") {
		if item.(map[string]any)["tag"] == "fakeip" {
			t.Fatalf("reset should disable FakeIP in generated config")
		}
	}
}

func TestSettingsDNSProtocolsAndBootstrap(t *testing.T) {
	t.Run("bare and explicit protocols", func(t *testing.T) {
		settings := DefaultSettings()
		settings.LocalDNS = "1.1.1.1"
		settings.RemoteDNS = "tcp://[2606:4700:4700::1111]:5353"
		_, cfg := buildSettingsTestConfig(t, ModeRule, settings, nil)
		dns := configMap(t, cfg["dns"], "dns")
		if len(configSlice(t, dns["servers"], "servers")) != 2 {
			t.Fatalf("expected exactly local + remote servers, got %v", dns["servers"])
		}
		local := serverByTag(t, dns, "local-dns")
		if local["type"] != "udp" || local["server"] != "1.1.1.1" || local["server_port"].(float64) != 53 {
			t.Fatalf("unexpected bare IPv4 local DNS: %+v", local)
		}
		if _, ok := local["tls"]; ok {
			t.Fatalf("plain UDP DNS must not carry tls: %+v", local)
		}
		if _, ok := local["domain_resolver"]; ok {
			t.Fatalf("IP DNS must not carry domain_resolver: %+v", local)
		}
		remote := serverByTag(t, dns, "remote-dns")
		if remote["type"] != "tcp" || remote["server"] != "2606:4700:4700::1111" || remote["server_port"].(float64) != 5353 || remote["detour"] != "proxy" {
			t.Fatalf("unexpected TCP remote DNS: %+v", remote)
		}
	})

	t.Run("dot and doh defaults", func(t *testing.T) {
		settings := DefaultSettings()
		settings.LocalDNS = "tls://2606:4700:4700::1111"
		settings.RemoteDNS = "https://dns.google/dns-query"
		_, cfg := buildSettingsTestConfig(t, ModeRule, settings, nil)
		dns := configMap(t, cfg["dns"], "dns")
		local := serverByTag(t, dns, "local-dns")
		if local["type"] != "tls" || local["server"] != "2606:4700:4700::1111" || local["server_port"].(float64) != 853 {
			t.Fatalf("unexpected DoT local DNS: %+v", local)
		}
		if tlsCfg, ok := local["tls"].(map[string]any); !ok || tlsCfg["enabled"] != true {
			t.Fatalf("DoT local DNS must enable tls: %+v", local)
		}
		if _, ok := local["path"]; ok {
			t.Fatalf("DoT server must not include https path: %+v", local)
		}
		if _, ok := local["detour"]; ok {
			t.Fatalf("local DNS must not use proxy detour: %+v", local)
		}
		remote := serverByTag(t, dns, "remote-dns")
		if remote["type"] != "https" || remote["server"] != "dns.google" || remote["server_port"].(float64) != 443 || remote["path"] != "/dns-query" || remote["domain_resolver"] != "bootstrap-dns" || remote["detour"] != "proxy" {
			t.Fatalf("unexpected DoH remote DNS: %+v", remote)
		}
		if tlsCfg, ok := remote["tls"].(map[string]any); !ok || tlsCfg["enabled"] != true {
			t.Fatalf("DoH remote DNS must enable tls: %+v", remote)
		}
		bootstrap := serverByTag(t, dns, "bootstrap-dns")
		if bootstrap["type"] != "udp" || bootstrap["server"] != "223.5.5.5" || bootstrap["server_port"].(float64) != 53 {
			t.Fatalf("unexpected bootstrap server: %+v", bootstrap)
		}
		if route := configMap(t, cfg["route"], "route"); route["default_domain_resolver"] != "local-dns" {
			t.Fatalf("IP local DNS should stay default resolver, got %v", route["default_domain_resolver"])
		}
	})

	t.Run("doh custom path and ipv6 explicit port", func(t *testing.T) {
		settings := DefaultSettings()
		settings.LocalDNS = "https://[2606:4700:4700::1111]:8443/custom"
		settings.RemoteDNS = "https://1.1.1.1"
		_, cfg := buildSettingsTestConfig(t, ModeRule, settings, nil)
		dns := configMap(t, cfg["dns"], "dns")
		local := serverByTag(t, dns, "local-dns")
		if local["server"] != "2606:4700:4700::1111" || local["server_port"].(float64) != 8443 || local["path"] != "/custom" {
			t.Fatalf("unexpected DoH IPv6 local DNS: %+v", local)
		}
		remote := serverByTag(t, dns, "remote-dns")
		if remote["server"] != "1.1.1.1" || remote["server_port"].(float64) != 443 || remote["path"] != "/dns-query" || remote["detour"] != "proxy" {
			t.Fatalf("unexpected default-port DoH remote DNS: %+v", remote)
		}
		if len(configSlice(t, dns["servers"], "servers")) != 2 {
			t.Fatalf("IP-only DNS should not add bootstrap")
		}
	})

	t.Run("domain local and remote bootstrap", func(t *testing.T) {
		settings := DefaultSettings()
		settings.LocalDNS = "tls://dns.alidns.com"
		settings.RemoteDNS = "https://dns.google/dns-query"
		_, cfg := buildSettingsTestConfig(t, ModeRule, settings, nil)
		dns := configMap(t, cfg["dns"], "dns")
		if len(configSlice(t, dns["servers"], "servers")) != 3 {
			t.Fatalf("expected local + remote + single bootstrap, got %v", dns["servers"])
		}
		local := serverByTag(t, dns, "local-dns")
		if local["domain_resolver"] != "bootstrap-dns" || local["type"] != "tls" || local["server_port"].(float64) != 853 {
			t.Fatalf("unexpected domain local DNS: %+v", local)
		}
		remote := serverByTag(t, dns, "remote-dns")
		if remote["domain_resolver"] != "bootstrap-dns" || remote["type"] != "https" || remote["path"] != "/dns-query" {
			t.Fatalf("unexpected domain remote DNS: %+v", remote)
		}
		route := configMap(t, cfg["route"], "route")
		if route["default_domain_resolver"] != "bootstrap-dns" {
			t.Fatalf("domain local DNS must use IP bootstrap as route default resolver, got %v", route["default_domain_resolver"])
		}
	})

	t.Run("domain remote only keeps local default resolver", func(t *testing.T) {
		settings := DefaultSettings()
		settings.LocalDNS = "udp://223.5.5.5"
		settings.RemoteDNS = "https://dns.google:8443/resolve"
		_, cfg := buildSettingsTestConfig(t, ModeRule, settings, nil)
		dns := configMap(t, cfg["dns"], "dns")
		if len(configSlice(t, dns["servers"], "servers")) != 3 {
			t.Fatalf("expected bootstrap server for domain remote DNS")
		}
		remote := serverByTag(t, dns, "remote-dns")
		if remote["domain_resolver"] != "bootstrap-dns" || remote["server_port"].(float64) != 8443 || remote["path"] != "/resolve" || remote["detour"] != "proxy" {
			t.Fatalf("unexpected domain remote DNS: %+v", remote)
		}
		route := configMap(t, cfg["route"], "route")
		if route["default_domain_resolver"] != "local-dns" {
			t.Fatalf("IP local DNS should remain default resolver, got %v", route["default_domain_resolver"])
		}
	})

	t.Run("direct config with domain local DNS", func(t *testing.T) {
		settings := DefaultSettings()
		settings.LocalDNS = "https://dns.alidns.com/dns-query"
		raw, err := buildDirectConfigJSON(settings)
		if err != nil {
			t.Fatalf("buildDirectConfigJSON failed: %v", err)
		}
		if _, _, err := (&Service{}).parseAndFormatConfig(raw); err != nil {
			t.Fatalf("direct config with domain DoH failed structural validation: %v", err)
		}
		cfg := decodeConfigMap(t, raw)
		dns := configMap(t, cfg["dns"], "dns")
		if dns["final"] != "local-dns" || len(configSlice(t, dns["servers"], "servers")) != 2 {
			t.Fatalf("unexpected direct DNS with bootstrap: %+v", dns)
		}
		if serverByTag(t, dns, "local-dns")["domain_resolver"] != "bootstrap-dns" {
			t.Fatalf("direct local domain DNS missing bootstrap domain_resolver")
		}
		route := configMap(t, cfg["route"], "route")
		if route["default_domain_resolver"] != "bootstrap-dns" {
			t.Fatalf("direct route default resolver mismatch: %v", route["default_domain_resolver"])
		}
	})
}

func TestSettingsDNSParsingSanitizedErrors(t *testing.T) {
	raw := "https://user:secret@dns.example.com/dns-query?token=topsecret"
	if _, err := parseDNSEndpoint(raw, "local-dns"); err == nil {
		t.Fatalf("expected invalid DNS URL error")
	} else if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "dns.example.com") || strings.Contains(err.Error(), "https://") {
		t.Fatalf("parse error leaked raw input: %v", err)
	}
	invalid := []string{
		"", "dns.google", "dns.google:53", "ftp://1.1.1.1", "udp://1.1.1.1:0", "udp://1.1.1.1:70000",
		"tls://1.1.1.1/path", "https://1.1.1.1/dns-query?x=1", "https://user@1.1.1.1", "https://bad host/dns-query",
		"https://dns.google/dns-query#frag", "1.1.1.1:abc", "[2001:db8::1", "udp://1.1.1.1:",
	}
	for _, input := range invalid {
		if _, err := parseDNSEndpoint(input, "local-dns"); err == nil {
			t.Fatalf("expected invalid DNS input to fail: %q", input)
		}
	}
	validCases := []struct {
		raw      string
		protocol string
		server   string
		port     int
		path     string
		domain   bool
	}{
		{"1.1.1.1", "udp", "1.1.1.1", 53, "", false},
		{"1.1.1.1:5353", "udp", "1.1.1.1", 5353, "", false},
		{"2606:4700:4700::1111", "udp", "2606:4700:4700::1111", 53, "", false},
		{"[2606:4700:4700::1111]:853", "udp", "2606:4700:4700::1111", 853, "", false},
		{"udp://1.1.1.1", "udp", "1.1.1.1", 53, "", false},
		{"tcp://dns.example.com", "tcp", "dns.example.com", 53, "", true},
		{"tls://dns.example.com:8853", "tls", "dns.example.com", 8853, "", true},
		{"https://dns.example.com", "https", "dns.example.com", 443, "/dns-query", true},
		{"https://1.1.1.1:8443/custom", "https", "1.1.1.1", 8443, "/custom", false},
	}
	for _, tc := range validCases {
		ep, err := parseDNSEndpoint(tc.raw, "test-dns")
		if err != nil {
			t.Fatalf("parseDNSEndpoint(%q) failed: %v", tc.raw, err)
		}
		if ep.protocol != tc.protocol || ep.server != tc.server || ep.port != tc.port || ep.path != tc.path || ep.hostIsDomain != tc.domain {
			t.Fatalf("parseDNSEndpoint(%q) mismatch: %+v", tc.raw, ep)
		}
	}
}

func TestSettingsFakeIPAndIPv6Modes(t *testing.T) {
	rules := []RoutingRule{{
		ID: "r_direct_cn", Enabled: true, MatchType: RuleMatchDomain, Value: "cn.example.com", Action: RuleActionDirect,
	}}
	t.Run("fakeip rule mode ordering and memory only", func(t *testing.T) {
		settings := DefaultSettings()
		settings.FakeIPEnabled = true
		raw, cfg := buildSettingsTestConfig(t, ModeRule, settings, rules)
		if strings.Contains(string(raw), "cache_file") || strings.Contains(string(raw), `"experimental"`) {
			t.Fatalf("FakeIP must be memory-only without experimental cache_file: %s", string(raw))
		}
		dns := configMap(t, cfg["dns"], "dns")
		if dns["final"] != "remote-dns" {
			t.Fatalf("FakeIP must never be DNS final, got %v", dns["final"])
		}
		fake := serverByTag(t, dns, "fakeip")
		if fake["type"] != "fakeip" || fake["inet4_range"] != "198.18.0.0/15" || fake["inet6_range"] != "2001:2::/48" {
			t.Fatalf("unexpected FakeIP server: %+v", fake)
		}
		if _, exists := fake["server"]; exists {
			t.Fatalf("FakeIP server must not include an upstream server address: %+v", fake)
		}
		dnsRules := configSlice(t, dns["rules"], "rules")
		if len(dnsRules) < 3 {
			t.Fatalf("expected direct/CN, fallback and FakeIP DNS rules, got %v", dnsRules)
		}
		last := dnsRules[len(dnsRules)-1].(map[string]any)
		if last["server"] != "fakeip" {
			t.Fatalf("FakeIP DNS rule must be last, got %+v", last)
		}
		queryTypes := configSlice(t, last["query_type"], "query_type")
		if len(queryTypes) != 2 || queryTypes[0] != "A" || queryTypes[1] != "AAAA" {
			t.Fatalf("unexpected FakeIP query types: %v", queryTypes)
		}
		sawDirectBefore := false
		sawFallbackBefore := false
		for i, item := range dnsRules[:len(dnsRules)-1] {
			rule := item.(map[string]any)
			if i == 0 {
				vals := configSlice(t, rule["domain"], "domain")
				if len(vals) == 1 && vals[0] == "cn.example.com" && rule["server"] == "local-dns" {
					sawDirectBefore = true
				}
			}
			if suffixes, ok := rule["domain_suffix"].([]any); ok && len(suffixes) > 0 && rule["server"] == "local-dns" {
				sawFallbackBefore = true
			}
		}
		if !sawDirectBefore || !sawFallbackBefore {
			t.Fatalf("direct/CN and fallback DNS rules must precede FakeIP: %v", dnsRules)
		}
		route := configMap(t, cfg["route"], "route")
		if route["final"] != "proxy" || route["default_domain_resolver"] != "local-dns" {
			t.Fatalf("unexpected rule route: %+v", route)
		}
	})

	t.Run("fakeip ignored outside rule mode", func(t *testing.T) {
		settings := DefaultSettings()
		settings.FakeIPEnabled = true
		directRaw, err := buildDirectConfigJSON(settings)
		if err != nil {
			t.Fatalf("buildDirectConfigJSON failed: %v", err)
		}
		if strings.Contains(string(directRaw), "fakeip") {
			t.Fatalf("direct mode must ignore FakeIP settings")
		}
		_, globalCfg := buildSettingsTestConfig(t, ModeGlobal, settings, nil)
		globalDNS := configMap(t, globalCfg["dns"], "dns")
		for _, item := range configSlice(t, globalDNS["servers"], "servers") {
			if item.(map[string]any)["tag"] == "fakeip" {
				t.Fatalf("global mode must ignore FakeIP settings")
			}
		}
		if _, exists := globalDNS["rules"]; exists {
			t.Fatalf("global mode should not add FakeIP DNS rules: %+v", globalDNS)
		}
	})

	t.Run("fakeip respects disable ipv6", func(t *testing.T) {
		settings := DefaultSettings()
		settings.FakeIPEnabled = true
		settings.IPv6Mode = settingsIPv6ModeDisableIPv6
		raw, cfg := buildSettingsTestConfig(t, ModeRule, settings, rules)
		if !strings.Contains(string(raw), "198.18.0.0/15") {
			t.Fatalf("disable IPv6 + FakeIP must keep IPv4 range")
		}
		dns := configMap(t, cfg["dns"], "dns")
		fake := serverByTag(t, dns, "fakeip")
		if _, exists := fake["inet6_range"]; exists {
			t.Fatalf("disable IPv6 must omit FakeIP inet6_range: %+v", fake)
		}
		if dns["strategy"] != "ipv4_only" {
			t.Fatalf("disable IPv6 must force ipv4_only strategy, got %v", dns["strategy"])
		}
		dnsRules := configSlice(t, dns["rules"], "rules")
		last := dnsRules[len(dnsRules)-1].(map[string]any)
		queryTypes := configSlice(t, last["query_type"], "query_type")
		if len(queryTypes) != 1 || queryTypes[0] != "A" {
			t.Fatalf("disable IPv6 FakeIP rule should only query A, got %v", queryTypes)
		}
		tun := inboundByType(t, cfg, "tun")
		addresses := configSlice(t, tun["address"], "address")
		if len(addresses) != 1 || addresses[0] != "172.19.0.1/30" {
			t.Fatalf("disable IPv6 TUN must be IPv4-only: %v", addresses)
		}
		for _, item := range configSlice(t, tun["route_exclude_address"], "route_exclude_address") {
			if strings.Contains(item.(string), ":") {
				t.Fatalf("disable IPv6 TUN must omit IPv6 exclusions: %v", tun["route_exclude_address"])
			}
		}
	})

	t.Run("ipv6 mode mapping", func(t *testing.T) {
		cases := []struct {
			mode     string
			strategy string
			dual     bool
		}{
			{settingsIPv6ModeIPv4Only, "ipv4_only", true},
			{settingsIPv6ModeDisableIPv6, "ipv4_only", false},
			{settingsIPv6ModePreferIPv4, "prefer_ipv4", true},
			{settingsIPv6ModePreferIPv6, "prefer_ipv6", true},
		}
		for _, tc := range cases {
			settings := DefaultSettings()
			settings.IPv6Mode = tc.mode
			raw, err := buildDirectConfigJSON(settings)
			if err != nil {
				t.Fatalf("buildDirectConfigJSON(%s) failed: %v", tc.mode, err)
			}
			if _, _, err := (&Service{}).parseAndFormatConfig(raw); err != nil {
				t.Fatalf("config for %s failed structural validation: %v", tc.mode, err)
			}
			cfg := decodeConfigMap(t, raw)
			dns := configMap(t, cfg["dns"], "dns")
			if dns["strategy"] != tc.strategy {
				t.Fatalf("mode %s: expected strategy %s, got %v", tc.mode, tc.strategy, dns["strategy"])
			}
			tun := inboundByType(t, cfg, "tun")
			addresses := configSlice(t, tun["address"], "address")
			wantLen := 1
			if tc.dual {
				wantLen = 2
			}
			if len(addresses) != wantLen {
				t.Fatalf("mode %s: expected %d TUN addresses, got %v", tc.mode, wantLen, addresses)
			}
			if _, hasStack := tun["stack"]; hasStack {
				t.Fatalf("mode %s: deprecated stack must not be generated", tc.mode)
			}
		}
	})
}

func TestSettingsStorePerFieldFallback(t *testing.T) {
	tmp := t.TempDir()
	db := filepath.Join(tmp, "db")
	first, err := NewService(db, filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	first.Logs().Close()
	settingsPath := filepath.Join(db, settingsFileName)

	payload := `{"version":99,"mtu":"bad","log_level":"trace","bypass_lan":false,"ping_concurrency":4,"mixed_port":19099,"ipv6_mode":"prefer_ipv6","unknown":"ignored"}`
	if err := os.WriteFile(settingsPath, []byte(payload), 0o600); err != nil {
		t.Fatalf("write malformed settings failed: %v", err)
	}
	second, err := NewService(db, filepath.Join(tmp, "log2"))
	if err != nil {
		t.Fatalf("NewService with fallback settings failed: %v", err)
	}
	got := second.settingsSnapshot()
	if got.MTU != 1500 || got.LogLevel != "info" || got.BypassLAN != false || got.PingConcurrency != 4 || got.MixedPort != 10808 || got.IPv6Mode != settingsIPv6ModePreferIPv6 {
		t.Fatalf("per-field fallback mismatch: %+v", got)
	}
	entries, _, _ := second.Logs().Since(0, 100)
	logText := fmt.Sprint(entries)
	if !strings.Contains(logText, "settings load warning") {
		t.Fatalf("expected sanitized settings load warning in logs, got %s", logText)
	}
	second.Logs().Close()

	if err := os.WriteFile(settingsPath, []byte("{bad"), 0o600); err != nil {
		t.Fatalf("write corrupt settings failed: %v", err)
	}
	third, err := NewService(db, filepath.Join(tmp, "log3"))
	if err != nil {
		t.Fatalf("NewService with corrupt settings failed: %v", err)
	}
	t.Cleanup(func() { third.Logs().Close() })
	if third.settingsSnapshot() != DefaultSettings() {
		t.Fatalf("corrupt settings.json must fall back to defaults, got %+v", third.settingsSnapshot())
	}
	entries, _, _ = third.Logs().Since(0, 100)
	if !strings.Contains(fmt.Sprint(entries), "settings load warning") {
		t.Fatalf("expected warning for corrupt settings.json")
	}
}

func TestSettingsRuntimeApplyAndRestartRequired(t *testing.T) {
	svc, _ := newSettingsTestService(t)

	active := DefaultSettings()
	active.NetworkSelfHeal = false
	svc.mu.Lock()
	svc.running = true
	svc.activeSettings = active
	svc.activeSettingsSet = true
	svc.activeMixed = settingsMixedInfo(active)
	svc.activeMixedSet = true
	svc.mu.Unlock()
	t.Cleanup(func() {
		svc.stopNetworkMonitor()
		svc.mu.Lock()
		svc.running = false
		svc.activeSettings = Settings{}
		svc.activeSettingsSet = false
		svc.activeMixed = mixedInboundInfo{}
		svc.activeMixedSet = false
		svc.mu.Unlock()
	})

	if got := svc.localProxyURLForFetch(); got != "" {
		t.Fatalf("disabled mixed inbound must not expose local proxy, got %q", got)
	}

	immediate := active
	immediate.PingConcurrency = 3
	immediate.SubscriptionAutoRefresh = false
	immediate.SubscriptionRefreshIntervalHours = 24
	view, err := svc.SaveSettings(immediate)
	if err != nil {
		t.Fatalf("SaveSettings immediate changes failed: %v", err)
	}
	if view.RestartRequired {
		t.Fatalf("non-restart settings should not require restart: %+v", view)
	}
	if got := svc.pingJobs.currentConcurrency(); got != 3 {
		t.Fatalf("ping concurrency should apply immediately, got %d", got)
	}
	status := svc.Status()
	if status.SettingsRestartRequired || status.MixedEnabled {
		t.Fatalf("unexpected status after immediate settings: %+v", status)
	}

	mixed := immediate
	mixed.MixedEnabled = true
	mixed.MixedPort = 10808
	view, err = svc.SaveSettings(mixed)
	if err != nil {
		t.Fatalf("SaveSettings mixed change failed: %v", err)
	}
	if !view.RestartRequired {
		t.Fatalf("changing mixed settings while running must require restart")
	}
	if got := svc.localProxyURLForFetch(); got != "" {
		t.Fatalf("new mixed port must not apply before restart, got %q", got)
	}
	status = svc.Status()
	if !status.SettingsRestartRequired || status.MixedEnabled {
		t.Fatalf("status should expose active mixed=off and restart required: %+v", status)
	}

	view, err = svc.SaveSettings(immediate)
	if err != nil {
		t.Fatalf("SaveSettings revert failed: %v", err)
	}
	if view.RestartRequired {
		t.Fatalf("reverting pending restart fields should clear restart flag: %+v", view)
	}

	// 生效中的混合入站开启时，订阅/规则下载回退地址来自运行时端口。
	activeOn := active
	activeOn.MixedEnabled = true
	activeOn.MixedPort = 10808
	activeOn.MixedAllowLAN = true
	svc.mu.Lock()
	svc.activeSettings = activeOn
	svc.activeMixed = settingsMixedInfo(activeOn)
	svc.mu.Unlock()
	if got := svc.localProxyURLForFetch(); got != "http://127.0.0.1:10808" {
		t.Fatalf("enabled active mixed proxy fallback mismatch: %q", got)
	}

	// 自定义配置只看自定义配置自身混合入站，且非回环/未指定监听不可回退。
	if _, err := svc.profiles.SetSelection(ModeCustom, ""); err != nil {
		t.Fatalf("SetSelection custom failed: %v", err)
	}
	svc.mu.Lock()
	svc.activeMixed = mixedInboundInfo{Enabled: true, Listen: "192.168.1.20", Port: 7890, LoopbackCapable: false}
	svc.mu.Unlock()
	if got := svc.localProxyURLForFetch(); got != "" {
		t.Fatalf("non-loopback custom mixed must not be used as local proxy fallback, got %q", got)
	}
	svc.mu.Lock()
	svc.activeMixed = mixedInboundInfo{Enabled: true, Listen: "0.0.0.0", Port: 7890, LoopbackCapable: true}
	svc.mu.Unlock()
	if got := svc.localProxyURLForFetch(); got != "http://127.0.0.1:7890" {
		t.Fatalf("loopback-capable custom mixed fallback mismatch: %q", got)
	}
}

func TestRunWithProxyFallbackRespectsEmptyAddress(t *testing.T) {
	directErr := errors.New("direct failed")
	proxyCalled := false
	err := runWithProxyFallback("", func(transport *http.Transport) error {
		if transport != nil {
			proxyCalled = true
			return nil
		}
		return directErr
	})
	if !errors.Is(err, directErr) || proxyCalled {
		t.Fatalf("empty proxy address must not use fallback: err=%v proxyCalled=%v", err, proxyCalled)
	}

	proxyCalled = false
	err = runWithProxyFallback("http://127.0.0.1:7890", func(transport *http.Transport) error {
		if transport == nil {
			return directErr
		}
		proxyCalled = true
		if transport.Proxy == nil {
			t.Fatalf("proxy transport must have Proxy configured")
		}
		return nil
	})
	if err != nil || !proxyCalled {
		t.Fatalf("configured proxy fallback should run and succeed: err=%v proxyCalled=%v", err, proxyCalled)
	}

	invalidProxyCalled := false
	err = runWithProxyFallback("://bad", func(transport *http.Transport) error {
		if transport != nil {
			invalidProxyCalled = true
			return nil
		}
		return directErr
	})
	if !errors.Is(err, directErr) || invalidProxyCalled {
		t.Fatalf("invalid proxy address must not be used: err=%v proxyCalled=%v", err, invalidProxyCalled)
	}
}
