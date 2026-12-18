package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testSubscriptionToken = "SUPER-SECRET-SUB-TOKEN"

func TestParseSubscriptionUserInfo(t *testing.T) {
	info := ParseSubscriptionUserInfo("upload=100; download=200; total=1000; expire=1767225600")
	if info == nil || info.Upload != 100 || info.Download != 200 || info.Total != 1000 || info.Expire != 1767225600 {
		t.Fatalf("unexpected full userinfo: %+v", info)
	}

	loose := ParseSubscriptionUserInfo(" EXPIRE=1767225600 , Total=1000\n download=200; upload=100; foo=bar; garbage; negative=-5; bad=abc")
	if loose == nil || loose.Upload != 100 || loose.Download != 200 || loose.Total != 1000 || loose.Expire != 1767225600 {
		t.Fatalf("unexpected loose userinfo: %+v", loose)
	}

	zero := ParseSubscriptionUserInfo("upload=0; download=0; total=0; expire=0")
	if zero == nil || zero.Upload != 0 || zero.Download != 0 || zero.Total != 0 || zero.Expire != 0 {
		t.Fatalf("explicit zero fields should be retained: %+v", zero)
	}

	onlyValid := ParseSubscriptionUserInfo("token=123; negative=-10; total=500")
	if onlyValid == nil || onlyValid.Total != 500 || onlyValid.Upload != 0 {
		t.Fatalf("unexpected only-valid userinfo: %+v", onlyValid)
	}

	if nilInfo := ParseSubscriptionUserInfo(""); nilInfo != nil {
		t.Fatalf("empty header should return nil, got %+v", nilInfo)
	}
	if nilInfo := ParseSubscriptionUserInfo("foo=bar; garbage; upload=-1"); nilInfo != nil {
		t.Fatalf("header without any valid userinfo should return nil, got %+v", nilInfo)
	}
}

func TestFetchSubscriptionReturnsUserInfoAndSanitizesErrors(t *testing.T) {
	var mode atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			w.Header().Set("Subscription-Userinfo", "upload=10; download=20; total=1000; expire=1767225600")
			_, _ = w.Write([]byte("dmxlc3M6Ly9hYmNkZWY=\n"))
		case 1:
			w.WriteHeader(http.StatusInternalServerError)
		case 2:
			w.Header().Set("Subscription-Userinfo", "upload=7; total=70")
			_, _ = w.Write([]byte("not-valid-subscription-content"))
		}
	}))
	defer server.Close()

	subURL := server.URL + "/subscribe?token=" + testSubscriptionToken
	res, err := FetchSubscription(context.Background(), subURL, false)
	if err != nil {
		t.Fatalf("FetchSubscription failed: %v", err)
	}
	if res.UserInfo == nil || res.UserInfo.Upload != 10 || res.UserInfo.Download != 20 || res.UserInfo.Total != 1000 || res.UserInfo.Expire != 1767225600 {
		t.Fatalf("unexpected fetched userinfo: %+v", res.UserInfo)
	}
	if res.Body != "dmxlc3M6Ly9hYmNkZWY=\n" {
		t.Fatalf("unexpected fetched body: %q", res.Body)
	}

	mode.Store(1)
	_, err = FetchSubscription(context.Background(), subURL, false)
	if err == nil {
		t.Fatalf("expected HTTP error")
	}
	if strings.Contains(err.Error(), testSubscriptionToken) || strings.Contains(err.Error(), "http://") {
		t.Fatalf("fetch error leaked subscription URL/token: %v", err)
	}

	mode.Store(2)
	res, err = FetchSubscription(context.Background(), subURL, false)
	if err != nil {
		t.Fatalf("fetch should succeed even if body is not valid nodes: %v", err)
	}
	if res.UserInfo == nil || res.UserInfo.Upload != 7 || res.UserInfo.Total != 70 {
		t.Fatalf("unexpected userinfo on malformed body: %+v", res.UserInfo)
	}
	if _, parseErr := ParseImportContent(res.Body); parseErr == nil {
		t.Fatalf("expected malformed body parse error")
	}
}

func TestSanitizeSubscriptionErrors(t *testing.T) {
	uerr := &url.Error{Op: "Get", URL: "https://sub.example.com/path?token=" + testSubscriptionToken, Err: errors.New("dial tcp: connection refused")}
	sanitized := sanitizeSubscriptionError(uerr)
	if strings.Contains(sanitized, testSubscriptionToken) || strings.Contains(sanitized, "sub.example.com") || strings.Contains(sanitized, "https://") {
		t.Fatalf("sanitized error leaked URL/token: %s", sanitized)
	}
	if !strings.Contains(sanitized, "connection refused") {
		t.Fatalf("expected root cause retained: %s", sanitized)
	}

	deadline := sanitizeSubscriptionError(&url.Error{Op: "Get", URL: "https://x.example/?" + testSubscriptionToken, Err: context.DeadlineExceeded})
	if !strings.Contains(deadline, "deadline exceeded") && !strings.Contains(deadline, "context deadline") {
		t.Fatalf("expected deadline error retained, got %s", deadline)
	}
	if strings.Contains(deadline, testSubscriptionToken) {
		t.Fatalf("deadline leaked token: %s", deadline)
	}

	redacted := redactSubscriptionText("fetch https://sub.example.com/a?token=" + testSubscriptionToken + " failed; token=" + testSubscriptionToken + " secret=abc")
	if strings.Contains(redacted, testSubscriptionToken) || strings.Contains(redacted, "https://") || strings.Contains(redacted, "secret=abc") {
		t.Fatalf("redactSubscriptionText leaked secrets: %s", redacted)
	}
	if !strings.Contains(redacted, "[链接已隐藏]") || !strings.Contains(redacted, "[已隐藏]") {
		t.Fatalf("expected redaction markers: %s", redacted)
	}
}

func TestStoreUserInfoPersistenceAndSelectionPolicy(t *testing.T) {
	dir := t.TempDir()
	store, err := NewProfileStore(dir)
	if err != nil {
		t.Fatalf("NewProfileStore failed: %v", err)
	}
	sub, state, err := store.UpsertSubscription("", "MainSub", "https://sub.example.com/s?token="+testSubscriptionToken)
	if err != nil {
		t.Fatalf("UpsertSubscription failed: %v", err)
	}
	if state.SelectedNodeID != "" || state.Mode != ModeDirect {
		t.Fatalf("new subscription must not auto-select or change mode: %+v", state)
	}

	nodeA := Node{Name: "Alpha", Type: "vless", Server: "a.example.com", Port: 443, RawURI: "vless://a"}
	nodeB := Node{Name: "Beta", Type: "vless", Server: "b.example.com", Port: 443, RawURI: "vless://b"}
	info := &SubscriptionUserInfo{Upload: 1, Download: 2, Total: 10, Expire: 1767225600}
	applied, err := store.ApplySubscriptionUpdate(sub.ID, sub.URL, []Node{nodeA, nodeB}, info)
	if err != nil {
		t.Fatalf("ApplySubscriptionUpdate failed: %v", err)
	}
	if applied.SelectionTouched || applied.SelectionChanged || applied.Warning != "" {
		t.Fatalf("unexpected selection result with no prior selection: %+v", applied)
	}
	if applied.State.SelectedNodeID != "" || applied.State.Mode != ModeDirect {
		t.Fatalf("subscription update with no prior selection must not auto-select/direct-to-rule: %+v", applied.State)
	}
	if applied.Subscription.UserInfo == nil || applied.Subscription.UserInfo.Total != 10 {
		t.Fatalf("userinfo not applied: %+v", applied.Subscription.UserInfo)
	}

	// 重新加载验证 userinfo 持久化。
	reloaded, err := NewProfileStore(dir)
	if err != nil {
		t.Fatalf("reload store failed: %v", err)
	}
	gotSub, err := reloaded.GetSubscription(sub.ID)
	if err != nil || gotSub.UserInfo == nil || gotSub.UserInfo.Upload != 1 || gotSub.UserInfo.Total != 10 {
		t.Fatalf("userinfo not persisted/reloaded: sub=%+v err=%v", gotSub, err)
	}

	// 手动节点加入后选中手动节点；更新订阅不得改变手动选中。
	manual, stateAfterManual, err := store.AddManualNodes([]Node{{Name: "Manual", Type: "vless", Server: "m.example.com", Port: 443, RawURI: "vless://m"}})
	if err != nil {
		t.Fatalf("AddManualNodes failed: %v", err)
	}
	manualID := manual[0].ID
	if stateAfterManual.SelectedNodeID != manualID || stateAfterManual.Mode != ModeRule {
		t.Fatalf("manual node should be selected: %+v", stateAfterManual)
	}
	applied, err = store.ApplySubscriptionUpdate(sub.ID, sub.URL, []Node{{Name: "Gamma", Type: "vless", Server: "c.example.com", Port: 443, RawURI: "vless://c"}}, &SubscriptionUserInfo{Total: 20})
	if err != nil {
		t.Fatalf("second ApplySubscriptionUpdate failed: %v", err)
	}
	if applied.SelectionTouched || applied.State.SelectedNodeID != manualID || applied.State.Mode != ModeRule || applied.Warning != "" {
		t.Fatalf("manual selection must remain untouched: %+v", applied)
	}

	// 选中订阅内节点：同名节点更新 ID 但模式不变。
	stateWithSelection, err := store.SetSelection(ModeGlobal, applied.State.Nodes[len(applied.State.Nodes)-1].ID)
	if err != nil {
		t.Fatalf("SetSelection failed: %v", err)
	}
	var oldSelectedID string
	for _, n := range stateWithSelection.Nodes {
		if n.SubID == sub.ID {
			oldSelectedID = n.ID
		}
	}
	if oldSelectedID == "" {
		t.Fatalf("expected subscription node in state")
	}
	renewed, err := store.ApplySubscriptionUpdate(sub.ID, sub.URL, []Node{{Name: "Gamma", Type: "vless", Server: "c2.example.com", Port: 443, RawURI: "vless://c2"}}, nil)
	if err != nil {
		t.Fatalf("renewed ApplySubscriptionUpdate failed: %v", err)
	}
	if !renewed.SelectionTouched || renewed.SelectionChanged || renewed.Warning != "" {
		t.Fatalf("same-name node should keep selection quietly: %+v", renewed)
	}
	if renewed.State.SelectedNodeID == oldSelectedID || renewed.State.SelectedNodeID == "" {
		t.Fatalf("expected selected ID to update to new node ID, old=%s new=%s", oldSelectedID, renewed.State.SelectedNodeID)
	}
	if renewed.State.Mode != ModeGlobal {
		t.Fatalf("update should keep selected mode global, got %s", renewed.State.Mode)
	}
	if renewed.Subscription.UserInfo != nil {
		t.Fatalf("nil userinfo should clear previous userinfo on success: %+v", renewed.Subscription.UserInfo)
	}

	// 选中节点消失：回退新订阅首节点并 warning，模式不变。
	fallback, err := store.ApplySubscriptionUpdate(sub.ID, sub.URL, []Node{{Name: "Delta", Type: "vless", Server: "d.example.com", Port: 443, RawURI: "vless://d"}}, &SubscriptionUserInfo{Total: 30})
	if err != nil {
		t.Fatalf("fallback ApplySubscriptionUpdate failed: %v", err)
	}
	if !fallback.SelectionTouched || !fallback.SelectionChanged || fallback.Warning == "" || !strings.Contains(fallback.Warning, "Gamma") || !strings.Contains(fallback.Warning, "Delta") {
		t.Fatalf("expected fallback warning naming old/new nodes: %+v", fallback)
	}
	if fallback.State.Mode != ModeGlobal {
		t.Fatalf("fallback must preserve mode, got %s", fallback.State.Mode)
	}
	var deltaID string
	for _, n := range fallback.State.Nodes {
		if n.Name == "Delta" && n.SubID == sub.ID {
			deltaID = n.ID
		}
	}
	if fallback.State.SelectedNodeID != deltaID {
		t.Fatalf("expected fallback to first new node %s, got %s", deltaID, fallback.State.SelectedNodeID)
	}

	// 选中节点消失且新订阅为空、无其他节点：清空选中并 warning。
	emptyResult, err := store.ApplySubscriptionUpdate(sub.ID, sub.URL, nil, &SubscriptionUserInfo{Total: 40})
	if err != nil {
		t.Fatalf("empty subscription update failed: %v", err)
	}
	// 手动节点仍保留，因此应回退到手动节点而不是清空。
	if !emptyResult.SelectionChanged || emptyResult.Warning == "" {
		t.Fatalf("expected fallback warning when subscription empties: %+v", emptyResult)
	}
	if emptyResult.State.SelectedNodeID != manualID {
		t.Fatalf("expected fallback to kept manual node %s, got %s", manualID, emptyResult.State.SelectedNodeID)
	}

	// URL 变更立即清空 userinfo；失败保留旧值；guard 阻止旧 URL 落库。
	changedSub, _, err := store.UpsertSubscription(sub.ID, "MainSubRenamed", "https://new.example.com/s?token="+testSubscriptionToken)
	if err != nil {
		t.Fatalf("UpsertSubscription edit failed: %v", err)
	}
	if changedSub.UserInfo != nil {
		t.Fatalf("URL change must clear userinfo: %+v", changedSub.UserInfo)
	}
	if err := store.UpdateSubscriptionUserInfo(sub.ID, sub.URL, &SubscriptionUserInfo{Total: 999}); !errors.Is(err, errSubscriptionChanged) {
		t.Fatalf("expected errSubscriptionChanged for old URL guard, got %v", err)
	}
	if err := store.UpdateSubscriptionUserInfo(sub.ID, changedSub.URL, &SubscriptionUserInfo{Total: 77}); err != nil {
		t.Fatalf("UpdateSubscriptionUserInfo failed: %v", err)
	}
	if err := store.MarkSubscriptionErrorIfCurrent(sub.ID, changedSub.URL, "update failed safely"); err != nil {
		t.Fatalf("MarkSubscriptionErrorIfCurrent failed: %v", err)
	}
	afterErr, err := store.GetSubscription(sub.ID)
	if err != nil {
		t.Fatalf("GetSubscription failed: %v", err)
	}
	if afterErr.UserInfo == nil || afterErr.UserInfo.Total != 77 {
		t.Fatalf("error must preserve previous userinfo: %+v", afterErr.UserInfo)
	}
	if afterErr.LastError != "update failed safely" {
		t.Fatalf("unexpected LastError: %q", afterErr.LastError)
	}

	// 深拷贝：修改快照中的 userinfo 不影响存储。
	snap := store.Snapshot()
	for i := range snap.Subscriptions {
		if snap.Subscriptions[i].ID == sub.ID {
			snap.Subscriptions[i].UserInfo.Total = 123456
		}
	}
	check, _ := store.GetSubscription(sub.ID)
	if check.UserInfo.Total != 77 {
		t.Fatalf("snapshot userinfo must be deep-copied, got %d", check.UserInfo.Total)
	}
}

func TestAPIUpdateAllSubscriptionsResultsAndPrivacy(t *testing.T) {
	var failSecond atomic.Bool
	goodServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=1000; expire=1767225600")
		_, _ = w.Write([]byte("vless://11111111-1111-1111-1111-111111111111@good.example.com:4443?security=tls&sni=good.example.com#Alpha\nvless://22222222-2222-2222-2222-222222222222@good2.example.com:4443?security=tls&sni=good2.example.com#Beta\n"))
	}))
	defer goodServer.Close()
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failSecond.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte("vless://33333333-3333-3333-3333-333333333333@old.example.com:443?security=tls&sni=old.example.com#Old\n"))
	}))
	defer badServer.Close()
	malformedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=3; download=4; total=50; expire=1767225600")
		_, _ = w.Write([]byte("this-is-not-a-valid-subscription"))
	}))
	defer malformedServer.Close()

	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Logs().Close()
	handler := NewAPIHandler(svc)

	// 预置一个旧订阅（稍后将变成失败态），保留其旧 userinfo。
	oldSub, _, err := svc.profiles.UpsertSubscription("", "BadSub", badServer.URL+"/sub?token="+testSubscriptionToken)
	if err != nil {
		t.Fatalf("seed bad subscription failed: %v", err)
	}
	if err := svc.profiles.UpdateSubscriptionUserInfo(oldSub.ID, oldSub.URL, &SubscriptionUserInfo{Upload: 9, Total: 99}); err != nil {
		t.Fatalf("seed userinfo failed: %v", err)
	}
	failSecond.Store(true)

	// 通过 API 保存两个需要拉取的订阅。
	for _, body := range []map[string]any{
		{"name": "GoodSub", "url": goodServer.URL + "/sub?token=" + testSubscriptionToken, "fetch_now": true},
		{"name": "MalformedSub", "url": malformedServer.URL + "/sub?token=" + testSubscriptionToken, "fetch_now": true},
	} {
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/save", bytes.NewReader(raw)))
		if rec.Code != http.StatusOK {
			t.Fatalf("save subscription failed (%d): %s", rec.Code, rec.Body.String())
		}
	}
	snap := svc.profiles.Snapshot()
	if len(snap.Subscriptions) != 3 {
		t.Fatalf("expected 3 subscriptions, got %d", len(snap.Subscriptions))
	}
	var goodSub, malformedSub Subscription
	for _, s := range snap.Subscriptions {
		switch s.Name {
		case "GoodSub":
			goodSub = s
		case "MalformedSub":
			malformedSub = s
		}
	}
	if goodSub.ID == "" || malformedSub.ID == "" {
		t.Fatalf("missing saved subscriptions: %+v", snap.Subscriptions)
	}
	// MalformedSub 拉取成功但解析失败：本次 userinfo 仍应保存，LastError 记录脱敏错误。
	if malformedSub.UserInfo == nil || malformedSub.UserInfo.Total != 50 || malformedSub.LastError == "" {
		t.Fatalf("malformed subscription expected saved userinfo + error: %+v", malformedSub)
	}
	if strings.Contains(malformedSub.LastError, testSubscriptionToken) || strings.Contains(malformedSub.LastError, malformedServer.URL) {
		t.Fatalf("malformed LastError leaked URL/token: %s", malformedSub.LastError)
	}
	if goodSub.UserInfo == nil || goodSub.UserInfo.Total != 1000 || goodSub.NodeCount != 2 {
		t.Fatalf("good subscription not fetched with userinfo: %+v", goodSub)
	}

	// 选中 GoodSub 的 Alpha，然后批量更新（节点名保持 => 选中 ID 更新且 selection_changed=false）。
	var alphaID string
	for _, n := range snap.Nodes {
		if n.SubID == goodSub.ID && n.Name == "Alpha" {
			alphaID = n.ID
		}
	}
	if alphaID == "" {
		t.Fatalf("expected Alpha node")
	}
	stateWithSel, err := svc.profiles.SetSelection(ModeRule, alphaID)
	if err != nil {
		t.Fatalf("SetSelection failed: %v", err)
	}
	_ = stateWithSel

	updateBody, _ := json.Marshal(map[string]string{"id": ""})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/update", bytes.NewReader(updateBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("batch update must return 200 even with partial failures (%d): %s", rec.Code, rec.Body.String())
	}
	var batchResp struct {
		Results []struct {
			ID               string `json:"id"`
			Name             string `json:"name"`
			OK               bool   `json:"ok"`
			NodeCount        int    `json:"node_count"`
			SelectionChanged bool   `json:"selection_changed"`
			Warning          string `json:"warning"`
			Error            string `json:"error"`
		} `json:"results"`
		SuccessCount int          `json:"success_count"`
		FailedCount  int          `json:"failed_count"`
		UpdatedCount int          `json:"updated_count"`
		Warning      string       `json:"warning"`
		State        ProfileState `json:"state"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &batchResp); err != nil {
		t.Fatalf("decode batch response failed: %v body=%s", err, rec.Body.String())
	}
	if len(batchResp.Results) != 3 || batchResp.SuccessCount != 1 || batchResp.FailedCount != 2 || batchResp.UpdatedCount != 1 {
		t.Fatalf("unexpected batch summary: success=%d failed=%d updated=%d results=%+v", batchResp.SuccessCount, batchResp.FailedCount, batchResp.UpdatedCount, batchResp.Results)
	}
	if strings.Contains(batchResp.Warning, testSubscriptionToken) {
		t.Fatalf("batch warning leaked token: %s", batchResp.Warning)
	}
	for _, r := range batchResp.Results {
		if strings.Contains(r.Error, testSubscriptionToken) || strings.Contains(r.Warning, testSubscriptionToken) ||
			strings.Contains(r.Error, "http://") || strings.Contains(r.Warning, "http://") {
			t.Fatalf("batch result leaked subscription URL/token: %+v", r)
		}
	}
	byName := map[string]int{}
	for i, r := range batchResp.Results {
		byName[r.Name] = i
	}
	goodIdx, ok := byName["GoodSub"]
	if !ok || !batchResp.Results[goodIdx].OK || batchResp.Results[goodIdx].NodeCount != 2 || batchResp.Results[goodIdx].SelectionChanged {
		t.Fatalf("unexpected GoodSub result: %+v", batchResp.Results[goodIdx])
	}
	badIdx := byName["BadSub"]
	if batchResp.Results[badIdx].OK || batchResp.Results[badIdx].Error == "" || strings.Contains(batchResp.Results[badIdx].Error, testSubscriptionToken) {
		t.Fatalf("unexpected BadSub result: %+v", batchResp.Results[badIdx])
	}
	malIdx := byName["MalformedSub"]
	if batchResp.Results[malIdx].OK || batchResp.Results[malIdx].Error == "" {
		t.Fatalf("unexpected MalformedSub result: %+v", batchResp.Results[malIdx])
	}

	// 失败订阅保留旧 userinfo；成功订阅更新 userinfo；空响应头成功则清空已有 userinfo（由 malformed 改成功场景略）。
	finalSnap := svc.profiles.Snapshot()
	for _, s := range finalSnap.Subscriptions {
		switch s.ID {
		case oldSub.ID:
			if s.UserInfo == nil || s.UserInfo.Total != 99 || s.LastError == "" {
				t.Fatalf("failed subscription must preserve old userinfo and record error: %+v", s)
			}
		case goodSub.ID:
			if s.UserInfo == nil || s.UserInfo.Total != 1000 || s.LastError != "" {
				t.Fatalf("good subscription final state unexpected: %+v", s)
			}
		}
	}
	// 选中节点因同名匹配更新到新 ID，模式保持 rule。
	var newAlphaID string
	for _, n := range finalSnap.Nodes {
		if n.SubID == goodSub.ID && n.Name == "Alpha" {
			newAlphaID = n.ID
		}
	}
	if newAlphaID == "" || newAlphaID == alphaID || finalSnap.SelectedNodeID != newAlphaID || finalSnap.Mode != ModeRule {
		t.Fatalf("expected selected Alpha to remap to new ID and keep mode: old=%s new=%s selected=%s mode=%s", alphaID, newAlphaID, finalSnap.SelectedNodeID, finalSnap.Mode)
	}

	// 单条更新失败：返回 400 且错误脱敏。
	singleBody, _ := json.Marshal(map[string]string{"id": oldSub.ID})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/update", bytes.NewReader(singleBody)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for single update failure, got %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), testSubscriptionToken) || strings.Contains(rec.Body.String(), badServer.URL) {
		t.Fatalf("single update error leaked URL/token: %s", rec.Body.String())
	}

	// 日志不得出现 token/URL/响应头原文。
	entries, _, _ := svc.Logs().Since(0, 2000)
	for _, e := range entries {
		if strings.Contains(e.Message, testSubscriptionToken) || strings.Contains(e.Message, "Subscription-Userinfo") || strings.Contains(e.Message, "upload=100") {
			t.Fatalf("log leaked subscription secret/header: %+v", e)
		}
	}
}

func TestUpdateSubscriptionSingleflightPerID(t *testing.T) {
	var hits atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-release
		w.Header().Set("Subscription-Userinfo", "total=5")
		_, _ = w.Write([]byte("vless://11111111-1111-1111-1111-111111111111@sf.example.com:443?security=tls&sni=sf.example.com#Same\n"))
	}))
	defer server.Close()

	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Logs().Close()
	sub, _, err := svc.profiles.UpsertSubscription("", "SF", server.URL+"/sub")
	if err != nil {
		t.Fatalf("UpsertSubscription failed: %v", err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			res, err := svc.UpdateSubscription(ctx, sub)
			if err == nil && !res.OK {
				err = fmt.Errorf("result not ok: %+v", res)
			}
			errs <- err
		}()
	}
	// 等待两个调用都进入等待，再放行服务端。
	time.Sleep(100 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent UpdateSubscription failed: %v", err)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected single upstream fetch for same subscription, got %d", got)
	}
	after, err := svc.profiles.GetSubscription(sub.ID)
	if err != nil || after.NodeCount != 1 || after.UserInfo == nil || after.UserInfo.Total != 5 {
		t.Fatalf("unexpected stored subscription after singleflight: sub=%+v err=%v", after, err)
	}
}

func TestSaveSubscriptionWithFetchNowReturnsWarningField(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=100; expire=1767225600")
		_, _ = w.Write([]byte("vless://11111111-1111-1111-1111-111111111111@save.example.com:443?security=tls&sni=save.example.com#Keep\n"))
	}))
	defer server.Close()

	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Logs().Close()
	handler := NewAPIHandler(svc)

	raw, _ := json.Marshal(map[string]any{"name": "SaveSub", "url": server.URL + "/s", "fetch_now": true})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/save", bytes.NewReader(raw)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save failed (%d): %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Subscription Subscription `json:"subscription"`
		State        ProfileState `json:"state"`
		FetchWarning string       `json:"fetch_warning"`
		Warning      string       `json:"warning"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode save response failed: %v", err)
	}
	if resp.Subscription.UserInfo == nil || resp.Subscription.UserInfo.Total != 100 || resp.Subscription.NodeCount != 1 {
		t.Fatalf("unexpected saved subscription: %+v", resp.Subscription)
	}
	if resp.FetchWarning != "" {
		t.Fatalf("unexpected fetch warning: %s", resp.FetchWarning)
	}
	if resp.State.SelectedNodeID != "" || resp.State.Mode != ModeDirect {
		t.Fatalf("saving subscription with no prior selection must not auto-select: %+v", resp.State)
	}
}

func TestBatchUpdateSubscriptionsEmptyList(t *testing.T) {
	tmp := t.TempDir()
	svc, err := NewService(filepath.Join(tmp, "db"), filepath.Join(tmp, "log"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Logs().Close()
	handler := NewAPIHandler(svc)
	body, _ := json.Marshal(map[string]string{"id": ""})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/subscriptions/update", bytes.NewReader(body)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 with no subscriptions, got %d: %s", rec.Code, rec.Body.String())
	}
}
