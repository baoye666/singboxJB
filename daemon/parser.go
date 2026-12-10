package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ParseImportContent 自动识别并解析单条/多条分享链接、Base64 订阅、Clash YAML 或 sing-box JSON。
func ParseImportContent(raw string) ([]Node, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(raw, "\xef\xbb\xbf"))
	if trimmed == "" {
		return nil, errors.New("导入内容为空")
	}

	// 1. 尝试 JSON（sing-box 完整配置 / outbounds 数组 / 单节点对象）
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if nodes, ok := tryParseSingBoxJSON(trimmed); ok && len(nodes) > 0 {
			return nodes, nil
		}
	}

	// 2. 尝试按 Clash/Mihomo YAML 解析 proxies
	if strings.Contains(trimmed, "proxies:") {
		if nodes, err := parseClashYAML(trimmed); err == nil && len(nodes) > 0 {
			return nodes, nil
		}
	}

	// 3. 尝试按多行分享链接解析
	if nodes := parseShareLines(trimmed); len(nodes) > 0 {
		return nodes, nil
	}

	// 4. 尝试 Base64 解码后再识别（常见订阅格式）
	if decoded, err := decodeBase64Flexible(trimmed); err == nil {
		inner := strings.TrimSpace(decoded)
		if strings.HasPrefix(inner, "{") || strings.HasPrefix(inner, "[") {
			if nodes, ok := tryParseSingBoxJSON(inner); ok && len(nodes) > 0 {
				return nodes, nil
			}
		}
		if strings.Contains(inner, "proxies:") {
			if nodes, err := parseClashYAML(inner); err == nil && len(nodes) > 0 {
				return nodes, nil
			}
		}
		if nodes := parseShareLines(inner); len(nodes) > 0 {
			return nodes, nil
		}
	}

	return nil, errors.New("未识别到支持的代理节点（支持 vless/vmess/trojan/ss/hysteria2/tuic/naive/anytls/socks/http 链接、Base64、Clash YAML 与 sing-box JSON）")
}

// ScanInspectResult 描述扫码识别后区分“节点链接”与“订阅链接”的结构化结果。
type ScanInspectResult struct {
	Kind            string `json:"kind"` // "node" | "subscription"
	Ambiguous       bool   `json:"ambiguous"`
	Summary         string `json:"summary"`
	Nodes           []Node `json:"nodes,omitempty"`
	SubscriptionURL string `json:"subscription_url,omitempty"`
	SuggestedName   string `json:"suggested_name,omitempty"`
}

// InspectScanContent 智能区分扫码文本属于节点链接还是订阅链接。
func InspectScanContent(raw string) (*ScanInspectResult, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(raw, "\xef\xbb\xbf"))
	if trimmed == "" {
		return nil, errors.New("二维码内容为空")
	}

	// 1. 显式客户端订阅深链：sub://、clash://、sing-box://
	if res, ok := tryParseExplicitSubscriptionScheme(trimmed); ok {
		return res, nil
	}

	// 2. 单条 http:// / https:// URL：区分 HTTP(S) 代理节点与订阅地址
	singleLine := !strings.ContainsAny(trimmed, "\r\n")
	lower := strings.ToLower(trimmed)
	if singleLine && (strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) {
		if res, ok := classifyHTTPScanURL(trimmed); ok {
			return res, nil
		}
	}

	// 3. 标准单节点 / 多行节点 / Base64 节点列表 / Clash YAML / sing-box JSON
	if nodes, err := ParseImportContent(trimmed); err == nil && len(nodes) > 0 {
		summary := fmt.Sprintf("识别到 %d 个节点", len(nodes))
		if len(nodes) == 1 {
			summary = fmt.Sprintf("识别为节点链接 · [%s] %s", strings.ToUpper(nodes[0].Type), nodes[0].Name)
		}
		return &ScanInspectResult{
			Kind:    "node",
			Summary: summary,
			Nodes:   nodes,
		}, nil
	}

	// 4. 兜底检查 Base64 编码的订阅地址
	if singleLine {
		if decoded, err := decodeBase64Flexible(trimmed); err == nil {
			inner := strings.TrimSpace(decoded)
			innerLower := strings.ToLower(inner)
			if inner != "" && inner != trimmed {
				if res, ok := tryParseExplicitSubscriptionScheme(inner); ok {
					return res, nil
				}
				if strings.HasPrefix(innerLower, "http://") || strings.HasPrefix(innerLower, "https://") {
					if res, ok := classifyHTTPScanURL(inner); ok {
						return res, nil
					}
				}
			}
		}
	}

	return nil, errors.New("未识别到有效的代理节点或订阅链接")
}

func tryParseExplicitSubscriptionScheme(trimmed string) (*ScanInspectResult, bool) {
	lower := strings.ToLower(trimmed)

	// sub://<base64>[?remarks=...][#remarks]
	if strings.HasPrefix(lower, "sub://") {
		rest := trimmed[len("sub://"):]
		var fragName string
		if idx := strings.Index(rest, "#"); idx >= 0 {
			fragName = unescapeFragment(rest[idx+1:])
			rest = rest[:idx]
		}
		var queryName string
		if idx := strings.Index(rest, "?"); idx >= 0 {
			if q, err := url.ParseQuery(rest[idx+1:]); err == nil {
				queryName = firstNonEmpty(q.Get("remarks"), q.Get("name"), q.Get("title"))
			}
			rest = rest[:idx]
		}
		decodedURL, err := decodeBase64Flexible(rest)
		if err != nil {
			return nil, false
		}
		decodedURL = strings.TrimSpace(decodedURL)
		u, err := url.Parse(decodedURL)
		if err != nil || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Hostname() == "" {
			return nil, false
		}
		name := firstNonEmpty(fragName, queryName, u.Hostname())
		return &ScanInspectResult{
			Kind:            "subscription",
			Ambiguous:       false,
			Summary:         fmt.Sprintf("识别为订阅链接 (%s)", name),
			SubscriptionURL: decodedURL,
			SuggestedName:   name,
		}, true
	}

	// clash://install-config?url=... / sing-box://import-remote-profile?url=...
	if strings.HasPrefix(lower, "clash://") || strings.HasPrefix(lower, "sing-box://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return nil, false
		}
		q := u.Query()
		target := strings.TrimSpace(q.Get("url"))
		if target == "" {
			return nil, false
		}
		tu, err := url.Parse(target)
		if err != nil || (!strings.EqualFold(tu.Scheme, "http") && !strings.EqualFold(tu.Scheme, "https")) || tu.Hostname() == "" {
			return nil, false
		}
		name := firstNonEmpty(q.Get("name"), unescapeFragment(u.Fragment), tu.Hostname())
		return &ScanInspectResult{
			Kind:            "subscription",
			Ambiguous:       false,
			Summary:         fmt.Sprintf("识别为订阅链接 (%s)", name),
			SubscriptionURL: target,
			SuggestedName:   name,
		}, true
	}

	return nil, false
}

func classifyHTTPScanURL(rawURL string) (*ScanInspectResult, bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return nil, false
	}
	hasUserInfo := u.User != nil && u.User.Username() != ""
	cleanPath := u.Path == "" || u.Path == "/"

	q := u.Query()
	hasSubQuery := false
	for k := range q {
		kl := strings.ToLower(k)
		if kl == "sni" || kl == "insecure" || kl == "allowinsecure" {
			continue
		}
		hasSubQuery = true
		break
	}
	lowerPath := strings.ToLower(u.Path)
	looksLikeSubPath := !cleanPath && (strings.Contains(lowerPath, "sub") ||
		strings.Contains(lowerPath, "api") ||
		strings.Contains(lowerPath, "link") ||
		strings.Contains(lowerPath, "client") ||
		strings.Contains(lowerPath, "yaml") ||
		strings.Contains(lowerPath, "yml") ||
		strings.Contains(lowerPath, "json") ||
		strings.Contains(lowerPath, "txt"))

	portStr := u.Port()
	nonStdPort := portStr != "" && portStr != "80" && portStr != "443"
	suggestedName := firstNonEmpty(unescapeFragment(u.Fragment), u.Hostname())

	nodeCandidate, nodeErr := parseHTTPURI(rawURL)
	preferNode := nodeErr == nil && !hasSubQuery && !looksLikeSubPath && (hasUserInfo || (nonStdPort && cleanPath))

	if preferNode {
		return &ScanInspectResult{
			Kind:            "node",
			Ambiguous:       true,
			Summary:         fmt.Sprintf("识别为 %s 代理节点 · %s", strings.ToUpper(u.Scheme), nodeCandidate.Name),
			Nodes:           []Node{nodeCandidate},
			SubscriptionURL: rawURL,
			SuggestedName:   suggestedName,
		}, true
	}

	ambiguous := nodeErr == nil && cleanPath && !hasSubQuery
	res := &ScanInspectResult{
		Kind:            "subscription",
		Ambiguous:       ambiguous,
		Summary:         fmt.Sprintf("识别为订阅链接 (%s)", suggestedName),
		SubscriptionURL: rawURL,
		SuggestedName:   suggestedName,
	}
	if ambiguous {
		res.Nodes = []Node{nodeCandidate}
	}
	return res, true
}

func parseShareLines(text string) []Node {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	var nodes []Node
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if n, err := parseSingleShareURI(line); err == nil {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func parseSingleShareURI(uri string) (Node, error) {
	lower := strings.ToLower(uri)
	switch {
	case strings.HasPrefix(lower, "vless://"):
		return parseVLESSURI(uri)
	case strings.HasPrefix(lower, "vmess://"):
		return parseVMessURI(uri)
	case strings.HasPrefix(lower, "trojan://"):
		return parseTrojanURI(uri)
	case strings.HasPrefix(lower, "ss://"):
		return parseShadowsocksURI(uri)
	case strings.HasPrefix(lower, "hysteria2://"), strings.HasPrefix(lower, "hy2://"):
		return parseHysteria2URI(uri)
	case strings.HasPrefix(lower, "tuic://"):
		return parseTUICURI(uri)
	case strings.HasPrefix(lower, "naive+https://"), strings.HasPrefix(lower, "naive+quic://"), strings.HasPrefix(lower, "naive://"):
		return parseNaiveURI(uri)
	case strings.HasPrefix(lower, "anytls://"):
		return parseAnyTLSURI(uri)
	case strings.HasPrefix(lower, "socks://"), strings.HasPrefix(lower, "socks5://"):
		return parseSocksURI(uri)
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		return parseHTTPURI(uri)
	default:
		return Node{}, errors.New("unsupported scheme")
	}
}

func makeNode(name, typ, server string, port int, rawURI string, outbound map[string]any) (Node, error) {
	if server == "" || port <= 0 || port > 65535 {
		return Node{}, fmt.Errorf("invalid server or port: %s:%d", server, port)
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("%s-%s:%d", strings.ToUpper(typ), server, port)
	}
	outbound["type"] = typ
	outbound["server"] = server
	outbound["server_port"] = port
	rawJSON, err := json.Marshal(outbound)
	if err != nil {
		return Node{}, err
	}
	return Node{
		Name:     strings.TrimSpace(name),
		Type:     typ,
		Server:   server,
		Port:     port,
		RawURI:   rawURI,
		Outbound: rawJSON,
	}, nil
}

func parseVLESSURI(rawURI string) (Node, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return Node{}, err
	}
	port := parsePortOrDefault(u.Port(), 443)
	uuid := u.User.Username()
	if uuid == "" {
		return Node{}, errors.New("missing vless uuid")
	}
	q := u.Query()
	out := map[string]any{
		"uuid": uuid,
	}
	if flow := q.Get("flow"); flow != "" {
		out["flow"] = flow
	}
	if pe := q.Get("packetEncoding"); pe != "" {
		out["packet_encoding"] = pe
	}

	sec := strings.ToLower(q.Get("security"))
	if sec == "tls" || sec == "reality" {
		tlsCfg := buildOutboundTLS(
			true,
			firstNonEmpty(q.Get("sni"), u.Hostname()),
			isTruthy(q.Get("allowInsecure")) || isTruthy(q.Get("insecure")),
			splitCSV(q.Get("alpn")),
			q.Get("fp"),
			q.Get("pbk"),
			q.Get("sid"),
		)
		out["tls"] = tlsCfg
	}

	netType := strings.ToLower(firstNonEmpty(q.Get("type"), "tcp"))
	if tr := buildV2RayTransport(netType, q.Get("path"), q.Get("host"), q.Get("serviceName")); tr != nil {
		out["transport"] = tr
	}

	name := unescapeFragment(u.Fragment)
	return makeNode(name, "vless", u.Hostname(), port, rawURI, out)
}

func parseVMessURI(rawURI string) (Node, error) {
	payload := strings.TrimPrefix(rawURI, "vmess://")
	payload = strings.TrimPrefix(payload, "VMESS://")
	// 常见 v2rayN Base64 JSON 格式
	if decoded, err := decodeBase64Flexible(payload); err == nil && strings.HasPrefix(strings.TrimSpace(decoded), "{") {
		var v struct {
			PS   string `json:"ps"`
			Add  string `json:"add"`
			Port any    `json:"port"`
			ID   string `json:"id"`
			Aid  any    `json:"aid"`
			Scy  string `json:"scy"`
			Net  string `json:"net"`
			Type string `json:"type"`
			Host string `json:"host"`
			Path string `json:"path"`
			TLS  string `json:"tls"`
			SNI  string `json:"sni"`
			ALPN string `json:"alpn"`
			FP   string `json:"fp"`
		}
		if err := json.Unmarshal([]byte(decoded), &v); err != nil {
			return Node{}, err
		}
		port := anyToInt(v.Port, 443)
		out := map[string]any{
			"uuid":     v.ID,
			"security": firstNonEmpty(v.Scy, "auto"),
			"alter_id": anyToInt(v.Aid, 0),
		}
		if strings.EqualFold(v.TLS, "tls") {
			out["tls"] = buildOutboundTLS(
				true,
				firstNonEmpty(v.SNI, v.Host, v.Add),
				false,
				splitCSV(v.ALPN),
				v.FP,
				"",
				"",
			)
		}
		if tr := buildV2RayTransport(strings.ToLower(v.Net), v.Path, v.Host, v.Path); tr != nil {
			out["transport"] = tr
		}
		return makeNode(v.PS, "vmess", v.Add, port, rawURI, out)
	}

	// 兼容标准 URI 格式 vmess://uuid@host:port?...#name
	u, err := url.Parse(rawURI)
	if err != nil {
		return Node{}, err
	}
	q := u.Query()
	port := parsePortOrDefault(u.Port(), 443)
	out := map[string]any{
		"uuid":     u.User.Username(),
		"security": firstNonEmpty(q.Get("encryption"), q.Get("security"), "auto"),
	}
	if strings.EqualFold(q.Get("security"), "tls") || isTruthy(q.Get("tls")) {
		out["tls"] = buildOutboundTLS(
			true,
			firstNonEmpty(q.Get("sni"), u.Hostname()),
			isTruthy(q.Get("allowInsecure")) || isTruthy(q.Get("insecure")),
			splitCSV(q.Get("alpn")),
			q.Get("fp"),
			"",
			"",
		)
	}
	if tr := buildV2RayTransport(strings.ToLower(q.Get("type")), q.Get("path"), q.Get("host"), q.Get("serviceName")); tr != nil {
		out["transport"] = tr
	}
	return makeNode(unescapeFragment(u.Fragment), "vmess", u.Hostname(), port, rawURI, out)
}

func parseTrojanURI(rawURI string) (Node, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return Node{}, err
	}
	port := parsePortOrDefault(u.Port(), 443)
	password := u.User.Username()
	if password == "" {
		return Node{}, errors.New("missing trojan password")
	}
	q := u.Query()
	out := map[string]any{
		"password": password,
	}
	sec := strings.ToLower(q.Get("security"))
	if sec != "none" {
		out["tls"] = buildOutboundTLS(
			true,
			firstNonEmpty(q.Get("sni"), q.Get("peer"), u.Hostname()),
			isTruthy(q.Get("allowInsecure")) || isTruthy(q.Get("insecure")),
			splitCSV(q.Get("alpn")),
			q.Get("fp"),
			q.Get("pbk"),
			q.Get("sid"),
		)
	}
	if tr := buildV2RayTransport(strings.ToLower(q.Get("type")), q.Get("path"), q.Get("host"), q.Get("serviceName")); tr != nil {
		out["transport"] = tr
	}
	return makeNode(unescapeFragment(u.Fragment), "trojan", u.Hostname(), port, rawURI, out)
}

func parseShadowsocksURI(rawURI string) (Node, error) {
	body := strings.TrimPrefix(rawURI, "ss://")
	body = strings.TrimPrefix(body, "SS://")
	name := ""
	if idx := strings.Index(body, "#"); idx >= 0 {
		name = unescapeFragment(body[idx+1:])
		body = body[:idx]
	}

	var rawQuery string
	if idx := strings.Index(body, "?"); idx >= 0 {
		rawQuery = body[idx+1:]
		body = body[:idx]
	}

	// Legacy ss://base64(method:password@host:port)
	if !strings.Contains(body, "@") {
		decoded, err := decodeBase64Flexible(body)
		if err != nil {
			return Node{}, err
		}
		body = decoded
	}

	atIdx := strings.LastIndex(body, "@")
	if atIdx < 0 {
		return Node{}, errors.New("invalid ss uri")
	}
	userPart := body[:atIdx]
	hostPortPart := body[atIdx+1:]

	if !strings.Contains(userPart, ":") {
		decodedUser, err := decodeBase64Flexible(userPart)
		if err != nil {
			return Node{}, err
		}
		userPart = decodedUser
	}
	colonIdx := strings.Index(userPart, ":")
	if colonIdx < 0 {
		return Node{}, errors.New("invalid ss userinfo")
	}
	method := userPart[:colonIdx]
	password := userPart[colonIdx+1:]

	parsedHost, err := url.Parse("ss://" + hostPortPart)
	if err != nil {
		return Node{}, err
	}
	port := parsePortOrDefault(parsedHost.Port(), 8388)
	out := map[string]any{
		"method":   method,
		"password": password,
	}
	if rawQuery != "" {
		q, _ := url.ParseQuery(rawQuery)
		if plugin := q.Get("plugin"); plugin != "" {
			parts := strings.SplitN(plugin, ";", 2)
			out["plugin"] = parts[0]
			if len(parts) == 2 && parts[1] != "" {
				out["plugin_opts"] = parts[1]
			}
		}
	}
	return makeNode(name, "shadowsocks", parsedHost.Hostname(), port, rawURI, out)
}

func parseHysteria2URI(rawURI string) (Node, error) {
	normalized := rawURI
	if strings.HasPrefix(strings.ToLower(normalized), "hy2://") {
		normalized = "hysteria2://" + normalized[len("hy2://"):]
	}
	u, err := url.Parse(normalized)
	if err != nil {
		return Node{}, err
	}
	port := parsePortOrDefault(u.Port(), 443)
	password := u.User.Username()
	if p, ok := u.User.Password(); ok && p != "" {
		password = password + ":" + p
	}
	q := u.Query()
	out := map[string]any{
		"password": password,
		"tls": buildOutboundTLS(
			true,
			firstNonEmpty(q.Get("sni"), u.Hostname()),
			isTruthy(q.Get("insecure")) || isTruthy(q.Get("allowInsecure")),
			splitCSV(q.Get("alpn")),
			"",
			"",
			"",
		),
	}
	if obfsType := q.Get("obfs"); obfsType != "" && obfsType != "none" {
		obfsObj := map[string]any{"type": obfsType}
		if opw := q.Get("obfs-password"); opw != "" {
			obfsObj["password"] = opw
		}
		out["obfs"] = obfsObj
	}
	if mport := q.Get("mport"); mport != "" {
		ports := strings.Split(mport, ",")
		var serverPorts []string
		for _, p := range ports {
			p = strings.TrimSpace(p)
			if p != "" {
				serverPorts = append(serverPorts, strings.ReplaceAll(p, "-", ":"))
			}
		}
		if len(serverPorts) > 0 {
			out["server_ports"] = serverPorts
		}
	}
	return makeNode(unescapeFragment(u.Fragment), "hysteria2", u.Hostname(), port, rawURI, out)
}

func parseTUICURI(rawURI string) (Node, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return Node{}, err
	}
	port := parsePortOrDefault(u.Port(), 443)
	uuid := u.User.Username()
	password, _ := u.User.Password()
	q := u.Query()
	out := map[string]any{
		"uuid":               uuid,
		"password":           password,
		"congestion_control": firstNonEmpty(q.Get("congestion_control"), "bbr"),
		"udp_relay_mode":     firstNonEmpty(q.Get("udp_relay_mode"), "native"),
		"tls": buildOutboundTLS(
			true,
			firstNonEmpty(q.Get("sni"), u.Hostname()),
			isTruthy(q.Get("allow_insecure")) || isTruthy(q.Get("insecure")),
			splitCSV(q.Get("alpn")),
			"",
			"",
			"",
		),
	}
	if isTruthy(q.Get("zero_rtt_handshake")) || isTruthy(q.Get("0rtt")) {
		out["zero_rtt_handshake"] = true
	}
	return makeNode(unescapeFragment(u.Fragment), "tuic", u.Hostname(), port, rawURI, out)
}

func parseNaiveURI(rawURI string) (Node, error) {
	lower := strings.ToLower(rawURI)
	isQUIC := strings.HasPrefix(lower, "naive+quic://")
	trimmed := rawURI
	switch {
	case strings.HasPrefix(lower, "naive+https://"):
		trimmed = "https://" + rawURI[len("naive+https://"):]
	case strings.HasPrefix(lower, "naive+quic://"):
		trimmed = "https://" + rawURI[len("naive+quic://"):]
	case strings.HasPrefix(lower, "naive://"):
		trimmed = "https://" + rawURI[len("naive://"):]
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return Node{}, err
	}
	port := parsePortOrDefault(u.Port(), 443)
	q := u.Query()
	user := u.User.Username()
	pass, _ := u.User.Password()

	// sing-box naive 出站要求开启 tls 且不支持 insecure/alpn/utls
	out := map[string]any{
		"tls": map[string]any{
			"enabled":     true,
			"server_name": firstNonEmpty(q.Get("sni"), q.Get("peer"), u.Hostname()),
		},
	}
	if user != "" {
		out["username"] = user
	}
	if pass != "" {
		out["password"] = pass
	}
	if isQUIC || isTruthy(q.Get("quic")) {
		out["quic"] = true
	}
	if cc := firstNonEmpty(q.Get("quic_congestion_control"), q.Get("congestion_control")); cc != "" {
		out["quic_congestion_control"] = cc
	}
	if ic, err := strconv.Atoi(firstNonEmpty(q.Get("insecure_concurrency"), q.Get("insecure-concurrency"))); err == nil && ic > 0 {
		out["insecure_concurrency"] = ic
	}
	if isTruthy(q.Get("uot")) {
		out["udp_over_tcp"] = map[string]any{"enabled": true}
	}
	if eh := firstNonEmpty(q.Get("extra-headers"), q.Get("extra_headers")); eh != "" {
		if headers := parseExtraHeaders(eh); len(headers) > 0 {
			out["extra_headers"] = headers
		}
	}
	return makeNode(unescapeFragment(u.Fragment), "naive", u.Hostname(), port, rawURI, out)
}

func parseAnyTLSURI(rawURI string) (Node, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return Node{}, err
	}
	port := parsePortOrDefault(u.Port(), 443)
	q := u.Query()
	out := map[string]any{
		"password": u.User.Username(),
		"tls": buildOutboundTLS(
			true,
			firstNonEmpty(q.Get("sni"), u.Hostname()),
			isTruthy(q.Get("insecure")) || isTruthy(q.Get("allowInsecure")),
			splitCSV(q.Get("alpn")),
			q.Get("fp"),
			"",
			"",
		),
	}
	return makeNode(unescapeFragment(u.Fragment), "anytls", u.Hostname(), port, rawURI, out)
}

func parseSocksURI(rawURI string) (Node, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return Node{}, err
	}
	port := parsePortOrDefault(u.Port(), 1080)
	user := u.User.Username()
	pass, hasPass := u.User.Password()
	if user != "" && !hasPass {
		if dec, err := decodeBase64Flexible(user); err == nil && strings.Contains(dec, ":") {
			parts := strings.SplitN(dec, ":", 2)
			user, pass = parts[0], parts[1]
		}
	}
	out := map[string]any{
		"version": "5",
	}
	if user != "" {
		out["username"] = user
	}
	if pass != "" {
		out["password"] = pass
	}
	return makeNode(unescapeFragment(u.Fragment), "socks", u.Hostname(), port, rawURI, out)
}

func parseHTTPURI(rawURI string) (Node, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return Node{}, err
	}
	isHTTPS := strings.EqualFold(u.Scheme, "https")
	defaultPort := 80
	if isHTTPS {
		defaultPort = 443
	}
	port := parsePortOrDefault(u.Port(), defaultPort)
	out := map[string]any{}
	if user := u.User.Username(); user != "" {
		out["username"] = user
	}
	if pass, ok := u.User.Password(); ok && pass != "" {
		out["password"] = pass
	}
	if isHTTPS {
		q := u.Query()
		out["tls"] = buildOutboundTLS(
			true,
			firstNonEmpty(q.Get("sni"), u.Hostname()),
			isTruthy(q.Get("insecure")) || isTruthy(q.Get("allowInsecure")),
			nil,
			"",
			"",
			"",
		)
	}
	return makeNode(unescapeFragment(u.Fragment), "http", u.Hostname(), port, rawURI, out)
}

func tryParseSingBoxJSON(raw string) ([]Node, bool) {
	var cfg struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err == nil && len(cfg.Outbounds) > 0 {
		var nodes []Node
		for _, ob := range cfg.Outbounds {
			if n, ok := outboundMapToNode(ob); ok {
				nodes = append(nodes, n)
			}
		}
		if len(nodes) > 0 {
			return nodes, true
		}
	}

	var single map[string]any
	if err := json.Unmarshal([]byte(raw), &single); err == nil {
		if n, ok := outboundMapToNode(single); ok {
			return []Node{n}, true
		}
	}

	var arr []map[string]any
	if err := json.Unmarshal([]byte(raw), &arr); err == nil {
		var nodes []Node
		for _, ob := range arr {
			if n, ok := outboundMapToNode(ob); ok {
				nodes = append(nodes, n)
			}
		}
		if len(nodes) > 0 {
			return nodes, true
		}
	}
	return nil, false
}

func outboundMapToNode(ob map[string]any) (Node, bool) {
	typ, _ := ob["type"].(string)
	switch typ {
	case "vless", "vmess", "trojan", "shadowsocks", "hysteria2", "tuic", "naive", "anytls", "socks", "http":
	default:
		return Node{}, false
	}
	server, _ := ob["server"].(string)
	port := anyToInt(ob["server_port"], 0)
	if server == "" || port <= 0 {
		return Node{}, false
	}
	tag, _ := ob["tag"].(string)
	cp := make(map[string]any, len(ob))
	for k, v := range ob {
		if k == "tag" {
			continue
		}
		cp[k] = v
	}
	n, err := makeNode(tag, typ, server, port, "", cp)
	if err != nil {
		return Node{}, false
	}
	return n, true
}

func parseClashYAML(raw string) ([]Node, error) {
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, err
	}
	var nodes []Node
	for _, p := range doc.Proxies {
		n, err := clashProxyToNode(p)
		if err == nil {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		return nil, errors.New("no valid proxies in clash yaml")
	}
	return nodes, nil
}

func clashProxyToNode(p map[string]any) (Node, error) {
	typ := strings.ToLower(anyToString(p["type"]))
	name := anyToString(p["name"])
	server := anyToString(p["server"])
	port := anyToInt(p["port"], 0)
	if server == "" || port <= 0 {
		return Node{}, errors.New("invalid clash proxy server/port")
	}

	out := map[string]any{}
	switch typ {
	case "ss":
		typ = "shadowsocks"
		out["method"] = anyToString(p["cipher"])
		out["password"] = anyToString(p["password"])
		if plugin := anyToString(p["plugin"]); plugin != "" {
			out["plugin"] = plugin
		}
	case "vmess":
		out["uuid"] = anyToString(p["uuid"])
		out["alter_id"] = anyToInt(p["alterId"], 0)
		out["security"] = firstNonEmpty(anyToString(p["cipher"]), "auto")
		if anyToBool(p["tls"]) {
			out["tls"] = buildOutboundTLS(
				true,
				firstNonEmpty(anyToString(p["servername"]), server),
				anyToBool(p["skip-cert-verify"]),
				anyToStringSlice(p["alpn"]),
				anyToString(p["client-fingerprint"]),
				"",
				"",
			)
		}
		if tr := buildClashTransport(p); tr != nil {
			out["transport"] = tr
		}
	case "vless":
		out["uuid"] = anyToString(p["uuid"])
		if flow := anyToString(p["flow"]); flow != "" {
			out["flow"] = flow
		}
		if anyToBool(p["tls"]) || p["reality-opts"] != nil {
			pbk, sid := extractRealityOpts(p["reality-opts"])
			out["tls"] = buildOutboundTLS(
				true,
				firstNonEmpty(anyToString(p["servername"]), server),
				anyToBool(p["skip-cert-verify"]),
				anyToStringSlice(p["alpn"]),
				anyToString(p["client-fingerprint"]),
				pbk,
				sid,
			)
		}
		if tr := buildClashTransport(p); tr != nil {
			out["transport"] = tr
		}
	case "trojan":
		out["password"] = anyToString(p["password"])
		out["tls"] = buildOutboundTLS(
			true,
			firstNonEmpty(anyToString(p["sni"]), anyToString(p["servername"]), server),
			anyToBool(p["skip-cert-verify"]),
			anyToStringSlice(p["alpn"]),
			anyToString(p["client-fingerprint"]),
			"",
			"",
		)
		if tr := buildClashTransport(p); tr != nil {
			out["transport"] = tr
		}
	case "hysteria2":
		out["password"] = anyToString(p["password"])
		out["tls"] = buildOutboundTLS(
			true,
			firstNonEmpty(anyToString(p["sni"]), server),
			anyToBool(p["skip-cert-verify"]),
			anyToStringSlice(p["alpn"]),
			"",
			"",
			"",
		)
		if obfs := anyToString(p["obfs"]); obfs != "" && obfs != "none" {
			obfsObj := map[string]any{"type": obfs}
			if opw := anyToString(p["obfs-password"]); opw != "" {
				obfsObj["password"] = opw
			}
			out["obfs"] = obfsObj
		}
		if ports := anyToString(p["ports"]); ports != "" {
			out["server_ports"] = []string{strings.ReplaceAll(ports, "-", ":")}
		}
	case "tuic":
		out["uuid"] = anyToString(p["uuid"])
		out["password"] = anyToString(p["password"])
		out["congestion_control"] = firstNonEmpty(anyToString(p["congestion-controller"]), "bbr")
		out["udp_relay_mode"] = firstNonEmpty(anyToString(p["udp-relay-mode"]), "native")
		out["tls"] = buildOutboundTLS(
			true,
			firstNonEmpty(anyToString(p["sni"]), server),
			anyToBool(p["skip-cert-verify"]),
			anyToStringSlice(p["alpn"]),
			"",
			"",
			"",
		)
	case "naive":
		out["username"] = anyToString(p["username"])
		out["password"] = anyToString(p["password"])
		if anyToBool(p["quic"]) {
			out["quic"] = true
		}
		if cc := anyToString(p["quic-congestion-control"]); cc != "" {
			out["quic_congestion_control"] = cc
		}
		out["tls"] = map[string]any{
			"enabled":     true,
			"server_name": firstNonEmpty(anyToString(p["sni"]), anyToString(p["servername"]), server),
		}
	case "anytls":
		out["password"] = anyToString(p["password"])
		out["tls"] = buildOutboundTLS(
			true,
			firstNonEmpty(anyToString(p["sni"]), server),
			anyToBool(p["skip-cert-verify"]),
			anyToStringSlice(p["alpn"]),
			anyToString(p["client-fingerprint"]),
			"",
			"",
		)
	case "socks5":
		typ = "socks"
		out["version"] = "5"
		if u := anyToString(p["username"]); u != "" {
			out["username"] = u
		}
		if pw := anyToString(p["password"]); pw != "" {
			out["password"] = pw
		}
	case "http":
		if u := anyToString(p["username"]); u != "" {
			out["username"] = u
		}
		if pw := anyToString(p["password"]); pw != "" {
			out["password"] = pw
		}
		if anyToBool(p["tls"]) {
			out["tls"] = buildOutboundTLS(
				true,
				firstNonEmpty(anyToString(p["sni"]), server),
				anyToBool(p["skip-cert-verify"]),
				nil,
				"",
				"",
				"",
			)
		}
	default:
		return Node{}, fmt.Errorf("unsupported clash type: %s", typ)
	}
	return makeNode(name, typ, server, port, "", out)
}

func buildOutboundTLS(enabled bool, serverName string, insecure bool, alpn []string, fp, pbk, sid string) map[string]any {
	tlsCfg := map[string]any{
		"enabled": enabled,
	}
	if serverName != "" {
		tlsCfg["server_name"] = serverName
	}
	if insecure {
		tlsCfg["insecure"] = true
	}
	if len(alpn) > 0 {
		tlsCfg["alpn"] = alpn
	}
	if fp != "" {
		tlsCfg["utls"] = map[string]any{
			"enabled":     true,
			"fingerprint": fp,
		}
	}
	if pbk != "" {
		reality := map[string]any{
			"enabled":    true,
			"public_key": pbk,
		}
		if sid != "" {
			reality["short_id"] = sid
		}
		tlsCfg["reality"] = reality
	}
	return tlsCfg
}

func buildV2RayTransport(netType, path, host, serviceName string) map[string]any {
	switch netType {
	case "ws":
		tr := map[string]any{"type": "ws"}
		if path != "" {
			tr["path"] = path
		}
		if host != "" {
			tr["headers"] = map[string]any{"Host": host}
		}
		return tr
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if serviceName != "" {
			tr["service_name"] = serviceName
		} else if path != "" {
			tr["service_name"] = strings.TrimPrefix(path, "/")
		}
		return tr
	case "http", "h2":
		tr := map[string]any{"type": "http"}
		if path != "" {
			tr["path"] = path
		}
		if host != "" {
			tr["host"] = splitCSV(host)
		}
		return tr
	case "httpupgrade":
		tr := map[string]any{"type": "httpupgrade"}
		if path != "" {
			tr["path"] = path
		}
		if host != "" {
			tr["host"] = host
		}
		return tr
	default:
		return nil
	}
}

func buildClashTransport(p map[string]any) map[string]any {
	netType := strings.ToLower(anyToString(p["network"]))
	switch netType {
	case "ws":
		opts, _ := p["ws-opts"].(map[string]any)
		path := anyToString(opts["path"])
		var host string
		if hdrs, ok := opts["headers"].(map[string]any); ok {
			host = anyToString(hdrs["Host"])
		}
		return buildV2RayTransport("ws", path, host, "")
	case "grpc":
		opts, _ := p["grpc-opts"].(map[string]any)
		return buildV2RayTransport("grpc", "", "", anyToString(opts["grpc-service-name"]))
	case "h2", "http":
		opts, _ := p["h2-opts"].(map[string]any)
		hosts := anyToStringSlice(opts["host"])
		return buildV2RayTransport("http", anyToString(opts["path"]), strings.Join(hosts, ","), "")
	default:
		return nil
	}
}

func extractRealityOpts(raw any) (string, string) {
	m, ok := raw.(map[string]any)
	if !ok {
		return "", ""
	}
	return anyToString(m["public-key"]), anyToString(m["short-id"])
}

func decodeBase64Flexible(s string) (string, error) {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", ""))
	if clean == "" {
		return "", errors.New("empty")
	}
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		if b, err := enc.DecodeString(clean); err == nil {
			return string(b), nil
		}
	}
	return "", errors.New("base64 decode failed")
}

func parseExtraHeaders(raw string) map[string]any {
	headers := map[string]any{}
	for _, line := range strings.Split(raw, "\n") {
		for _, pair := range strings.Split(line, ";") {
			pair = strings.TrimSpace(pair)
			if pair == "" {
				continue
			}
			kv := strings.SplitN(pair, ":", 2)
			if len(kv) != 2 {
				continue
			}
			k := strings.TrimSpace(kv[0])
			v := strings.TrimSpace(kv[1])
			if k != "" && v != "" {
				headers[k] = v
			}
		}
	}
	return headers
}

func parsePortOrDefault(raw string, def int) int {
	if p, err := strconv.Atoi(raw); err == nil && p > 0 && p <= 65535 {
		return p
	}
	return def
}

func unescapeFragment(s string) string {
	if s == "" {
		return ""
	}
	if decoded, err := url.QueryUnescape(s); err == nil {
		return decoded
	}
	return s
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func anyToString(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatInt(int64(t), 10)
	case bool:
		return strconv.FormatBool(t)
	default:
		return fmt.Sprint(t)
	}
}

func anyToInt(v any, def int) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		if p, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return p
		}
	}
	return def
}

func anyToBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return isTruthy(t)
	case int:
		return t != 0
	}
	return false
}

func anyToStringSlice(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		var out []string
		for _, item := range t {
			if s := anyToString(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		return splitCSV(t)
	}
	return nil
}
