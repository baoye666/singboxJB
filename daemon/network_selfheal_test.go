package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-box"
)

func TestNetworkHealEngineDebounceCooldownAndOffline(t *testing.T) {
	base := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	sigA := networkSignature{
		Available: true,
		Service:   "svc-wifi",
		Interface: "en0",
		Router:    "192.168.1.1",
		Addresses: []string{"192.168.1.10/24"},
	}
	sigB := networkSignature{
		Available: true,
		Service:   "svc-cellular",
		Interface: "pdp_ip0",
		Router:    "10.0.0.1",
		Addresses: []string{"10.0.0.2/32"},
	}

	// 首次有效观察只建立基线，不应触发重置。
	baselineOnly := &networkHealEngine{}
	if trig := baselineOnly.observe(sigA, base); trig != nil {
		t.Fatalf("initial baseline should not trigger, got %+v", trig)
	}
	if trig := baselineOnly.observe(sigA, base.Add(10*time.Second)); trig != nil {
		t.Fatalf("stable baseline should not trigger, got %+v", trig)
	}

	// 首次离线建立空基线；恢复后经过防抖触发一次 network_restored。
	e := &networkHealEngine{}
	if trig := e.observe(networkSignature{}, base); trig != nil {
		t.Fatalf("offline observation should not trigger")
	}
	if trig := e.observe(sigA, base); trig != nil {
		t.Fatalf("first available observation after offline should wait debounce")
	}
	if trig := e.observe(sigA, base.Add(time.Second)); trig != nil {
		t.Fatalf("debounce should hold at 1s")
	}
	trig := e.observe(sigA, base.Add(2*time.Second))
	if trig == nil || trig.Reason != "network_restored" {
		t.Fatalf("expected network_restored trigger at debounce, got %+v", trig)
	}

	// 冷却期内（10s）变化进入 pending 但不触发；到冷却结束才触发一次。
	if trig := e.observe(sigB, base.Add(5*time.Second)); trig != nil {
		t.Fatalf("interface change should wait for debounce/cooldown")
	}
	if trig := e.observe(sigB, base.Add(11*time.Second)); trig != nil {
		t.Fatalf("cooldown should defer trigger until 10s after last heal")
	}
	trig = e.observe(sigB, base.Add(12*time.Second))
	if trig == nil || trig.Reason != "primary_interface_changed" {
		t.Fatalf("expected primary_interface_changed after cooldown, got %+v", trig)
	}
	if trig := e.observe(sigB, base.Add(13*time.Second)); trig != nil {
		t.Fatalf("stable new baseline should not re-trigger")
	}

	// 离线只清理 pending，不触发；恢复后防抖 + 冷却后触发一次。
	if trig := e.observe(networkSignature{}, base.Add(13*time.Second)); trig != nil {
		t.Fatalf("offline must not trigger")
	}
	if trig := e.observe(sigB, base.Add(14*time.Second)); trig != nil {
		t.Fatalf("recovery should wait debounce and cooldown")
	}
	if trig := e.observe(sigB, base.Add(16*time.Second)); trig != nil {
		t.Fatalf("recovery should wait cooldown")
	}
	if trig := e.observe(sigB, base.Add(21*time.Second)); trig != nil {
		t.Fatalf("recovery should not trigger before cooldown boundary")
	}
	trig = e.observe(sigB, base.Add(22*time.Second))
	if trig == nil || trig.Reason != "network_restored" {
		t.Fatalf("expected network_restored at cooldown boundary, got %+v", trig)
	}
	if trig := e.observe(sigB, base.Add(23*time.Second)); trig != nil {
		t.Fatalf("stable baseline after recovery should not trigger")
	}

	// pending 期间网络回到旧基线，应取消 pending。
	cancelEngine := &networkHealEngine{}
	_ = cancelEngine.observe(sigA, base)
	if trig := cancelEngine.observe(sigB, base.Add(time.Second)); trig != nil {
		t.Fatalf("unexpected trigger at debounce start")
	}
	if trig := cancelEngine.observe(sigA, base.Add(2*time.Second)); trig != nil {
		t.Fatalf("returning to baseline must cancel pending, got %+v", trig)
	}
	if cancelEngine.pending {
		t.Fatalf("expected pending cleared after returning to baseline")
	}
}

func TestNetworkSignatureNormalizeAndClassify(t *testing.T) {
	a := networkSignature{Available: true, Service: "svc", Interface: "en0", Router: "r1", Addresses: []string{"b", "a", "a"}}
	b := networkSignature{Available: true, Service: "svc", Interface: "en0", Router: "r1", Addresses: []string{"a", "b"}}
	na, nb := a.normalized(), b.normalized()
	if na.key() != nb.key() {
		t.Fatalf("normalized signatures should match: %q != %q", na.key(), nb.key())
	}
	if len(na.Addresses) != 2 || na.Addresses[0] != "a" || na.Addresses[1] != "b" {
		t.Fatalf("expected sorted deduplicated addresses, got %#v", na.Addresses)
	}
	if got := (networkSignature{}).normalized().key(); got != "" {
		t.Fatalf("unavailable signature key should be empty, got %q", got)
	}

	base := networkSignature{Available: true, Service: "svc", Interface: "en0", Router: "r1", Addresses: []string{"a"}}
	withInterface := base
	withInterface.Interface = "en1"
	withInterface.Service = "svc2"
	withInterface.Router = "r2"
	withInterface.Addresses = []string{"b"}
	if got := classifyNetworkChange(base, withInterface); got != "primary_interface_changed" {
		t.Fatalf("unexpected classify: %s", got)
	}
	withService := base
	withService.Service = "svc2"
	withService.Router = "r2"
	withService.Addresses = []string{"b"}
	if got := classifyNetworkChange(base, withService); got != "primary_service_changed" {
		t.Fatalf("unexpected classify: %s", got)
	}
	withRoute := base
	withRoute.Router = "r2"
	withRoute.Addresses = []string{"b"}
	if got := classifyNetworkChange(base, withRoute); got != "route_changed" {
		t.Fatalf("unexpected classify: %s", got)
	}
	withAddr := base
	withAddr.Addresses = []string{"b"}
	if got := classifyNetworkChange(base, withAddr); got != "address_changed" {
		t.Fatalf("unexpected classify: %s", got)
	}
	if got := classifyNetworkChange(base, base); got != "network_changed" {
		t.Fatalf("unexpected classify: %s", got)
	}
}

func TestNetworkResetStoppedStateDoesNotStartOrRecord(t *testing.T) {
	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Logs().Close()

	var calls atomic.Int32
	svc.networkResetFn = func(context.Context, *box.Box) {
		calls.Add(1)
	}
	handler := NewAPIHandler(svc)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/network/reset", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when stopped, got %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Code   string         `json:"code"`
		Error  string         `json:"error"`
		Status StatusSnapshot `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response failed: %v", err)
	}
	if payload.Code != "core_not_running" || payload.Error == "" {
		t.Fatalf("unexpected stopped response: %+v", payload)
	}
	if payload.Status.Running || payload.Status.LastNetworkResetAt != "" {
		t.Fatalf("stopped reset must not start core or record reset: %+v", payload.Status)
	}
	if calls.Load() != 0 {
		t.Fatalf("stopped reset must not invoke core reset")
	}

	// 自动路径在停止态同样不得执行或记录。
	svc.performAutoNetworkReset(make(chan struct{}), "route_changed")
	if calls.Load() != 0 {
		t.Fatalf("auto reset while stopped must not invoke core reset")
	}
	if st := svc.Status(); st.Running || st.LastNetworkResetAt != "" || st.LastNetworkResetKind != "" {
		t.Fatalf("auto reset while stopped must not record: %+v", st)
	}
	if _, err := svc.ResetNetwork(context.Background()); !errors.Is(err, errCoreNotRunning) {
		t.Fatalf("expected errCoreNotRunning, got %v", err)
	}
	if svc.IsRunning() {
		t.Fatalf("ResetNetwork must never start core")
	}
	entries, _, _ := svc.Logs().Since(0, 500)
	for _, e := range entries {
		if strings.Contains(e.Message, "network reset completed") || strings.Contains(e.Message, "network reset failed") {
			t.Fatalf("stopped reset should not log reset completion/failure: %+v", e)
		}
	}
}

func TestNetworkResetAPIRunningManualAndAutoRecords(t *testing.T) {
	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer func() {
		_ = svc.Stop()
		svc.Logs().Close()
	}()

	var calls atomic.Int32
	svc.networkResetFn = func(context.Context, *box.Box) {
		calls.Add(1)
	}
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
	startBody, _ := json.Marshal(map[string]any{"config": mixedOnly, "force": false})
	startRec := httptest.NewRecorder()
	handler.ServeHTTP(startRec, httptest.NewRequest(http.MethodPost, "/api/start", bytes.NewReader(startBody)))
	if startRec.Code != http.StatusOK {
		t.Fatalf("start failed (%d): %s", startRec.Code, startRec.Body.String())
	}
	if !svc.IsRunning() {
		t.Fatalf("expected core running after start")
	}

	resetRec := httptest.NewRecorder()
	handler.ServeHTTP(resetRec, httptest.NewRequest(http.MethodPost, "/api/network/reset", nil))
	if resetRec.Code != http.StatusOK {
		t.Fatalf("manual reset failed (%d): %s", resetRec.Code, resetRec.Body.String())
	}
	var status StatusSnapshot
	if err := json.Unmarshal(resetRec.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode manual reset status failed: %v", err)
	}
	if status.LastNetworkResetKind != "manual" || status.LastNetworkResetReason != "manual" {
		t.Fatalf("unexpected manual reset record: %+v", status)
	}
	if status.LastNetworkResetAt == "" || status.LastNetworkResetError != "" {
		t.Fatalf("unexpected manual reset fields: %+v", status)
	}
	if _, err := time.Parse(time.RFC3339, status.LastNetworkResetAt); err != nil {
		t.Fatalf("last_network_reset_at not RFC3339: %q", status.LastNetworkResetAt)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 reset call, got %d", calls.Load())
	}

	svc.performAutoNetworkReset(make(chan struct{}), "primary_interface_changed")
	if calls.Load() != 2 {
		t.Fatalf("expected 2 reset calls after auto, got %d", calls.Load())
	}
	autoStatus := svc.Status()
	if autoStatus.LastNetworkResetKind != "auto" || autoStatus.LastNetworkResetReason != "primary_interface_changed" {
		t.Fatalf("unexpected auto reset record: %+v", autoStatus)
	}

	entries, _, _ := svc.Logs().Since(0, 1000)
	joined := ""
	for _, e := range entries {
		joined += e.Message + "\n"
	}
	if !strings.Contains(joined, "network reset completed (kind=manual reason=manual)") {
		t.Fatalf("missing manual reset log: %s", joined)
	}
	if !strings.Contains(joined, "network reset completed (kind=auto reason=primary_interface_changed)") {
		t.Fatalf("missing auto reset log: %s", joined)
	}

	stopRec := httptest.NewRecorder()
	handler.ServeHTTP(stopRec, httptest.NewRequest(http.MethodPost, "/api/stop", nil))
	if stopRec.Code != http.StatusOK {
		t.Fatalf("stop failed (%d): %s", stopRec.Code, stopRec.Body.String())
	}
	beforeStopped := svc.Status()
	if beforeStopped.Running {
		t.Fatalf("expected core stopped")
	}
	stoppedRec := httptest.NewRecorder()
	handler.ServeHTTP(stoppedRec, httptest.NewRequest(http.MethodPost, "/api/network/reset", nil))
	if stoppedRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 after stop, got %d: %s", stoppedRec.Code, stoppedRec.Body.String())
	}
	if calls.Load() != 2 {
		t.Fatalf("stopped reset must not call core reset")
	}
	afterStopped := svc.Status()
	if afterStopped.LastNetworkResetAt != beforeStopped.LastNetworkResetAt ||
		afterStopped.LastNetworkResetKind != beforeStopped.LastNetworkResetKind ||
		afterStopped.LastNetworkResetReason != beforeStopped.LastNetworkResetReason {
		t.Fatalf("stopped reset must not overwrite previous record: before=%+v after=%+v", beforeStopped, afterStopped)
	}
}

func TestExecuteCoreNetworkResetTimeoutAndCancel(t *testing.T) {
	svc := &Service{}
	svc.networkResetFn = func(ctx context.Context, _ *box.Box) {
		<-ctx.Done()
	}

	parent, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err := svc.executeCoreNetworkReset(parent, nil)
	if err == nil || !strings.Contains(err.Error(), "network reset timed out") {
		t.Fatalf("expected timeout error, got %v", err)
	}

	cancelParent, cancelNow := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancelNow()
	}()
	err = svc.executeCoreNetworkReset(cancelParent, nil)
	if err == nil || !strings.Contains(err.Error(), "network reset canceled") {
		t.Fatalf("expected cancel error, got %v", err)
	}
}
