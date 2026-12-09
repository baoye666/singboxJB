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

	// 验证用纯 mixed 入站（无特权也能跑通）在宿主 Linux 环境下测试真实启动、日志采集与停止闭环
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

func TestIsTunnelInterfaceName(t *testing.T) {
	if !isTunnelInterfaceName("utun5") || !isTunnelInterfaceName("ppp0") {
		t.Fatalf("expected utun5/ppp0 to be recognized as tunnel interfaces")
	}
	if isTunnelInterfaceName("en0") || isTunnelInterfaceName("pdp_ip0") {
		t.Fatalf("did not expect en0/pdp_ip0 to be treated as tunnel interfaces")
	}
}
