package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sagernet/sing-box/option"
)

func TestClashRuntimeLoopbackAndSecret(t *testing.T) {
	rt, err := newClashRuntime()
	if err != nil {
		t.Fatalf("newClashRuntime failed: %v", err)
	}
	if !strings.HasPrefix(rt.address, "127.0.0.1:") {
		t.Fatalf("expected loopback controller, got %q", rt.address)
	}
	host, port, err := net.SplitHostPort(rt.address)
	if err != nil || host != "127.0.0.1" || port == "" {
		t.Fatalf("invalid controller address %q: %v", rt.address, err)
	}
	if len(rt.secret) != 64 {
		t.Fatalf("expected 32-byte hex secret, got %d chars", len(rt.secret))
	}
	if strings.Contains(rt.address, rt.secret) {
		t.Fatalf("secret must not appear in controller address")
	}
	other, err := newClashRuntime()
	if err != nil {
		t.Fatalf("second newClashRuntime failed: %v", err)
	}
	if other.secret == rt.secret {
		t.Fatalf("expected a fresh random secret for each runtime")
	}
}

func TestApplyClashAPIOptionsForcesLoopbackFields(t *testing.T) {
	options := option.Options{
		Experimental: &option.ExperimentalOptions{
			ClashAPI: &option.ClashAPIOptions{
				ExternalController:               "0.0.0.0:9090",
				ExternalUI:                       "/tmp/ui",
				Secret:                           "user-secret",
				AccessControlAllowOrigin:         []string{"*"},
				AccessControlAllowPrivateNetwork: true,
			},
		},
	}
	rt := &clashRuntime{address: "127.0.0.1:19091", secret: "runtime-secret"}
	applyClashAPIOptions(&options, rt)
	if options.Experimental == nil || options.Experimental.ClashAPI == nil {
		t.Fatalf("expected clash api options to be injected")
	}
	api := options.Experimental.ClashAPI
	if api.ExternalController != "127.0.0.1:19091" || api.Secret != "runtime-secret" {
		t.Fatalf("expected loopback controller and runtime secret, got %+v", api)
	}
	if api.ExternalUI != "" || len(api.AccessControlAllowOrigin) != 0 || api.AccessControlAllowPrivateNetwork {
		t.Fatalf("expected external UI/CORS to be cleared, got %+v", api)
	}

	clearClashAPIOptions(&options)
	if options.Experimental != nil {
		t.Fatalf("expected empty experimental options to be removed")
	}

	withCache := option.Options{
		Experimental: &option.ExperimentalOptions{
			CacheFile: &option.CacheFileOptions{Enabled: true},
			ClashAPI:  &option.ClashAPIOptions{ExternalController: "0.0.0.0:9090"},
		},
	}
	clearClashAPIOptions(&withCache)
	if withCache.Experimental == nil || withCache.Experimental.CacheFile == nil || withCache.Experimental.ClashAPI != nil {
		t.Fatalf("expected only clash api to be cleared while preserving other experimental fields")
	}
}

func TestMapClashConnections(t *testing.T) {
	now := time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)
	idOldest := "11111111-1111-4111-8111-111111111111"
	idMiddle := "22222222-2222-4222-8222-222222222222"
	idNewest := "33333333-3333-4333-8333-333333333333"

	raw := &clashConnectionsResponse{
		DownloadTotal: 999,
		UploadTotal:   888,
		Connections: []clashConnection{
			{
				ID: idOldest,
				Metadata: clashConnectionMetadata{
					Network:         "tcp",
					DestinationIP:   "93.184.216.34",
					DestinationPort: "443",
					Host:            "example.com",
				},
				Upload:   100,
				Download: 200,
				Start:    now.Add(-2 * time.Minute).Format(time.RFC3339Nano),
				Chains:   []string{"proxy"},
				Rule:     "domain:example.com => reject",
			},
			{
				ID: idMiddle,
				Metadata: clashConnectionMetadata{
					Network:         "udp",
					DestinationIP:   "1.1.1.1",
					DestinationPort: "53",
				},
				Upload:   1,
				Download: 2,
				Start:    now.Add(-1 * time.Minute).Format(time.RFC3339Nano),
				Chains:   []string{"direct"},
				Rule:     "final",
			},
			{
				ID: idNewest,
				Metadata: clashConnectionMetadata{
					Network:         "tcp",
					DestinationIP:   "10.0.0.8",
					DestinationPort: "8080",
					Host:            "new.example",
				},
				Upload:   3,
				Download: 4,
				Start:    now.Add(-10 * time.Second).Format(time.RFC3339Nano),
				Chains:   []string{"proxy"},
				Rule:     "geosite:cn => route",
			},
		},
	}

	got := mapClashConnections(raw, "节点A", now)
	if len(got) != 3 {
		t.Fatalf("expected 3 connections, got %d", len(got))
	}
	if got[0].ID != idNewest || got[1].ID != idMiddle || got[2].ID != idOldest {
		t.Fatalf("expected newest-first order, got %q, %q, %q", got[0].ID, got[1].ID, got[2].ID)
	}
	proxy := got[2]
	if proxy.Outbound != "节点A" || proxy.OutboundTag != "proxy" || len(proxy.Chain) != 1 || proxy.Chain[0] != "节点A" {
		t.Fatalf("unexpected proxy mapping: %+v", proxy)
	}
	if proxy.Host != "example.com" || proxy.DestinationPort != 443 || proxy.Network != "tcp" {
		t.Fatalf("unexpected target mapping: %+v", proxy)
	}
	if proxy.Rule != "domain:example.com => reject" || proxy.RuleAction != "reject" {
		t.Fatalf("unexpected rule mapping: %+v", proxy)
	}
	if proxy.UploadBytes != 100 || proxy.DownloadBytes != 200 || proxy.DurationMS != 120000 {
		t.Fatalf("unexpected counters/duration: %+v", proxy)
	}
	direct := got[1]
	if direct.Outbound != "直连" || direct.OutboundTag != "direct" || direct.Host != "1.1.1.1" || direct.DestinationPort != 53 || direct.Network != "udp" {
		t.Fatalf("unexpected direct mapping: %+v", direct)
	}
	if direct.Rule != "final" || direct.RuleAction != "" || direct.DurationMS != 60000 {
		t.Fatalf("unexpected direct rule/duration: %+v", direct)
	}
}

func TestConnectionsAPIFlowAndSecurity(t *testing.T) {
	now := time.Now().UTC()
	connID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

	var mu sync.Mutex
	var calls []string
	fakeClash := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/connections":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"downloadTotal": 321,
				"uploadTotal":   123,
				"connections": []map[string]any{
					{
						"id": connID,
						"metadata": map[string]any{
							"network":         "tcp",
							"destinationIP":   "203.0.113.9",
							"destinationPort": "443",
							"host":            "api.example.com",
						},
						"upload":   11,
						"download": 22,
						"start":    now.Add(-30 * time.Second).Format(time.RFC3339Nano),
						"chains":   []string{"proxy"},
						"rule":     "domain:api.example.com => route",
					},
				},
			})
		case r.Method == http.MethodDelete && (r.URL.Path == "/connections" || strings.HasPrefix(r.URL.Path, "/connections/")):
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer fakeClash.Close()

	svc, handler := manualTestServer(t)
	setFakeClash := func(rt *clashRuntime, running bool) {
		svc.mu.Lock()
		svc.running = running
		svc.clash = rt
		svc.mu.Unlock()
	}
	defer setFakeClash(nil, false)

	rt := &clashRuntime{
		address: strings.TrimPrefix(fakeClash.URL, "http://"),
		secret:  "test-secret",
		client:  fakeClash.Client(),
	}
	setFakeClash(rt, true)

	rec, decoded := manualRequest(t, handler, http.MethodGet, "/api/connections", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/connections failed (%d): %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected no-store cache header, got %q", rec.Header().Get("Cache-Control"))
	}
	if strings.Contains(rec.Body.String(), "test-secret") || strings.Contains(rec.Body.String(), fakeClash.URL) {
		t.Fatalf("response must not expose clash secret or controller address")
	}
	if decoded["running"] != true || decoded["connections_error"] != "" {
		t.Fatalf("unexpected top-level response: %v", decoded)
	}
	conns, ok := decoded["connections"].([]any)
	if !ok || len(conns) != 1 {
		t.Fatalf("expected one connection, got %#v", decoded["connections"])
	}
	first := conns[0].(map[string]any)
	if first["id"] != connID || first["host"] != "api.example.com" || first["outbound"] != "代理" || first["rule_action"] != "route" {
		t.Fatalf("unexpected connection payload: %v", first)
	}
	if _, ok := first["process_path"]; ok {
		t.Fatalf("connection payload must not expose process path")
	}

	rec, decoded = manualRequest(t, handler, http.MethodDelete, "/api/connections/"+connID, nil)
	if rec.Code != http.StatusOK || decoded["ok"] != true {
		t.Fatalf("DELETE single connection failed (%d): %s", rec.Code, rec.Body.String())
	}
	rec, _ = manualRequest(t, handler, http.MethodDelete, "/api/connections/not-a-uuid", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid id, got %d: %s", rec.Code, rec.Body.String())
	}
	rec, decoded = manualRequest(t, handler, http.MethodDelete, "/api/connections", nil)
	if rec.Code != http.StatusOK || decoded["ok"] != true {
		t.Fatalf("DELETE all connections failed (%d): %s", rec.Code, rec.Body.String())
	}

	mu.Lock()
	gotCalls := append([]string(nil), calls...)
	mu.Unlock()
	expectedCalls := []string{"GET /connections", "DELETE /connections/" + connID, "DELETE /connections"}
	if len(gotCalls) != len(expectedCalls) {
		t.Fatalf("unexpected clash calls: %v", gotCalls)
	}
	for i := range expectedCalls {
		if gotCalls[i] != expectedCalls[i] {
			t.Fatalf("unexpected clash call %d: got %q want %q", i, gotCalls[i], expectedCalls[i])
		}
	}

	// 内核停止：GET 返回空状态，DELETE 返回 409。
	setFakeClash(nil, false)
	rec, decoded = manualRequest(t, handler, http.MethodGet, "/api/connections", nil)
	if rec.Code != http.StatusOK || decoded["running"] != false {
		t.Fatalf("stopped snapshot failed (%d): %s", rec.Code, rec.Body.String())
	}
	if conns, ok := decoded["connections"].([]any); !ok || len(conns) != 0 {
		t.Fatalf("expected empty connections array when stopped, got %#v", decoded["connections"])
	}
	if decoded["connections_error"] != "" {
		t.Fatalf("stopped state should not report a monitoring error: %v", decoded["connections_error"])
	}
	rec, _ = manualRequest(t, handler, http.MethodDelete, "/api/connections", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when stopped, got %d: %s", rec.Code, rec.Body.String())
	}

	// 运行中但监控未启用：明确返回错误，不假装成功。
	setFakeClash(nil, true)
	rec, decoded = manualRequest(t, handler, http.MethodGet, "/api/connections", nil)
	if rec.Code != http.StatusOK || decoded["running"] != true {
		t.Fatalf("unavailable monitor snapshot failed (%d): %s", rec.Code, rec.Body.String())
	}
	if errText, _ := decoded["connections_error"].(string); errText == "" {
		t.Fatalf("expected connections_error when monitor unavailable")
	}
	rec, _ = manualRequest(t, handler, http.MethodDelete, "/api/connections", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when monitor unavailable, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestStartInjectsLoopbackClashAPI(t *testing.T) {
	svc, _ := manualTestServer(t)
	mixedOnly := `{
  "log": { "level": "info" },
  "experimental": {
    "clash_api": { "external_controller": "0.0.0.0:19092", "secret": "user-secret" }
  },
  "inbounds": [
    { "type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 0 }
  ],
  "outbounds": [
    { "type": "direct", "tag": "direct" }
  ]
}`
	if _, err := svc.Start(mixedOnly, false); err != nil {
		t.Fatalf("Start with clash injection failed: %v", err)
	}
	defer func() {
		_ = svc.Stop()
	}()

	svc.mu.Lock()
	rt := svc.clash
	running := svc.running
	svc.mu.Unlock()
	if !running || rt == nil {
		t.Fatalf("expected running core with clash runtime, running=%v rt=%v", running, rt != nil)
	}
	if !strings.HasPrefix(rt.address, "127.0.0.1:") {
		t.Fatalf("expected injected loopback controller, got %q", rt.address)
	}
	if rt.secret == "" || rt.secret == "user-secret" {
		t.Fatalf("expected runtime-generated secret, got empty or user-provided secret")
	}
	if len(rt.secret) != 64 {
		t.Fatalf("unexpected runtime secret length %d", len(rt.secret))
	}

	configBytes, err := os.ReadFile(svc.configPath)
	if err != nil {
		t.Fatalf("read config failed: %v", err)
	}
	if strings.Contains(string(configBytes), rt.secret) {
		t.Fatalf("runtime clash secret must not be persisted in config.json")
	}
	entries, _, _ := svc.Logs().Since(0, 1000)
	for _, entry := range entries {
		if strings.Contains(entry.Message, rt.secret) {
			t.Fatalf("runtime clash secret must not be written to logs")
		}
	}

	snapshot := svc.ConnectionsSnapshot()
	if !snapshot.Running || snapshot.ConnectionsError != "" || snapshot.Connections == nil {
		t.Fatalf("expected reachable in-process clash api, got %+v", snapshot)
	}
	if err := svc.DisconnectAllConnections(); err != nil {
		t.Fatalf("DisconnectAllConnections via injected clash api failed: %v", err)
	}
	if err := svc.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if svc.IsRunning() {
		t.Fatalf("expected core stopped")
	}
	svc.mu.Lock()
	afterStop := svc.clash
	svc.mu.Unlock()
	if afterStop != nil {
		t.Fatalf("expected clash runtime cleared on Stop")
	}
	if err := svc.DisconnectAllConnections(); !errors.Is(err, errConnectionsCoreStopped) {
		t.Fatalf("expected core stopped error after Stop, got %v", err)
	}
}
