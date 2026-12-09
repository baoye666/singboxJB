package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
)

// NewAPIHandler 构建本地控制 HTTP 路由。
func NewAPIHandler(svc *Service) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, svc.Status())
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
		writeJSON(w, http.StatusOK, map[string]string{
			"config": saved,
		})
	})

	mux.HandleFunc("POST /api/config/reset", func(w http.ResponseWriter, r *http.Request) {
		saved, err := svc.ResetConfig()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"config": saved,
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

	return mux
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

func writeJSON(w http.ResponseWriter, code int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}
