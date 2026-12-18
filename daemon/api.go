package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// NewAPIHandler 构建本地控制与节点/订阅管理 HTTP 路由。
func NewAPIHandler(svc *Service) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, svc.Status())
	})

	mux.HandleFunc("GET /api/traffic", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, svc.Traffic().Snapshot())
	})

	// 活跃连接：App 只访问守护进程，Clash API 的地址与随机密钥始终留在守护进程内存中。
	mux.HandleFunc("GET /api/connections", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		writeJSON(w, http.StatusOK, svc.ConnectionsSnapshot())
	})

	mux.HandleFunc("DELETE /api/connections", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if err := svc.DisconnectAllConnections(); err != nil {
			writeConnectionsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("DELETE /api/connections/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id := r.PathValue("id")
		if !isValidClashConnectionID(id) {
			writeError(w, http.StatusBadRequest, errors.New("无效的连接 id"))
			return
		}
		if err := svc.DisconnectConnection(id); err != nil {
			writeConnectionsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		cfg, err := svc.ReadConfig()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"config": cfg,
		})
	})

	mux.HandleFunc("POST /api/config", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Config string `json:"config"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		saved, err := svc.SaveConfig(req.Config)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"config": saved,
			"status": svc.Status(),
		})
	})

	mux.HandleFunc("POST /api/config/reset", func(w http.ResponseWriter, r *http.Request) {
		saved, err := svc.ResetConfig()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"config": saved,
			"status": svc.Status(),
		})
	})

	mux.HandleFunc("POST /api/start", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Config string `json:"config"`
			Force  bool   `json:"force"`
		}
		if r.Body != nil {
			_ = decodeJSONBody(r, &req)
		}
		status, err := svc.Start(req.Config, req.Force)
		if err != nil {
			var conflictErr *ExternalVPNConflictError
			if errors.As(err, &conflictErr) {
				writeJSON(w, http.StatusConflict, map[string]any{
					"code":       "external_vpn_active",
					"error":      err.Error(),
					"interfaces": conflictErr.Interfaces,
					"status":     status,
				})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":  err.Error(),
				"status": status,
			})
			return
		}
		writeJSON(w, http.StatusOK, status)
	})

	mux.HandleFunc("POST /api/stop", func(w http.ResponseWriter, r *http.Request) {
		if err := svc.Stop(); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, svc.Status())
	})

	mux.HandleFunc("POST /api/network/reset", func(w http.ResponseWriter, r *http.Request) {
		status, err := svc.ResetNetwork(r.Context())
		if err != nil {
			if errors.Is(err, errCoreNotRunning) {
				writeJSON(w, http.StatusConflict, map[string]any{
					"code":   "core_not_running",
					"error":  "核心未运行，无法重置网络；请先启动核心",
					"status": status,
				})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]any{
				"error":  err.Error(),
				"status": status,
			})
			return
		}
		writeJSON(w, http.StatusOK, status)
	})

	mux.HandleFunc("GET /api/logs", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseUint(r.URL.Query().Get("since"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		entries, nextSeq, truncated := svc.Logs().Since(since, limit)
		writeJSON(w, http.StatusOK, map[string]any{
			"entries":   entries,
			"next_seq":  nextSeq,
			"truncated": truncated,
		})
	})

	mux.HandleFunc("POST /api/logs/clear", func(w http.ResponseWriter, r *http.Request) {
		svc.Logs().Clear()
		svc.Logs().AppendSystem("info", "logs cleared")
		writeJSON(w, http.StatusOK, map[string]bool{
			"ok": true,
		})
	})

	// 节点与订阅管理 API
	mux.HandleFunc("GET /api/profiles", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"state":  svc.Profiles().Snapshot(),
			"status": svc.Status(),
		})
	})

	// 轻量节点列表：仅返回值，不含 RawURI/Outbound，供控制中心等内存受限的宿主使用。
	mux.HandleFunc("GET /api/nodes", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, svc.NodeListView())
	})

	mux.HandleFunc("GET /api/nodes/manual/detail", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		detail, err := svc.ManualNodeDetailByID(id)
		if err != nil {
			writeManualError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, detail)
	})

	mux.HandleFunc("POST /api/nodes/manual/save", func(w http.ResponseWriter, r *http.Request) {
		var req ManualNodeInput
		if err := decodeJSONBody(r, &req); err != nil {
			writeManualError(w, http.StatusBadRequest, err)
			return
		}
		result, err := svc.SaveManualNode(req)
		if result != nil && result.Saved {
			writeJSON(w, http.StatusOK, result)
			return
		}
		if err == nil {
			err = errors.New("保存手动节点失败")
		}
		writeManualError(w, http.StatusBadRequest, err)
	})

	mux.HandleFunc("POST /api/nodes/clone", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		result, err := svc.CloneNode(req.ID)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})

	mux.HandleFunc("GET /api/nodes/share", func(w http.ResponseWriter, r *http.Request) {
		result, err := svc.ShareNodeByID(r.URL.Query().Get("id"))
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		// 分享内容包含节点密钥，禁止任何本地缓存或代理缓存。
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		writeJSON(w, http.StatusOK, result)
	})

	mux.HandleFunc("POST /api/nodes/import", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Content string `json:"content"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		parsed, err := ParseImportContent(req.Content)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		valid, err := svc.ValidateNodes(parsed)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		added, state, err := svc.Profiles().AddManualNodes(valid)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		svc.Logs().AppendSystem("info", fmt.Sprintf("imported %d manual node(s)", len(added)))
		writeJSON(w, http.StatusOK, map[string]any{
			"added_count": len(added),
			"added":       added,
			"state":       state,
			"status":      svc.Status(),
		})
	})

	mux.HandleFunc("POST /api/nodes/delete", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if node, getErr := svc.Profiles().GetNode(req.ID); getErr == nil && node.SubID == ManualSubID {
			result, err := svc.DeleteManualNode(req.ID)
			if err != nil {
				writeManualError(w, http.StatusBadRequest, err)
				return
			}
			writeJSON(w, http.StatusOK, result)
			return
		}
		state, err := svc.Profiles().DeleteNode(req.ID)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		svc.Traffic().DropNode(req.ID)
		writeJSON(w, http.StatusOK, map[string]any{
			"state":  state,
			"status": svc.Status(),
		})
	})

	mux.HandleFunc("POST /api/selection", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode             string `json:"mode"`
			NodeID           string `json:"node_id"`
			RestartIfRunning bool   `json:"restart_if_running"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		state, status, err := svc.ApplySelection(req.Mode, req.NodeID, req.RestartIfRunning)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":  err.Error(),
				"state":  state,
				"status": status,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"state":  state,
			"status": status,
		})
	})

	mux.HandleFunc("POST /api/nodes/ping", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			NodeIDs []string `json:"node_ids"`
		}
		if r.Body != nil {
			_ = decodeJSONBody(r, &req)
		}
		snapshot := svc.Profiles().Snapshot()
		targets := snapshot.Nodes
		if len(req.NodeIDs) > 0 {
			wanted := make(map[string]struct{}, len(req.NodeIDs))
			for _, id := range req.NodeIDs {
				wanted[id] = struct{}{}
			}
			filtered := make([]Node, 0, len(req.NodeIDs))
			for _, n := range snapshot.Nodes {
				if _, ok := wanted[n.ID]; ok {
					filtered = append(filtered, n)
				}
			}
			targets = filtered
		}
		results := MeasureNodesLatency(r.Context(), targets)
		updated := svc.Profiles().UpdateLatencies(results)
		writeJSON(w, http.StatusOK, map[string]any{
			"results": results,
			"state":   updated,
		})
	})

	mux.HandleFunc("POST /api/nodes/ping/jobs", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			NodeIDs []string `json:"node_ids"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		snapshot := svc.Profiles().Snapshot()
		targets, err := selectPingTargets(snapshot.Nodes, req.NodeIDs)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		job, conflict := svc.StartPingJob(targets)
		if conflict {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": "已有测速任务正在进行",
				"job":   job,
			})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
	})

	mux.HandleFunc("GET /api/nodes/ping/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		job, ok := svc.PingJobByID(r.PathValue("id"))
		if !ok {
			writeError(w, http.StatusNotFound, errors.New("测速任务不存在或已过期"))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"job": job})
	})

	mux.HandleFunc("POST /api/nodes/ping/jobs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		job, ok := svc.CancelPingJob(r.PathValue("id"))
		if !ok {
			writeError(w, http.StatusNotFound, errors.New("测速任务不存在或已过期"))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"job": job})
	})

	mux.HandleFunc("POST /api/subscriptions/save", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			URL      string `json:"url"`
			FetchNow bool   `json:"fetch_now"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		req.URL = strings.TrimSpace(req.URL)
		if req.Name == "" || req.URL == "" {
			writeError(w, http.StatusBadRequest, errors.New("订阅名称和链接不能为空"))
			return
		}
		sub, state, err := svc.Profiles().UpsertSubscription(req.ID, req.Name, req.URL)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		var fetchWarning string
		var updateWarning string
		if req.FetchNow {
			res, fetchErr := svc.UpdateSubscription(r.Context(), sub)
			if fetchErr != nil {
				fetchWarning = sanitizeSubscriptionError(fetchErr)
				if res.Error != "" {
					fetchWarning = res.Error
				}
				state = svc.Profiles().Snapshot()
			} else {
				sub = res.Subscription
				state = res.State
				updateWarning = res.Warning
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"subscription":  sub,
			"state":         state,
			"status":        svc.Status(),
			"fetch_warning": fetchWarning,
			"warning":       updateWarning,
		})
	})

	mux.HandleFunc("POST /api/subscriptions/update", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
		}
		if r.Body != nil {
			_ = decodeJSONBody(r, &req)
		}
		if req.ID != "" {
			sub, err := svc.Profiles().GetSubscription(req.ID)
			if err != nil {
				writeError(w, http.StatusBadRequest, err)
				return
			}
			res, err := svc.UpdateSubscription(r.Context(), sub)
			if err != nil {
				writeError(w, http.StatusBadRequest, errors.New(sanitizeSubscriptionError(err)))
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"subscription": res.Subscription,
				"state":        res.State,
				"status":       svc.Status(),
				"warning":      res.Warning,
			})
			return
		}

		// 更新全部订阅：并发执行、单条失败隔离，始终以 HTTP 200 返回逐条结果。
		snapshot := svc.Profiles().Snapshot()
		if len(snapshot.Subscriptions) == 0 {
			writeError(w, http.StatusBadRequest, errors.New("暂无可更新的订阅"))
			return
		}
		results := svc.UpdateAllSubscriptions(r.Context(), snapshot.Subscriptions)
		successCount := 0
		failedCount := 0
		var warning string
		for _, res := range results {
			if res.OK {
				successCount++
				continue
			}
			failedCount++
			if warning == "" {
				name := res.Name
				if name == "" {
					name = "未命名订阅"
				}
				warning = fmt.Sprintf("%s: %s", name, res.Error)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"results":       results,
			"success_count": successCount,
			"failed_count":  failedCount,
			"updated_count": successCount,
			"warning":       warning,
			"state":         svc.Profiles().Snapshot(),
			"status":        svc.Status(),
		})
	})

	mux.HandleFunc("POST /api/subscriptions/delete", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		state, err := svc.Profiles().DeleteSubscription(req.ID)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"state":  state,
			"status": svc.Status(),
		})
	})

	// 扫码内容智能识别（区分节点链接与订阅链接）
	mux.HandleFunc("POST /api/import/inspect", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Content string `json:"content"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		res, err := InspectScanContent(req.Content)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if len(res.Nodes) > 0 {
			if valid, valErr := svc.ValidateNodes(res.Nodes); valErr == nil && len(valid) > 0 {
				res.Nodes = valid
			} else if res.Kind == "node" {
				if valErr != nil {
					writeError(w, http.StatusBadRequest, valErr)
					return
				}
				writeError(w, http.StatusBadRequest, errors.New("节点配置校验未通过"))
				return
			} else {
				res.Nodes = nil
				res.Ambiguous = false
			}
		}
		writeJSON(w, http.StatusOK, res)
	})

	// 路由规则与 Loyalsoldier 资源管理 API
	mux.HandleFunc("GET /api/routing", func(w http.ResponseWriter, r *http.Request) {
		rules, presets, res := svc.RoutingSnapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"rules":     rules,
			"presets":   presets,
			"resources": res,
			"state":     svc.Profiles().Snapshot(),
			"status":    svc.Status(),
		})
	})

	mux.HandleFunc("POST /api/routing/save", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Rules            []RoutingRule `json:"rules"`
			Reset            bool          `json:"reset"`
			RestartIfRunning *bool         `json:"restart_if_running"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		restart := true
		if req.RestartIfRunning != nil {
			restart = *req.RestartIfRunning
		}
		state, res, status, err := svc.SaveRoutingRules(r.Context(), req.Rules, req.Reset, restart)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":     err.Error(),
				"rules":     state.RoutingRules,
				"resources": res,
				"state":     state,
				"status":    status,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"rules":     state.RoutingRules,
			"resources": res,
			"state":     state,
			"status":    status,
		})
	})

	mux.HandleFunc("POST /api/routing/update", func(w http.ResponseWriter, r *http.Request) {
		res, status, err := svc.UpdateRoutingResources(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"error":     err.Error(),
				"resources": res,
				"state":     svc.Profiles().Snapshot(),
				"status":    status,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"resources": res,
			"state":     svc.Profiles().Snapshot(),
			"status":    status,
		})
	})

	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, svc.SettingsView())
	})

	mux.HandleFunc("PUT /api/settings", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Body == nil {
			writeError(w, http.StatusBadRequest, errors.New("请求体不能为空"))
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024+1))
		if err != nil {
			writeError(w, http.StatusBadRequest, errors.New("无法读取请求体"))
			return
		}
		if len(raw) > 4*1024*1024 {
			writeError(w, http.StatusRequestEntityTooLarge, errors.New("请求体过大"))
			return
		}
		next, err := decodeSettingsPUT(raw)
		if err != nil {
			writeSettingsAPIError(w, http.StatusBadRequest, err, true)
			return
		}
		view, err := svc.SaveSettings(next)
		if err != nil {
			var validationErr *settingsValidationError
			if errors.As(err, &validationErr) {
				writeSettingsAPIError(w, http.StatusBadRequest, err, true)
			} else {
				writeError(w, http.StatusInternalServerError, err)
			}
			return
		}
		writeJSON(w, http.StatusOK, view)
	})

	mux.HandleFunc("POST /api/settings/reset", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		view, err := svc.ResetSettings()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, view)
	})

	return mux
}

// updateSingleSubscription 保留旧辅助签名供已有调用方与测试使用，底层走带单飞保护的更新流程。
func updateSingleSubscription(r *http.Request, svc *Service, sub Subscription) (Subscription, ProfileState, error) {
	res, err := svc.UpdateSubscription(r.Context(), sub)
	if err != nil {
		return Subscription{}, ProfileState{}, err
	}
	return res.Subscription, res.State, nil
}

func decodeJSONBody(r *http.Request, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return nil
	}
	return json.Unmarshal(body, dst)
}

func writeError(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{
		"error": err.Error(),
	})
}

func writeConnectionsError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	if errors.Is(err, errConnectionsCoreStopped) {
		code = http.StatusConflict
	} else if errors.Is(err, errConnectionsUnavailable) {
		code = http.StatusServiceUnavailable
	}
	writeError(w, code, err)
}

func writeManualError(w http.ResponseWriter, code int, err error) {
	payload := map[string]any{"error": err.Error()}
	var fieldErr *manualFieldError
	if errors.As(err, &fieldErr) && fieldErr.Field != "" {
		payload["field"] = fieldErr.Field
	}
	writeJSON(w, code, payload)
}

func writeSettingsAPIError(w http.ResponseWriter, code int, err error, includeField bool) {
	payload := map[string]any{"error": err.Error()}
	if includeField {
		var validationErr *settingsValidationError
		if errors.As(err, &validationErr) && validationErr.Field != "" {
			payload["field"] = validationErr.Field
		}
	}
	writeJSON(w, code, payload)
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}
