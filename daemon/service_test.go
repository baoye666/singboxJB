package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceDefaultConfigAndLogs(t *testing.T) {
	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Logs().Close()

	cfg, err := svc.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}
	if strings.Contains(cfg, `"stack"`) {
		t.Fatalf("expected deprecated stack field to be removed from default config")
	}
	if _, err := svc.SaveConfig(cfg); err != nil {
		t.Fatalf("default config validation failed: %v", err)
	}

	if _, err := svc.SaveConfig("{bad json"); err == nil {
		t.Fatalf("expected invalid JSON to fail")
	}

	svc.Logs().AppendSystem("info", "\x1b[32mhello\x1b[0m")
	entries, nextSeq, truncated := svc.Logs().Since(0, 100)
	if truncated {
		t.Fatalf("did not expect truncated logs")
	}
	if len(entries) == 0 || nextSeq == 0 {
		t.Fatalf("expected non-empty log entries")
	}
	last := entries[len(entries)-1]
	if strings.Contains(last.Message, "\x1b") {
		t.Fatalf("expected ANSI codes to be stripped, got %q", last.Message)
	}
}

func TestAPIStartStopWithoutTunPrivilege(t *testing.T) {
	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer func() {
		_ = svc.Stop()
		svc.Logs().Close()
	}()

	handler := NewAPIHandler(svc)

	mixedOnly := `{
  "log": { "level": "info" },
  "inbounds": [
    { "type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 0 }
  ],
  "outbounds": [
    { "type": "direct", "tag": "direct" }
  ]
}`
	reqBody, _ := json.Marshal(map[string]any{"config": mixedOnly, "force": false})
	req := httptest.NewRequest(http.MethodPost, "/api/start", bytes.NewReader(reqBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/start failed (%d): %s", rec.Code, rec.Body.String())
	}

	statusReq := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	statusRec := httptest.NewRecorder()
	handler.ServeHTTP(statusRec, statusReq)
	var status StatusSnapshot
	if err := json.Unmarshal(statusRec.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode status failed: %v", err)
	}
	if !status.Running {
		t.Fatalf("expected running=true, got %+v", status)
	}

	stopReq := httptest.NewRequest(http.MethodPost, "/api/stop", nil)
	stopRec := httptest.NewRecorder()
	handler.ServeHTTP(stopRec, stopReq)
	if stopRec.Code != http.StatusOK {
		t.Fatalf("POST /api/stop failed (%d): %s", stopRec.Code, stopRec.Body.String())
	}

	logsReq := httptest.NewRequest(http.MethodGet, "/api/logs?since=0", nil)
	logsRec := httptest.NewRecorder()
	handler.ServeHTTP(logsRec, logsReq)
	if logsRec.Code != http.StatusOK || !strings.Contains(logsRec.Body.String(), "sing-box core started") {
		t.Fatalf("expected startup log entry, got: %s", logsRec.Body.String())
	}
}

func TestAPIImportSubscriptionAndSwitchNodes(t *testing.T) {
	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Logs().Close()

	// 本地模拟订阅服务器
	subServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("naive+https://u:p@sub-naive.example.com:443#SubNaive\nvless://11111111-1111-1111-1111-111111111111@sub-vl.example.com:443?security=tls&sni=sub-vl.example.com#SubVLESS\n"))
	}))
	defer subServer.Close()

	handler := NewAPIHandler(svc)

	// 1. 单节点导入
	impBody, _ := json.Marshal(map[string]string{
		"content": "naive+https://alice:bob@single.example.com:443?sni=single.example.com#SingleNaive",
	})
	impRec := httptest.NewRecorder()
	handler.ServeHTTP(impRec, httptest.NewRequest(http.MethodPost, "/api/nodes/import", bytes.NewReader(impBody)))
	if impRec.Code != http.StatusOK {
		t.Fatalf("import failed (%d): %s", impRec.Code, impRec.Body.String())
	}

	// 2. 添加并拉取订阅
	subBody, _ := json.Marshal(map[string]any{
		"name":      "TestSub",
		"url":       subServer.URL,
		"fetch_now": true,
	})
	subRec := httptest.NewRecorder()
	handler.ServeHTTP(subRec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/save", bytes.NewReader(subBody)))
	if subRec.Code != http.StatusOK {
		t.Fatalf("save subscription failed (%d): %s", subRec.Code, subRec.Body.String())
	}
	var subResp struct {
		State ProfileState `json:"state"`
	}
	if err := json.Unmarshal(subRec.Body.Bytes(), &subResp); err != nil {
		t.Fatalf("decode subResp failed: %v", err)
	}
	if len(subResp.State.Nodes) != 3 {
		t.Fatalf("expected 3 total nodes (1 manual + 2 sub), got %d", len(subResp.State.Nodes))
	}

	// 3. 切换选中节点与代理模式
	selBody, _ := json.Marshal(map[string]any{
		"mode":    ModeGlobal,
		"node_id": subResp.State.Nodes[1].ID,
	})
	selRec := httptest.NewRecorder()
	handler.ServeHTTP(selRec, httptest.NewRequest(http.MethodPost, "/api/selection", bytes.NewReader(selBody)))
	if selRec.Code != http.StatusOK {
		t.Fatalf("selection failed (%d): %s", selRec.Code, selRec.Body.String())
	}

	cfg, err := svc.ReadConfig()
	if err != nil || !strings.Contains(cfg, "sub-naive.example.com") {
		t.Fatalf("expected generated config to include selected sub node, got err=%v cfg=%s", err, cfg)
	}
}

func TestAPINodesLightListView(t *testing.T) {
	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Logs().Close()

	handler := NewAPIHandler(svc)

	impBody, _ := json.Marshal(map[string]string{
		"content": "naive+https://alice:bob@single.example.com:443?sni=single.example.com#SingleNaive",
	})
	impRec := httptest.NewRecorder()
	handler.ServeHTTP(impRec, httptest.NewRequest(http.MethodPost, "/api/nodes/import", bytes.NewReader(impBody)))
	if impRec.Code != http.StatusOK {
		t.Fatalf("import failed (%d): %s", impRec.Code, impRec.Body.String())
	}
	var impResp struct {
		State ProfileState `json:"state"`
	}
	if err := json.Unmarshal(impRec.Body.Bytes(), &impResp); err != nil {
		t.Fatalf("decode import response failed: %v", err)
	}
	if len(impResp.State.Nodes) != 1 {
		t.Fatalf("expected 1 imported node, got %d", len(impResp.State.Nodes))
	}
	nodeID := impResp.State.Nodes[0].ID

	selBody, _ := json.Marshal(map[string]any{
		"mode":    ModeRule,
		"node_id": nodeID,
	})
	selRec := httptest.NewRecorder()
	handler.ServeHTTP(selRec, httptest.NewRequest(http.MethodPost, "/api/selection", bytes.NewReader(selBody)))
	if selRec.Code != http.StatusOK {
		t.Fatalf("selection failed (%d): %s", selRec.Code, selRec.Body.String())
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/nodes", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("nodes failed (%d): %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "raw_uri") || strings.Contains(body, "outbound") || strings.Contains(body, "alice:bob") {
		t.Fatalf("lightweight node list leaked secrets: %s", body)
	}

	var view struct {
		Running        bool   `json:"running"`
		Mode           string `json:"mode"`
		SelectedNodeID string `json:"selected_node_id"`
		Nodes          []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Type      string `json:"type"`
			GroupName string `json:"group_name"`
			LatencyMs int    `json:"latency_ms"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode nodes response failed: %v", err)
	}
	if view.Running {
		t.Fatalf("expected proxy stopped, got running=true")
	}
	if view.Mode != ModeRule {
		t.Fatalf("expected mode %q, got %q", ModeRule, view.Mode)
	}
	if view.SelectedNodeID != nodeID {
		t.Fatalf("expected selected node %q, got %q", nodeID, view.SelectedNodeID)
	}
	if len(view.Nodes) != 1 || view.Nodes[0].ID != nodeID || view.Nodes[0].Name != "SingleNaive" || view.Nodes[0].Type == "" {
		t.Fatalf("unexpected lightweight nodes: %+v", view.Nodes)
	}
}

func TestIsTunnelInterfaceName(t *testing.T) {
	if !isTunnelInterfaceName("utun5") || !isTunnelInterfaceName("ppp0") {
		t.Fatalf("expected utun5/ppp0 to be recognized as tunnel interfaces")
	}
	if isTunnelInterfaceName("en0") || isTunnelInterfaceName("pdp_ip0") {
		t.Fatalf("did not expect en0/pdp_ip0 to be treated as tunnel interfaces")
	}
}

func TestExtractTunDNSIPAndDualStackConfig(t *testing.T) {
	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Logs().Close()

	cfg, err := svc.ReadConfig()
	if err != nil {
		t.Fatalf("ReadConfig failed: %v", err)
	}
	_, opts, err := svc.parseAndFormatConfig([]byte(cfg))
	if err != nil {
		t.Fatalf("parseAndFormatConfig failed: %v", err)
	}
	if got := extractTunDNSIP(opts); got != "172.19.0.2" {
		t.Fatalf("expected extractTunDNSIP=172.19.0.2, got %q", got)
	}
	if !strings.Contains(cfg, "fdfe:dcba:9876::1/126") {
		t.Fatalf("expected IPv6 tun address in default config")
	}
}

func TestRoutingAndInspectAPIs(t *testing.T) {
	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Logs().Close()
	handler := NewAPIHandler(svc)

	// 1. 扫码分类接口区分节点 vs 订阅
	inspectSubReq, _ := json.Marshal(map[string]string{
		"content": "https://panel.example.com/api/v1/client/subscribe?token=xyz",
	})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/import/inspect", bytes.NewReader(inspectSubReq)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kind":"subscription"`) {
		t.Fatalf("expected subscription inspection, got (%d): %s", rec.Code, rec.Body.String())
	}

	inspectNodeReq, _ := json.Marshal(map[string]string{
		"content": "anytls://pass123@any.example.com:443?sni=any.example.com#AnyNode",
	})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/import/inspect", bytes.NewReader(inspectNodeReq)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kind":"node"`) {
		t.Fatalf("expected node inspection, got (%d): %s", rec.Code, rec.Body.String())
	}

	// 2. 获取初始路由规则并保存新增自定义规则
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/routing", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "category-ads-all") {
		t.Fatalf("GET /api/routing failed (%d): %s", rec.Code, rec.Body.String())
	}

	savePayload, _ := json.Marshal(map[string]any{
		"reset":              false,
		"restart_if_running": false,
		"rules": []RoutingRule{
			{Enabled: true, MatchType: RuleMatchGeosite, Value: "category-ads-all", Action: RuleActionReject},
			{Enabled: true, MatchType: RuleMatchDomainSuffix, Value: "corp.example.com", Action: RuleActionDirect},
			{Enabled: true, MatchType: RuleMatchIPCIDR, Value: "8.8.4.4/32", Action: RuleActionProxy},
		},
	})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/routing/save", bytes.NewReader(savePayload)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "corp.example.com") {
		t.Fatalf("POST /api/routing/save failed (%d): %s", rec.Code, rec.Body.String())
	}

	// 3. 验证重置默认规则
	resetPayload, _ := json.Marshal(map[string]any{"reset": true, "restart_if_running": false})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/routing/save", bytes.NewReader(resetPayload)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "geolocation-!cn") {
		t.Fatalf("POST /api/routing/save reset failed (%d): %s", rec.Code, rec.Body.String())
	}
}
