package main

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ManualNodeInput 是 App 手动节点表单提交的扁平字段集合。
// fields 中的键与 iOS 表单一一对应，后端负责白名单读取并组出站配置。
type ManualNodeInput struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Name   string         `json:"name"`
	Server string         `json:"server"`
	Port   int            `json:"port"`
	Fields map[string]any `json:"fields"`
}

// ManualNodeDetail 用于编辑时回填表单；node 不含 outbound/raw_uri，避免把密钥再暴露一份。
// Editable 为 false 表示节点含表单无法表示的字段，App 应禁用编辑以免保存时丢字段。
type ManualNodeDetail struct {
	Node              ManualNodeSummary `json:"node"`
	Fields            map[string]any    `json:"fields"`
	Editable          bool              `json:"editable"`
	UnsupportedFields []string          `json:"unsupported_fields"`
}

// ManualNodeSummary 是手动节点编辑页需要的节点元信息。
type ManualNodeSummary struct {
	ID        string `json:"id"`
	SubID     string `json:"sub_id"`
	GroupName string `json:"group_name"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Server    string `json:"server"`
	Port      int    `json:"port"`
	LatencyMs int    `json:"latency_ms"`
}

// manualFieldError 携带表单字段名，供 App 精确定位出错项。
type manualFieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e *manualFieldError) Error() string { return e.Message }

func manualFieldErr(field, format string, args ...any) error {
	return &manualFieldError{Field: field, Message: fmt.Sprintf(format, args...)}
}

var manualUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

var manualProtocols = map[string]bool{
	"vless": true, "vmess": true, "trojan": true, "shadowsocks": true, "hysteria2": true,
	"tuic": true, "naive": true, "anytls": true, "socks": true, "http": true,
}

var manualDefaultPorts = map[string]int{
	"vless": 443, "vmess": 443, "trojan": 443, "shadowsocks": 8388, "hysteria2": 443,
	"tuic": 443, "naive": 443, "anytls": 443, "socks": 1080, "http": 80,
}

var manualTLSFingerprints = map[string]bool{
	"chrome": true, "firefox": true, "safari": true, "ios": true, "android": true,
	"edge": true, "360": true, "qq": true, "random": true, "randomized": true,
}

var manualSSMethods = map[string]bool{
	"none": true, "aes-128-gcm": true, "aes-192-gcm": true, "aes-256-gcm": true,
	"chacha20-ietf-poly1305": true, "xchacha20-ietf-poly1305": true,
	"2022-blake3-aes-128-gcm": true, "2022-blake3-aes-256-gcm": true,
	"2022-blake3-chacha20-poly1305": true, "aes-128-ctr": true, "aes-192-ctr": true,
	"aes-256-ctr": true, "aes-128-cfb": true, "aes-192-cfb": true, "aes-256-cfb": true,
	"rc4-md5": true, "chacha20-ietf": true, "xchacha20": true,
}

func manualAllowedFields(typ string) map[string]bool {
	allowed := map[string]bool{}
	add := func(keys ...string) {
		for _, k := range keys {
			allowed[k] = true
		}
	}
	tlsKeys := []string{"tls_sni", "tls_insecure", "tls_alpn", "tls_fingerprint"}
	realityKeys := []string{"tls_reality_public_key", "tls_reality_short_id"}
	transportKeys := []string{"transport_type", "transport_path", "transport_host", "transport_service_name", "transport_early_data", "transport_early_data_header"}
	muxKeys := []string{"mux_enabled", "mux_protocol", "mux_max_connections", "mux_padding", "mux_brutal_enabled", "mux_brutal_up", "mux_brutal_down"}

	switch typ {
	case "vless":
		add("uuid", "flow", "packet_encoding", "tls_mode")
		add(tlsKeys...)
		add(realityKeys...)
		add(transportKeys...)
		add(muxKeys...)
	case "vmess":
		add("uuid", "security", "alter_id", "tls_mode")
		add(tlsKeys...)
		add(transportKeys...)
		add(muxKeys...)
	case "trojan":
		add("password", "tls_mode")
		add(tlsKeys...)
		add(realityKeys...)
		add(transportKeys...)
		add(muxKeys...)
	case "shadowsocks":
		add("method", "password", "plugin", "plugin_custom", "plugin_opts")
		add(muxKeys...)
	case "hysteria2":
		add("password", "up_mbps", "down_mbps", "obfs_type", "obfs_password", "server_ports", "hop_interval")
		add(tlsKeys...)
	case "tuic":
		add("uuid", "password", "congestion_control", "udp_relay_mode", "zero_rtt_handshake")
		add(tlsKeys...)
	case "naive":
		add("username", "password", "quic", "quic_congestion_control", "insecure_concurrency", "udp_over_tcp", "extra_headers", "tls_sni")
	case "anytls":
		add("password")
		add(tlsKeys...)
	case "socks":
		add("username", "password")
	case "http":
		add("username", "password", "tls_mode", "tls_sni", "tls_insecure")
	}
	return allowed
}

// BuildManualOutbound 将扁平表单字段构建为 sing-box 出站对象。
func BuildManualOutbound(typ, server string, port int, fields map[string]any) (map[string]any, error) {
	typ = strings.ToLower(strings.TrimSpace(typ))
	if !manualProtocols[typ] {
		return nil, manualFieldErr("type", "不支持的协议类型: %s", typ)
	}
	server = strings.TrimSpace(server)
	if server == "" {
		return nil, manualFieldErr("server", "服务器地址不能为空")
	}
	if len(server) > 255 || strings.ContainsAny(server, " \t\r\n/") || strings.Contains(server, "://") {
		return nil, manualFieldErr("server", "服务器地址格式不正确")
	}
	if port == 0 {
		port = manualDefaultPorts[typ]
	}
	if port < 1 || port > 65535 {
		return nil, manualFieldErr("port", "端口必须在 1-65535 之间")
	}
	if fields == nil {
		fields = map[string]any{}
	}
	allowed := manualAllowedFields(typ)
	for k, v := range fields {
		if v == nil {
			continue
		}
		if !allowed[k] {
			return nil, manualFieldErr(k, "当前协议不支持字段: %s", k)
		}
	}

	out := map[string]any{
		"type":        typ,
		"server":      server,
		"server_port": port,
	}

	switch typ {
	case "vless":
		uuid, err := manualRequiredString(fields, "uuid", "UUID")
		if err != nil {
			return nil, err
		}
		if !manualUUIDPattern.MatchString(uuid) {
			return nil, manualFieldErr("uuid", "UUID 格式不正确")
		}
		out["uuid"] = uuid
		flow, err := manualStringField(fields, "flow", "")
		if err != nil {
			return nil, err
		}
		if flow != "" && flow != "xtls-rprx-vision" {
			return nil, manualFieldErr("flow", "不支持的 Flow: %s", flow)
		}
		if flow != "" {
			out["flow"] = flow
		}
		pe, err := manualStringField(fields, "packet_encoding", "")
		if err != nil {
			return nil, err
		}
		switch pe {
		case "", "xudp", "packetaddr":
		default:
			return nil, manualFieldErr("packet_encoding", "不支持的 packet_encoding: %s", pe)
		}
		if pe != "" {
			out["packet_encoding"] = pe
		}
		mode, err := manualTLSMode(fields, []string{"none", "tls", "reality"}, "none")
		if err != nil {
			return nil, err
		}
		transportType, err := manualTransportType(fields)
		if err != nil {
			return nil, err
		}
		if flow == "xtls-rprx-vision" {
			if mode == "none" {
				return nil, manualFieldErr("flow", "xtls-rprx-vision 必须配合 TLS 或 Reality")
			}
			if transportType != "tcp" {
				return nil, manualFieldErr("transport_type", "xtls-rprx-vision 仅支持 tcp 传输")
			}
		}
		tls, err := manualBuildTLS(mode, fields, false)
		if err != nil {
			return nil, err
		}
		if tls != nil {
			out["tls"] = tls
		}
		if tr, err := manualBuildTransport(fields); err != nil {
			return nil, err
		} else if tr != nil {
			out["transport"] = tr
		}
		if mx, err := manualBuildMux(fields); err != nil {
			return nil, err
		} else if mx != nil {
			out["multiplex"] = mx
		}
	case "vmess":
		uuid, err := manualRequiredString(fields, "uuid", "UUID")
		if err != nil {
			return nil, err
		}
		if !manualUUIDPattern.MatchString(uuid) {
			return nil, manualFieldErr("uuid", "UUID 格式不正确")
		}
		out["uuid"] = uuid
		security, err := manualEnumField(fields, "security", "auto", []string{"auto", "none", "zero", "aes-128-cfb", "aes-128-gcm", "chacha20-poly1305"})
		if err != nil {
			return nil, err
		}
		out["security"] = security
		alterID, err := manualIntField(fields, "alter_id", 0)
		if err != nil {
			return nil, err
		}
		if alterID < 0 || alterID > 65535 {
			return nil, manualFieldErr("alter_id", "AlterId 必须在 0-65535 之间")
		}
		out["alter_id"] = alterID
		mode, err := manualTLSMode(fields, []string{"none", "tls"}, "none")
		if err != nil {
			return nil, err
		}
		tls, err := manualBuildTLS(mode, fields, false)
		if err != nil {
			return nil, err
		}
		if tls != nil {
			out["tls"] = tls
		}
		if tr, err := manualBuildTransport(fields); err != nil {
			return nil, err
		} else if tr != nil {
			out["transport"] = tr
		}
		if mx, err := manualBuildMux(fields); err != nil {
			return nil, err
		} else if mx != nil {
			out["multiplex"] = mx
		}
	case "trojan":
		password, err := manualRequiredString(fields, "password", "密码")
		if err != nil {
			return nil, err
		}
		out["password"] = password
		mode, err := manualTLSMode(fields, []string{"none", "tls", "reality"}, "tls")
		if err != nil {
			return nil, err
		}
		tls, err := manualBuildTLS(mode, fields, false)
		if err != nil {
			return nil, err
		}
		if tls != nil {
			out["tls"] = tls
		}
		if tr, err := manualBuildTransport(fields); err != nil {
			return nil, err
		} else if tr != nil {
			out["transport"] = tr
		}
		if mx, err := manualBuildMux(fields); err != nil {
			return nil, err
		} else if mx != nil {
			out["multiplex"] = mx
		}
	case "shadowsocks":
		method, err := manualEnumField(fields, "method", "aes-256-gcm", nil)
		if err != nil {
			return nil, err
		}
		if !manualSSMethods[method] {
			return nil, manualFieldErr("method", "不支持的加密方式: %s", method)
		}
		out["method"] = method
		password, err := manualRequiredString(fields, "password", "密码")
		if err != nil {
			return nil, err
		}
		out["password"] = password
		plugin, err := manualEnumField(fields, "plugin", "none", []string{"none", "obfs-local", "v2ray-plugin", "custom"})
		if err != nil {
			return nil, err
		}
		custom, err := manualStringField(fields, "plugin_custom", "")
		if err != nil {
			return nil, err
		}
		opts, err := manualStringField(fields, "plugin_opts", "")
		if err != nil {
			return nil, err
		}
		if plugin == "custom" {
			if custom == "" {
				return nil, manualFieldErr("plugin_custom", "自定义插件名不能为空")
			}
			plugin = custom
		} else if custom != "" {
			return nil, manualFieldErr("plugin_custom", "仅自定义插件时可填写插件名")
		}
		if plugin != "none" {
			out["plugin"] = plugin
			if opts != "" {
				out["plugin_opts"] = opts
			}
		} else if opts != "" {
			return nil, manualFieldErr("plugin_opts", "未选择插件时不能填写插件参数")
		}
		if mx, err := manualBuildMux(fields); err != nil {
			return nil, err
		} else if mx != nil {
			out["multiplex"] = mx
		}
	case "hysteria2":
		password, err := manualRequiredString(fields, "password", "密码")
		if err != nil {
			return nil, err
		}
		out["password"] = password
		up, err := manualIntField(fields, "up_mbps", 0)
		if err != nil {
			return nil, err
		}
		down, err := manualIntField(fields, "down_mbps", 0)
		if err != nil {
			return nil, err
		}
		if (up == 0) != (down == 0) {
			return nil, manualFieldErr("up_mbps", "上行与下行带宽需要同时填写或同时留空")
		}
		if up < 0 || down < 0 {
			return nil, manualFieldErr("up_mbps", "带宽必须是正整数")
		}
		if up > 0 {
			out["up_mbps"] = up
			out["down_mbps"] = down
		}
		obfsType, err := manualEnumField(fields, "obfs_type", "none", []string{"none", "salamander"})
		if err != nil {
			return nil, err
		}
		obfsPassword, err := manualStringField(fields, "obfs_password", "")
		if err != nil {
			return nil, err
		}
		if obfsType != "none" {
			if obfsPassword == "" {
				return nil, manualFieldErr("obfs_password", "开启混淆后必须填写混淆密码")
			}
			out["obfs"] = map[string]any{"type": obfsType, "password": obfsPassword}
		} else if obfsPassword != "" {
			return nil, manualFieldErr("obfs_password", "未开启混淆时不能填写混淆密码")
		}
		rawPorts, err := manualStringField(fields, "server_ports", "")
		if err != nil {
			return nil, err
		}
		if rawPorts != "" {
			ports, err := manualParseServerPorts(rawPorts)
			if err != nil {
				return nil, err
			}
			out["server_ports"] = ports
		}
		hop, err := manualStringField(fields, "hop_interval", "")
		if err != nil {
			return nil, err
		}
		if hop != "" {
			d, err := time.ParseDuration(hop)
			if err != nil || d <= 0 {
				return nil, manualFieldErr("hop_interval", "端口跳跃间隔格式不正确，例如 30s")
			}
			out["hop_interval"] = hop
		}
		tls, err := manualBuildTLS("tls", fields, false)
		if err != nil {
			return nil, err
		}
		out["tls"] = tls
	case "tuic":
		uuid, err := manualRequiredString(fields, "uuid", "UUID")
		if err != nil {
			return nil, err
		}
		if !manualUUIDPattern.MatchString(uuid) {
			return nil, manualFieldErr("uuid", "UUID 格式不正确")
		}
		out["uuid"] = uuid
		password, err := manualRequiredString(fields, "password", "密码")
		if err != nil {
			return nil, err
		}
		out["password"] = password
		cc, err := manualEnumField(fields, "congestion_control", "bbr", []string{"bbr", "cubic", "new_reno"})
		if err != nil {
			return nil, err
		}
		out["congestion_control"] = cc
		relay, err := manualEnumField(fields, "udp_relay_mode", "native", []string{"native", "quic"})
		if err != nil {
			return nil, err
		}
		out["udp_relay_mode"] = relay
		zeroRTT, err := manualBoolField(fields, "zero_rtt_handshake", false)
		if err != nil {
			return nil, err
		}
		if zeroRTT {
			out["zero_rtt_handshake"] = true
		}
		tls, err := manualBuildTLS("tls", fields, false)
		if err != nil {
			return nil, err
		}
		out["tls"] = tls
	case "naive":
		username, err := manualStringField(fields, "username", "")
		if err != nil {
			return nil, err
		}
		password, err := manualStringField(fields, "password", "")
		if err != nil {
			return nil, err
		}
		if username != "" {
			out["username"] = username
		}
		if password != "" {
			out["password"] = password
		}
		quic, err := manualBoolField(fields, "quic", false)
		if err != nil {
			return nil, err
		}
		if quic {
			out["quic"] = true
			cc, err := manualEnumField(fields, "quic_congestion_control", "bbr", []string{"bbr", "bbr2", "cubic", "reno"})
			if err != nil {
				return nil, err
			}
			out["quic_congestion_control"] = cc
		}
		ic, err := manualIntField(fields, "insecure_concurrency", 0)
		if err != nil {
			return nil, err
		}
		if ic < 0 {
			return nil, manualFieldErr("insecure_concurrency", "并发数必须为正整数")
		}
		if ic > 0 {
			out["insecure_concurrency"] = ic
		}
		uot, err := manualBoolField(fields, "udp_over_tcp", false)
		if err != nil {
			return nil, err
		}
		if uot {
			out["udp_over_tcp"] = map[string]any{"enabled": true}
		}
		rawHeaders, err := manualStringField(fields, "extra_headers", "")
		if err != nil {
			return nil, err
		}
		if rawHeaders != "" {
			headers, err := manualParseHeaders(rawHeaders)
			if err != nil {
				return nil, err
			}
			out["extra_headers"] = headers
		}
		sni, err := manualStringField(fields, "tls_sni", "")
		if err != nil {
			return nil, err
		}
		tls := map[string]any{"enabled": true}
		if sni != "" {
			tls["server_name"] = sni
		}
		out["tls"] = tls
	case "anytls":
		password, err := manualRequiredString(fields, "password", "密码")
		if err != nil {
			return nil, err
		}
		out["password"] = password
		tls, err := manualBuildTLS("tls", fields, false)
		if err != nil {
			return nil, err
		}
		out["tls"] = tls
	case "socks":
		username, err := manualStringField(fields, "username", "")
		if err != nil {
			return nil, err
		}
		password, err := manualStringField(fields, "password", "")
		if err != nil {
			return nil, err
		}
		out["version"] = "5"
		if username != "" {
			out["username"] = username
		}
		if password != "" {
			out["password"] = password
		}
	case "http":
		username, err := manualStringField(fields, "username", "")
		if err != nil {
			return nil, err
		}
		password, err := manualStringField(fields, "password", "")
		if err != nil {
			return nil, err
		}
		if username != "" {
			out["username"] = username
		}
		if password != "" {
			out["password"] = password
		}
		mode, err := manualTLSMode(fields, []string{"none", "tls"}, "none")
		if err != nil {
			return nil, err
		}
		if mode == "tls" {
			tls, err := manualBuildTLS("tls", fields, true)
			if err != nil {
				return nil, err
			}
			out["tls"] = tls
		}
	}
	return out, nil
}

func manualRequiredString(fields map[string]any, key, label string) (string, error) {
	s, err := manualStringField(fields, key, "")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(s) == "" {
		return "", manualFieldErr(key, "%s不能为空", label)
	}
	return s, nil
}

func manualStringField(fields map[string]any, key, def string) (string, error) {
	raw, ok := fields[key]
	if !ok || raw == nil {
		return def, nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", manualFieldErr(key, "%s 必须是字符串", key)
	}
	return s, nil
}

func manualIntField(fields map[string]any, key string, def int) (int, error) {
	raw, ok := fields[key]
	if !ok || raw == nil {
		return def, nil
	}
	switch v := raw.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
			return 0, manualFieldErr(key, "%s 必须是整数", key)
		}
		return int(v), nil
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return 0, manualFieldErr(key, "%s 必须是整数", key)
		}
		return int(n), nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0, manualFieldErr(key, "%s 必须是整数", key)
		}
		return n, nil
	default:
		return 0, manualFieldErr(key, "%s 必须是整数", key)
	}
}

func manualBoolField(fields map[string]any, key string, def bool) (bool, error) {
	raw, ok := fields[key]
	if !ok || raw == nil {
		return def, nil
	}
	b, ok := raw.(bool)
	if !ok {
		return false, manualFieldErr(key, "%s 必须是布尔值", key)
	}
	return b, nil
}

func manualEnumField(fields map[string]any, key, def string, allowed []string) (string, error) {
	s, err := manualStringField(fields, key, def)
	if err != nil {
		return "", err
	}
	s = strings.TrimSpace(s)
	if s == "" {
		s = def
	}
	if allowed != nil {
		for _, a := range allowed {
			if s == a {
				return s, nil
			}
		}
		return "", manualFieldErr(key, "不支持的取值: %s", s)
	}
	return s, nil
}

func manualTLSMode(fields map[string]any, allowed []string, def string) (string, error) {
	mode, err := manualEnumField(fields, "tls_mode", def, allowed)
	if err != nil {
		return "", err
	}
	return mode, nil
}

func manualBuildTLS(mode string, fields map[string]any, noALPN bool) (map[string]any, error) {
	if mode == "" || mode == "none" {
		return nil, nil
	}
	sni, err := manualStringField(fields, "tls_sni", "")
	if err != nil {
		return nil, err
	}
	insecure, err := manualBoolField(fields, "tls_insecure", false)
	if err != nil {
		return nil, err
	}
	rawALPN, err := manualStringField(fields, "tls_alpn", "")
	if err != nil {
		return nil, err
	}
	alpn := splitCSV(rawALPN)
	fp, err := manualStringField(fields, "tls_fingerprint", "")
	if err != nil {
		return nil, err
	}
	fp = strings.TrimSpace(fp)
	if fp != "" && !manualTLSFingerprints[fp] {
		return nil, manualFieldErr("tls_fingerprint", "不支持的 uTLS 指纹: %s", fp)
	}
	pbk, err := manualStringField(fields, "tls_reality_public_key", "")
	if err != nil {
		return nil, err
	}
	sid, err := manualStringField(fields, "tls_reality_short_id", "")
	if err != nil {
		return nil, err
	}
	pbk = strings.TrimSpace(pbk)
	sid = strings.TrimSpace(sid)

	if mode == "reality" {
		if strings.TrimSpace(sni) == "" {
			return nil, manualFieldErr("tls_sni", "Reality 模式必须填写 SNI")
		}
		if pbk == "" {
			return nil, manualFieldErr("tls_reality_public_key", "Reality 公钥不能为空")
		}
		if insecure {
			return nil, manualFieldErr("tls_insecure", "Reality 模式不支持跳过证书校验")
		}
		if err := manualValidateRealityPublicKey(pbk); err != nil {
			return nil, err
		}
		if err := manualValidateShortID(sid); err != nil {
			return nil, err
		}
		if fp == "" {
			fp = "chrome"
		}
	} else if mode == "tls" {
		if pbk != "" || sid != "" {
			return nil, manualFieldErr("tls_reality_public_key", "仅 Reality 模式可填写公钥/ShortID")
		}
	}

	tls := map[string]any{"enabled": true}
	if strings.TrimSpace(sni) != "" {
		tls["server_name"] = strings.TrimSpace(sni)
	}
	if insecure {
		tls["insecure"] = true
	}
	if !noALPN && len(alpn) > 0 {
		tls["alpn"] = alpn
	}
	if fp != "" {
		tls["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
	}
	if mode == "reality" {
		reality := map[string]any{"enabled": true, "public_key": pbk}
		if sid != "" {
			reality["short_id"] = sid
		}
		tls["reality"] = reality
	}
	return tls, nil
}

func manualValidateRealityPublicKey(pbk string) error {
	decoders := []*base64.Encoding{base64.RawStdEncoding, base64.StdEncoding, base64.RawURLEncoding, base64.URLEncoding}
	for _, dec := range decoders {
		if b, err := dec.DecodeString(pbk); err == nil {
			if len(b) != 32 {
				return manualFieldErr("tls_reality_public_key", "Reality 公钥必须是 32 字节的 Base64")
			}
			return nil
		}
	}
	return manualFieldErr("tls_reality_public_key", "Reality 公钥不是有效的 Base64")
}

func manualValidateShortID(sid string) error {
	if sid == "" {
		return nil
	}
	if len(sid) > 16 || len(sid)%2 != 0 {
		return manualFieldErr("tls_reality_short_id", "ShortID 必须是不超过 16 位的偶数长度 Hex")
	}
	if _, err := hex.DecodeString(sid); err != nil {
		return manualFieldErr("tls_reality_short_id", "ShortID 必须是十六进制字符串")
	}
	return nil
}

func manualTransportType(fields map[string]any) (string, error) {
	if _, ok := fields["transport_type"]; !ok {
		return "tcp", nil
	}
	return manualEnumField(fields, "transport_type", "tcp", []string{"tcp", "ws", "grpc", "http", "httpupgrade"})
}

func manualBuildTransport(fields map[string]any) (map[string]any, error) {
	typ, err := manualTransportType(fields)
	if err != nil {
		return nil, err
	}
	path, err := manualStringField(fields, "transport_path", "")
	if err != nil {
		return nil, err
	}
	host, err := manualStringField(fields, "transport_host", "")
	if err != nil {
		return nil, err
	}
	service, err := manualStringField(fields, "transport_service_name", "")
	if err != nil {
		return nil, err
	}
	early, err := manualIntField(fields, "transport_early_data", 0)
	if err != nil {
		return nil, err
	}
	earlyHeader, err := manualStringField(fields, "transport_early_data_header", "")
	if err != nil {
		return nil, err
	}
	switch typ {
	case "tcp":
		return nil, nil
	case "ws":
		if path == "" {
			path = "/"
		}
		if early < 0 {
			return nil, manualFieldErr("transport_early_data", "Early Data 不能为负数")
		}
		tr := map[string]any{"type": "ws", "path": path}
		if host != "" {
			tr["headers"] = map[string]any{"Host": host}
		}
		if early > 0 {
			tr["max_early_data"] = early
			if earlyHeader == "" {
				earlyHeader = "Sec-WebSocket-Protocol"
			}
			tr["early_data_header_name"] = earlyHeader
		}
		return tr, nil
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if service != "" {
			tr["service_name"] = service
		}
		return tr, nil
	case "http":
		if path == "" {
			path = "/"
		}
		tr := map[string]any{"type": "http", "path": path}
		if host != "" {
			tr["host"] = splitCSV(host)
		}
		return tr, nil
	case "httpupgrade":
		if path == "" {
			path = "/"
		}
		tr := map[string]any{"type": "httpupgrade", "path": path}
		if host != "" {
			tr["host"] = host
		}
		return tr, nil
	}
	return nil, manualFieldErr("transport_type", "不支持的传输类型: %s", typ)
}

func manualBuildMux(fields map[string]any) (map[string]any, error) {
	enabled, err := manualBoolField(fields, "mux_enabled", false)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}
	protocol, err := manualEnumField(fields, "mux_protocol", "h2mux", []string{"h2mux", "smux", "yamux"})
	if err != nil {
		return nil, err
	}
	maxConn, err := manualIntField(fields, "mux_max_connections", 8)
	if err != nil {
		return nil, err
	}
	if maxConn < 1 || maxConn > 128 {
		return nil, manualFieldErr("mux_max_connections", "最大连接数必须在 1-128 之间")
	}
	padding, err := manualBoolField(fields, "mux_padding", true)
	if err != nil {
		return nil, err
	}
	mux := map[string]any{
		"enabled":         true,
		"protocol":        protocol,
		"max_connections": maxConn,
		"padding":         padding,
	}
	brutal, err := manualBoolField(fields, "mux_brutal_enabled", false)
	if err != nil {
		return nil, err
	}
	if brutal {
		up, err := manualIntField(fields, "mux_brutal_up", 0)
		if err != nil {
			return nil, err
		}
		down, err := manualIntField(fields, "mux_brutal_down", 0)
		if err != nil {
			return nil, err
		}
		if up <= 0 || down <= 0 {
			return nil, manualFieldErr("mux_brutal_up", "Brutal 上行/下行带宽必须为正整数")
		}
		mux["brutal"] = map[string]any{"enabled": true, "up_mbps": up, "down_mbps": down}
	}
	return mux, nil
}

func manualParseServerPorts(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		sep := "-"
		if strings.Contains(part, ":") {
			sep = ":"
		}
		if strings.Contains(part, sep) {
			bounds := strings.SplitN(part, sep, 2)
			start, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
			end, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
			if err1 != nil || err2 != nil || start < 1 || end > 65535 || start > end {
				return nil, manualFieldErr("server_ports", "端口跳跃范围不正确: %s", part)
			}
			out = append(out, fmt.Sprintf("%d:%d", start, end))
			continue
		}
		port, err := strconv.Atoi(part)
		if err != nil || port < 1 || port > 65535 {
			return nil, manualFieldErr("server_ports", "端口不正确: %s", part)
		}
		out = append(out, strconv.Itoa(port))
	}
	if len(out) == 0 {
		return nil, manualFieldErr("server_ports", "端口列表不能为空")
	}
	return out, nil
}

func manualParseHeaders(raw string) (map[string]string, error) {
	headers := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		idx := strings.Index(line, ":")
		if idx <= 0 {
			return nil, manualFieldErr("extra_headers", "请求头格式应为 Key: Value")
		}
		key := strings.TrimSpace(line[:idx])
		value := strings.TrimSpace(line[idx+1:])
		if key == "" {
			return nil, manualFieldErr("extra_headers", "请求头名称不能为空")
		}
		headers[key] = value
	}
	return headers, nil
}

// ManualFieldsFromOutbound 将已保存的出站配置反向提取为表单字段。
func ManualFieldsFromOutbound(typ string, outbound map[string]any) map[string]any {
	fields := map[string]any{}
	tls, _ := outbound["tls"].(map[string]any)
	reality, _ := tls["reality"].(map[string]any)
	utls, _ := tls["utls"].(map[string]any)
	tlsEnabled := tls != nil && toBoolValue(tls["enabled"])
	realityEnabled := tlsEnabled && reality != nil && toBoolValue(reality["enabled"])
	hasUTLS := tlsEnabled && utls != nil && toBoolValue(utls["enabled"])

	switch typ {
	case "vless", "vmess", "trojan":
		mode := "none"
		if tlsEnabled {
			mode = "tls"
			if realityEnabled {
				mode = "reality"
			}
		}
		fields["tls_mode"] = mode
		fields["tls_sni"] = outString(tls["server_name"])
		fields["tls_insecure"] = toBoolValue(tls["insecure"])
		fields["tls_alpn"] = strings.Join(outStringSlice(tls["alpn"]), ",")
		if hasUTLS {
			fields["tls_fingerprint"] = outString(utls["fingerprint"])
		} else {
			fields["tls_fingerprint"] = ""
		}
	case "http":
		mode := "none"
		if tlsEnabled {
			mode = "tls"
		}
		fields["tls_mode"] = mode
		fields["tls_sni"] = outString(tls["server_name"])
		fields["tls_insecure"] = toBoolValue(tls["insecure"])
	case "hysteria2", "tuic":
		fields["tls_sni"] = outString(tls["server_name"])
		fields["tls_insecure"] = toBoolValue(tls["insecure"])
		fields["tls_alpn"] = strings.Join(outStringSlice(tls["alpn"]), ",")
	case "anytls":
		fields["tls_sni"] = outString(tls["server_name"])
		fields["tls_insecure"] = toBoolValue(tls["insecure"])
		fields["tls_alpn"] = strings.Join(outStringSlice(tls["alpn"]), ",")
		if hasUTLS {
			fields["tls_fingerprint"] = outString(utls["fingerprint"])
		} else {
			fields["tls_fingerprint"] = ""
		}
	case "naive":
		fields["tls_sni"] = outString(tls["server_name"])
	}
	if realityEnabled {
		fields["tls_reality_public_key"] = outString(reality["public_key"])
		fields["tls_reality_short_id"] = outString(reality["short_id"])
	}

	switch typ {
	case "vless", "vmess", "trojan":
		transport, _ := outbound["transport"].(map[string]any)
		trType := "tcp"
		if transport != nil {
			trType = outString(transport["type"])
			if trType == "" {
				trType = "tcp"
			}
		}
		fields["transport_type"] = trType
		fields["transport_path"] = outString(transport["path"])
		fields["transport_service_name"] = outString(transport["service_name"])
		fields["transport_early_data"] = float64(toIntValue(transport["max_early_data"]))
		fields["transport_early_data_header"] = outString(transport["early_data_header_name"])
		if trType == "ws" || trType == "httpupgrade" {
			headers, _ := transport["headers"].(map[string]any)
			fields["transport_host"] = outString(headers["Host"])
		} else if trType == "http" {
			fields["transport_host"] = strings.Join(outStringSlice(transport["host"]), ",")
		} else {
			fields["transport_host"] = ""
		}
	}

	switch typ {
	case "vless", "vmess", "trojan", "shadowsocks":
		mux, _ := outbound["multiplex"].(map[string]any)
		muxEnabled := mux != nil && toBoolValue(mux["enabled"])
		fields["mux_enabled"] = muxEnabled
		if mux != nil {
			fields["mux_protocol"] = firstOutString(mux["protocol"], "h2mux")
			fields["mux_max_connections"] = float64(toIntValueDefault(mux["max_connections"], 8))
			fields["mux_padding"] = toBoolValueDefault(mux["padding"], true)
			brutal, _ := mux["brutal"].(map[string]any)
			fields["mux_brutal_enabled"] = brutal != nil && toBoolValue(brutal["enabled"])
			if brutal != nil {
				fields["mux_brutal_up"] = float64(toIntValue(brutal["up_mbps"]))
				fields["mux_brutal_down"] = float64(toIntValue(brutal["down_mbps"]))
			}
		} else {
			fields["mux_protocol"] = "h2mux"
			fields["mux_max_connections"] = float64(8)
			fields["mux_padding"] = true
			fields["mux_brutal_enabled"] = false
		}
	}

	switch typ {
	case "vless":
		fields["uuid"] = outString(outbound["uuid"])
		fields["flow"] = outString(outbound["flow"])
		fields["packet_encoding"] = outString(outbound["packet_encoding"])
	case "vmess":
		fields["uuid"] = outString(outbound["uuid"])
		fields["security"] = firstOutString(outbound["security"], "auto")
		fields["alter_id"] = float64(toIntValue(outbound["alter_id"]))
	case "trojan":
		fields["password"] = outString(outbound["password"])
	case "shadowsocks":
		fields["method"] = firstOutString(outbound["method"], "aes-256-gcm")
		fields["password"] = outString(outbound["password"])
		plugin := outString(outbound["plugin"])
		switch plugin {
		case "":
			fields["plugin"] = "none"
		case "obfs-local", "v2ray-plugin", "custom":
			fields["plugin"] = plugin
		default:
			fields["plugin"] = "custom"
			fields["plugin_custom"] = plugin
		}
		fields["plugin_opts"] = outString(outbound["plugin_opts"])
	case "hysteria2":
		fields["password"] = outString(outbound["password"])
		fields["up_mbps"] = float64(toIntValue(outbound["up_mbps"]))
		fields["down_mbps"] = float64(toIntValue(outbound["down_mbps"]))
		obfs, _ := outbound["obfs"].(map[string]any)
		fields["obfs_type"] = firstOutString(obfs["type"], "none")
		fields["obfs_password"] = outString(obfs["password"])
		ports := outStringSlice(outbound["server_ports"])
		display := make([]string, 0, len(ports))
		for _, item := range ports {
			display = append(display, strings.ReplaceAll(item, ":", "-"))
		}
		fields["server_ports"] = strings.Join(display, ",")
		fields["hop_interval"] = outString(outbound["hop_interval"])
	case "tuic":
		fields["uuid"] = outString(outbound["uuid"])
		fields["password"] = outString(outbound["password"])
		fields["congestion_control"] = firstOutString(outbound["congestion_control"], "bbr")
		fields["udp_relay_mode"] = firstOutString(outbound["udp_relay_mode"], "native")
		fields["zero_rtt_handshake"] = toBoolValue(outbound["zero_rtt_handshake"])
	case "naive":
		fields["username"] = outString(outbound["username"])
		fields["password"] = outString(outbound["password"])
		fields["quic"] = toBoolValue(outbound["quic"])
		fields["quic_congestion_control"] = firstOutString(outbound["quic_congestion_control"], "bbr")
		fields["insecure_concurrency"] = float64(toIntValue(outbound["insecure_concurrency"]))
		uot, _ := outbound["udp_over_tcp"].(map[string]any)
		fields["udp_over_tcp"] = uot != nil && toBoolValue(uot["enabled"])
		headers := outStringMap(outbound["extra_headers"])
		if len(headers) > 0 {
			keys := make([]string, 0, len(headers))
			for k := range headers {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			lines := make([]string, 0, len(keys))
			for _, k := range keys {
				lines = append(lines, k+": "+headers[k])
			}
			fields["extra_headers"] = strings.Join(lines, string(rune(10)))
		} else {
			fields["extra_headers"] = ""
		}
	case "anytls":
		fields["password"] = outString(outbound["password"])
	case "socks":
		fields["username"] = outString(outbound["username"])
		fields["password"] = outString(outbound["password"])
	case "http":
		fields["username"] = outString(outbound["username"])
		fields["password"] = outString(outbound["password"])
	}
	return fields
}

func outStringSlice(v any) []string {
	switch items := v.(type) {
	case []string:
		return items
	case []any:
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, outString(item))
		}
		return out
	}
	return nil
}

func outStringMap(v any) map[string]string {
	switch m := v.(type) {
	case map[string]string:
		return m
	case map[string]any:
		out := make(map[string]string, len(m))
		for k, item := range m {
			out[k] = outString(item)
		}
		return out
	}
	return nil
}

func outString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func firstOutString(v any, def string) string {
	s := outString(v)
	if s == "" {
		return def
	}
	return s
}

func toBoolValue(v any) bool {
	b, _ := v.(bool)
	return b
}

func toBoolValueDefault(v any, def bool) bool {
	if v == nil {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}

func toIntValue(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

func toIntValueDefault(v any, def int) int {
	if v == nil {
		return def
	}
	return toIntValue(v)
}

func joinAnyStrings(arr []any) string {
	parts := make([]string, 0, len(arr))
	for _, item := range arr {
		parts = append(parts, outString(item))
	}
	return strings.Join(parts, ",")
}

// ManualFieldsForNode 校验节点属于手动导入并反向提取表单字段。
func ManualFieldsForNode(node Node) (ManualNodeDetail, error) {
	if node.SubID != ManualSubID {
		return ManualNodeDetail{}, errors.New("仅手动导入的节点支持编辑")
	}
	var outbound map[string]any
	if err := json.Unmarshal(node.Outbound, &outbound); err != nil {
		return ManualNodeDetail{}, fmt.Errorf("节点配置损坏: %w", err)
	}
	unsupported := manualUnsupportedOutboundFields(node, outbound)
	return ManualNodeDetail{
		Node: ManualNodeSummary{
			ID: node.ID, SubID: node.SubID, GroupName: node.GroupName, Name: node.Name,
			Type: node.Type, Server: node.Server, Port: node.Port, LatencyMs: node.LatencyMs,
		},
		Fields:            ManualFieldsFromOutbound(node.Type, outbound),
		Editable:          len(unsupported) == 0,
		UnsupportedFields: unsupported,
	}, nil
}

// manualUnsupportedOutboundFields 比较节点原始 outbound 与按表单字段重新构建的
// outbound，返回表单无法保留的字段路径。
func manualUnsupportedOutboundFields(node Node, outbound map[string]any) []string {
	fields := ManualFieldsFromOutbound(node.Type, outbound)
	rebuilt, err := BuildManualOutbound(node.Type, node.Server, node.Port, fields)
	if err != nil {
		return []string{"outbound"}
	}
	return diffJSONFieldPaths(canonicalJSONValue(outbound), canonicalJSONValue(rebuilt))
}

// manualNodeFromInput 构建用于校验与入库的 Node。
func manualNodeFromInput(in ManualNodeInput) (Node, error) {
	typ := strings.ToLower(strings.TrimSpace(in.Type))
	out, err := BuildManualOutbound(typ, in.Server, in.Port, in.Fields)
	if err != nil {
		return Node{}, err
	}
	server := strings.TrimSpace(in.Server)
	port := in.Port
	if port == 0 {
		port = manualDefaultPorts[typ]
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = fmt.Sprintf("%s-%s:%d", strings.ToUpper(typ), server, port)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return Node{}, err
	}
	return Node{
		ID: strings.TrimSpace(in.ID), SubID: ManualSubID, GroupName: ManualSubName,
		Name: name, Type: typ, Server: server, Port: port, Outbound: raw,
	}, nil
}

func manualValidateHostPort(host string, port int) error {
	if host == "" {
		return manualFieldErr("server", "服务器地址不能为空")
	}
	if port < 1 || port > 65535 {
		return manualFieldErr("port", "端口必须在 1-65535 之间")
	}
	if net.ParseIP(host) != nil {
		return nil
	}
	if strings.ContainsAny(host, " \t\r\n/") {
		return manualFieldErr("server", "服务器地址格式不正确")
	}
	return nil
}
