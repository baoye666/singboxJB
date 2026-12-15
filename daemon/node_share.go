package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

const (
	nodeShareFormatURI         = "uri"
	nodeShareFormatSingBoxJSON = "singbox-json"
)

// NodeShareResult 是由节点 outbound 序列化出的分享内容。payload 可能包含节点密钥，
// 调用方只应在本地内存中使用，不得写入日志或持久化缓存。
type NodeShareResult struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Type           string   `json:"type"`
	Format         string   `json:"format"`
	Payload        string   `json:"payload"`
	FallbackFields []string `json:"fallback_fields"`
}

// NodeCloneResult 是克隆节点的返回体。Node 为不含 outbound 的轻量摘要。
type NodeCloneResult struct {
	Node   ManualNodeSummary `json:"node"`
	State  ProfileState      `json:"state"`
	Status StatusSnapshot    `json:"status"`
}

// CloneNode 将任意节点的完整 outbound 深拷贝为新的手动节点。
// 克隆不选中、不改模式、不改 config，也不会启动或重启内核。
func (s *Service) CloneNode(nodeID string) (*NodeCloneResult, error) {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return nil, errors.New("缺少节点 ID")
	}
	source, err := s.profiles.GetNode(nodeID)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(source.Outbound)) == 0 {
		return nil, errors.New("节点配置为空，无法克隆")
	}
	if !json.Valid(source.Outbound) {
		return nil, errors.New("节点配置损坏，无法克隆")
	}

	nodes := s.profiles.Snapshot().Nodes
	clone := source
	clone.ID = ""
	clone.SubID = ManualSubID
	clone.GroupName = ManualSubName
	clone.Name = uniqueCloneNodeName(source, nodes)
	clone.Outbound = append(json.RawMessage(nil), source.Outbound...)
	clone.RawURI = ""
	clone.LatencyMs = 0
	clone.LatencyError = ""

	valid, err := s.ValidateNodes([]Node{clone})
	if err != nil {
		return nil, fmt.Errorf("节点配置校验失败: %w", err)
	}
	if len(valid) != 1 {
		return nil, errors.New("节点配置校验失败")
	}
	saved, state, err := s.profiles.UpsertManualNode(clone)
	if err != nil {
		return nil, err
	}
	detail, err := ManualFieldsForNode(saved)
	if err != nil {
		return nil, err
	}
	s.logs.AppendSystem("info", fmt.Sprintf("node cloned: %s -> %s", source.Name, saved.Name))
	return &NodeCloneResult{
		Node:   detail.Node,
		State:  state,
		Status: s.Status(),
	}, nil
}

func uniqueCloneNodeName(source Node, nodes []Node) string {
	base := strings.TrimSpace(source.Name)
	if base == "" {
		base = fmt.Sprintf("%s-%s:%d", strings.ToUpper(source.Type), source.Server, source.Port)
	}
	used := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		used[n.Name] = true
	}
	name := base + " - 副本"
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s - 副本 %d", base, i)
	}
	return name
}

// ShareNodeByID 序列化指定节点为分享 URI 或单节点 sing-box JSON。
func (s *Service) ShareNodeByID(nodeID string) (NodeShareResult, error) {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return NodeShareResult{}, errors.New("缺少节点 ID")
	}
	node, err := s.profiles.GetNode(nodeID)
	if err != nil {
		return NodeShareResult{}, err
	}
	return BuildNodeShare(node)
}

// BuildNodeShare 优先把 outbound 序列化为标准分享 URI；只要 URI 往返后不能
// 完整还原 outbound（例如包含 multiplex、uTLS 扩展或未知字段），就回退为
// 可被本仓库导回的单节点 sing-box JSON，并返回无法用 URI 表示的字段路径。
func BuildNodeShare(node Node) (NodeShareResult, error) {
	if len(bytes.TrimSpace(node.Outbound)) == 0 {
		return NodeShareResult{}, errors.New("节点配置为空")
	}
	var outbound map[string]any
	if err := json.Unmarshal(node.Outbound, &outbound); err != nil {
		return NodeShareResult{}, fmt.Errorf("节点配置损坏: %w", err)
	}
	result := NodeShareResult{
		ID:             node.ID,
		Name:           node.Name,
		Type:           node.Type,
		FallbackFields: []string{},
	}
	if result.Type == "" {
		result.Type = anyToString(outbound["type"])
	}

	uri, buildErr := buildShareURI(node.Name, outbound)
	var parsed map[string]any
	parsedName := ""
	var parseErr error = errors.New("分享 URI 生成失败")
	if buildErr == nil {
		parsedNode, err := parseSingleShareURI(uri)
		if err != nil {
			parseErr = err
		} else if err := json.Unmarshal(parsedNode.Outbound, &parsed); err != nil {
			parseErr = err
		} else {
			parseErr = nil
			parsedName = parsedNode.Name
		}
	}
	if buildErr == nil && parseErr == nil {
		original := canonicalJSONValue(outbound)
		roundTrip := canonicalJSONValue(parsed)
		if canonicalJSONEqual(original, roundTrip) && parsedName == node.Name {
			result.Format = nodeShareFormatURI
			result.Payload = uri
			return result, nil
		}
		result.FallbackFields = diffJSONFieldPaths(original, roundTrip)
		if parsedName != node.Name {
			result.FallbackFields = append(result.FallbackFields, "name")
			sort.Strings(result.FallbackFields)
		}
	}
	if len(result.FallbackFields) == 0 {
		result.FallbackFields = []string{"outbound"}
	}

	payload := make(map[string]any, len(outbound)+1)
	for k, v := range outbound {
		payload[k] = v
	}
	payload["tag"] = node.Name
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return NodeShareResult{}, fmt.Errorf("生成分享内容失败: %w", err)
	}
	result.Format = nodeShareFormatSingBoxJSON
	result.Payload = string(raw)
	return result, nil
}

func canonicalJSONValue(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var normalized any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return v
	}
	return normalized
}

func canonicalJSONEqual(a, b any) bool {
	ra, errA := json.Marshal(a)
	rb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ra, rb)
}

// diffJSONFieldPaths 返回两个 JSON 值之间不同的字段路径，用于提示哪些字段
// 无法由分享 URI 表达。
func diffJSONFieldPaths(a, b any) []string {
	diffs := map[string]struct{}{}
	var walk func(prefix string, av, bv any)
	walk = func(prefix string, av, bv any) {
		am, aIsMap := av.(map[string]any)
		bm, bIsMap := bv.(map[string]any)
		if aIsMap && bIsMap {
			keys := make(map[string]struct{}, len(am)+len(bm))
			for k := range am {
				keys[k] = struct{}{}
			}
			for k := range bm {
				keys[k] = struct{}{}
			}
			ordered := make([]string, 0, len(keys))
			for k := range keys {
				ordered = append(ordered, k)
			}
			sort.Strings(ordered)
			for _, k := range ordered {
				p := k
				if prefix != "" {
					p = prefix + "." + k
				}
				x, xok := am[k]
				y, yok := bm[k]
				if !xok || !yok {
					diffs[p] = struct{}{}
					continue
				}
				walk(p, x, y)
			}
			return
		}
		if canonicalJSONEqual(av, bv) {
			return
		}
		if prefix == "" {
			prefix = "outbound"
		}
		diffs[prefix] = struct{}{}
	}
	walk("", a, b)
	out := make([]string, 0, len(diffs))
	for k := range diffs {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type uriQueryPair struct {
	key   string
	value string
}

func appendURIPair(pairs *[]uriQueryPair, key, value string) {
	if value != "" {
		*pairs = append(*pairs, uriQueryPair{key: key, value: value})
	}
}

func escapeURIComponent(s string) string {
	var b strings.Builder
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0f])
		}
	}
	return b.String()
}

func buildShareQuery(pairs []uriQueryPair) string {
	if len(pairs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, escapeURIComponent(p.key)+"="+escapeURIComponent(p.value))
	}
	return "?" + strings.Join(parts, "&")
}

func shareFragment(uri, name string) string {
	if name == "" {
		return uri
	}
	return uri + "#" + escapeURIComponent(name)
}

func shareUserInfo(user, password string) string {
	if password != "" {
		return url.UserPassword(user, password).String() + "@"
	}
	if user != "" {
		return url.User(user).String() + "@"
	}
	return ""
}

func shareHostPort(server string, port int) string {
	return net.JoinHostPort(server, strconv.Itoa(port))
}

func shareMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func shareTLSInfo(tls map[string]any) (mode, sni string, insecure bool, alpn []string, fingerprint, pbk, sid string) {
	mode = "none"
	if len(tls) == 0 {
		return
	}
	sni = anyToString(tls["server_name"])
	insecure = anyToBool(tls["insecure"])
	alpn = anyToStringSlice(tls["alpn"])
	if !anyToBool(tls["enabled"]) {
		return
	}
	mode = "tls"
	if utls := shareMap(tls["utls"]); utls != nil && anyToBool(utls["enabled"]) {
		fingerprint = anyToString(utls["fingerprint"])
	}
	if reality := shareMap(tls["reality"]); reality != nil && anyToBool(reality["enabled"]) {
		mode = "reality"
		pbk = anyToString(reality["public_key"])
		sid = anyToString(reality["short_id"])
	}
	return
}

func shareTransportInfo(tr map[string]any) (kind, path, host, service string) {
	if len(tr) == 0 {
		return "tcp", "", "", ""
	}
	kind = strings.ToLower(anyToString(tr["type"]))
	path = anyToString(tr["path"])
	switch kind {
	case "ws":
		if headers := shareMap(tr["headers"]); headers != nil {
			keys := make([]string, 0, len(headers))
			for k := range headers {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if strings.EqualFold(k, "Host") {
					host = strings.Join(anyToStringSlice(headers[k]), ",")
					if host == "" {
						host = anyToString(headers[k])
					}
					break
				}
			}
		}
	case "grpc":
		service = anyToString(tr["service_name"])
	case "http":
		host = strings.Join(anyToStringSlice(tr["host"]), ",")
	case "httpupgrade":
		host = anyToString(tr["host"])
	}
	return
}

func buildShareURI(name string, ob map[string]any) (string, error) {
	typ := strings.ToLower(strings.TrimSpace(anyToString(ob["type"])))
	server := strings.TrimSpace(anyToString(ob["server"]))
	port := anyToInt(ob["server_port"], 0)
	if server == "" || port < 1 || port > 65535 {
		return "", errors.New("节点地址或端口无效")
	}
	hostPort := shareHostPort(server, port)
	alpnJoin := func(v []string) string { return strings.Join(v, ",") }

	switch typ {
	case "vless":
		uuid := anyToString(ob["uuid"])
		mode, sni, insecure, alpn, fp, pbk, sid := shareTLSInfo(shareMap(ob["tls"]))
		trType, trPath, trHost, trService := shareTransportInfo(shareMap(ob["transport"]))
		var q []uriQueryPair
		appendURIPair(&q, "flow", anyToString(ob["flow"]))
		appendURIPair(&q, "packetEncoding", anyToString(ob["packet_encoding"]))
		appendURIPair(&q, "security", mode)
		appendURIPair(&q, "sni", sni)
		if insecure {
			appendURIPair(&q, "allowInsecure", "1")
		}
		appendURIPair(&q, "alpn", alpnJoin(alpn))
		appendURIPair(&q, "fp", fp)
		appendURIPair(&q, "pbk", pbk)
		appendURIPair(&q, "sid", sid)
		appendURIPair(&q, "type", trType)
		appendURIPair(&q, "path", trPath)
		appendURIPair(&q, "host", trHost)
		appendURIPair(&q, "serviceName", trService)
		u := "vless://" + shareUserInfo(uuid, "") + hostPort + buildShareQuery(q)
		return shareFragment(u, name), nil

	case "vmess":
		mode, sni, _, alpn, fp, _, _ := shareTLSInfo(shareMap(ob["tls"]))
		trType, trPath, trHost, trService := shareTransportInfo(shareMap(ob["transport"]))
		netType := trType
		if netType == "" {
			netType = "tcp"
		}
		pathParam := trPath
		if netType == "grpc" {
			pathParam = trService
		}
		tlsValue := ""
		if mode != "none" {
			tlsValue = "tls"
		}
		payload := struct {
			V    string `json:"v"`
			PS   string `json:"ps"`
			Add  string `json:"add"`
			Port string `json:"port"`
			ID   string `json:"id"`
			Aid  string `json:"aid"`
			Scy  string `json:"scy"`
			Net  string `json:"net"`
			Type string `json:"type"`
			Host string `json:"host"`
			Path string `json:"path"`
			TLS  string `json:"tls"`
			SNI  string `json:"sni"`
			ALPN string `json:"alpn"`
			FP   string `json:"fp"`
		}{
			V: "2", PS: name, Add: server, Port: strconv.Itoa(port),
			ID: anyToString(ob["uuid"]), Aid: strconv.Itoa(anyToInt(ob["alter_id"], 0)),
			Scy: anyToString(ob["security"]), Net: netType, Type: "none",
			Host: trHost, Path: pathParam, TLS: tlsValue,
		}
		if tlsValue == "tls" {
			payload.SNI = sni
			payload.ALPN = alpnJoin(alpn)
			payload.FP = fp
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		return "vmess://" + base64.StdEncoding.EncodeToString(raw), nil

	case "trojan":
		password := anyToString(ob["password"])
		mode, sni, insecure, alpn, fp, pbk, sid := shareTLSInfo(shareMap(ob["tls"]))
		trType, trPath, trHost, trService := shareTransportInfo(shareMap(ob["transport"]))
		var q []uriQueryPair
		appendURIPair(&q, "security", mode)
		appendURIPair(&q, "sni", sni)
		if insecure {
			appendURIPair(&q, "allowInsecure", "1")
		}
		appendURIPair(&q, "alpn", alpnJoin(alpn))
		appendURIPair(&q, "fp", fp)
		appendURIPair(&q, "pbk", pbk)
		appendURIPair(&q, "sid", sid)
		appendURIPair(&q, "type", trType)
		appendURIPair(&q, "path", trPath)
		appendURIPair(&q, "host", trHost)
		appendURIPair(&q, "serviceName", trService)
		u := "trojan://" + shareUserInfo(password, "") + hostPort + buildShareQuery(q)
		return shareFragment(u, name), nil

	case "shadowsocks":
		method := anyToString(ob["method"])
		password := anyToString(ob["password"])
		userInfo := base64.RawURLEncoding.EncodeToString([]byte(method + ":" + password))
		var q []uriQueryPair
		if plugin := anyToString(ob["plugin"]); plugin != "" {
			value := plugin
			if opts := anyToString(ob["plugin_opts"]); opts != "" {
				value += ";" + opts
			}
			appendURIPair(&q, "plugin", value)
		}
		u := "ss://" + userInfo + "@" + hostPort + buildShareQuery(q)
		return shareFragment(u, name), nil

	case "hysteria2":
		password := anyToString(ob["password"])
		tls := shareMap(ob["tls"])
		_, sni, insecure, alpn, _, _, _ := shareTLSInfo(tls)
		var q []uriQueryPair
		appendURIPair(&q, "sni", sni)
		if insecure {
			appendURIPair(&q, "insecure", "1")
		}
		appendURIPair(&q, "alpn", alpnJoin(alpn))
		if obfs := shareMap(ob["obfs"]); obfs != nil {
			appendURIPair(&q, "obfs", anyToString(obfs["type"]))
			appendURIPair(&q, "obfs-password", anyToString(obfs["password"]))
		}
		if ports := anyToStringSlice(ob["server_ports"]); len(ports) > 0 {
			normalized := make([]string, 0, len(ports))
			for _, p := range ports {
				normalized = append(normalized, strings.ReplaceAll(strings.TrimSpace(p), ":", "-"))
			}
			appendURIPair(&q, "mport", strings.Join(normalized, ","))
		}
		u := "hysteria2://" + shareUserInfo(password, "") + hostPort + buildShareQuery(q)
		return shareFragment(u, name), nil

	case "tuic":
		uuid := anyToString(ob["uuid"])
		password := anyToString(ob["password"])
		tls := shareMap(ob["tls"])
		_, sni, insecure, alpn, _, _, _ := shareTLSInfo(tls)
		var q []uriQueryPair
		appendURIPair(&q, "congestion_control", anyToString(ob["congestion_control"]))
		appendURIPair(&q, "udp_relay_mode", anyToString(ob["udp_relay_mode"]))
		if anyToBool(ob["zero_rtt_handshake"]) {
			appendURIPair(&q, "zero_rtt_handshake", "1")
		}
		appendURIPair(&q, "sni", sni)
		if insecure {
			appendURIPair(&q, "allow_insecure", "1")
		}
		appendURIPair(&q, "alpn", alpnJoin(alpn))
		u := "tuic://" + shareUserInfo(uuid, password) + hostPort + buildShareQuery(q)
		return shareFragment(u, name), nil

	case "naive":
		username := anyToString(ob["username"])
		password := anyToString(ob["password"])
		_, sni, _, _, _, _, _ := shareTLSInfo(shareMap(ob["tls"]))
		scheme := "naive+https"
		if anyToBool(ob["quic"]) {
			scheme = "naive+quic"
		}
		var q []uriQueryPair
		appendURIPair(&q, "sni", sni)
		u := scheme + "://" + shareUserInfo(username, password) + hostPort + buildShareQuery(q)
		return shareFragment(u, name), nil

	case "anytls":
		password := anyToString(ob["password"])
		_, sni, insecure, alpn, fp, _, _ := shareTLSInfo(shareMap(ob["tls"]))
		var q []uriQueryPair
		appendURIPair(&q, "sni", sni)
		if insecure {
			appendURIPair(&q, "allowInsecure", "1")
		}
		appendURIPair(&q, "alpn", alpnJoin(alpn))
		appendURIPair(&q, "fp", fp)
		u := "anytls://" + shareUserInfo(password, "") + hostPort + buildShareQuery(q)
		return shareFragment(u, name), nil

	case "socks":
		u := "socks5://" + shareUserInfo(anyToString(ob["username"]), anyToString(ob["password"])) + hostPort
		return shareFragment(u, name), nil

	case "http":
		username := anyToString(ob["username"])
		password := anyToString(ob["password"])
		tls := shareMap(ob["tls"])
		mode, sni, insecure, _, _, _, _ := shareTLSInfo(tls)
		scheme := "http"
		var q []uriQueryPair
		if mode != "none" {
			scheme = "https"
			appendURIPair(&q, "sni", sni)
			if insecure {
				appendURIPair(&q, "allowInsecure", "1")
			}
		}
		u := scheme + "://" + shareUserInfo(username, password) + hostPort + buildShareQuery(q)
		return shareFragment(u, name), nil
	}
	return "", fmt.Errorf("不支持的协议类型: %s", typ)
}
