package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sagernet/sing-box/option"
)

const (
	// clashPreferredAddress 是连接监控的首选回环地址；只允许 127.0.0.1，绝不能对外暴露。
	clashPreferredAddress = "127.0.0.1:19091"
	// clashMaxResponseBytes 限制控制端响应体积，避免异常响应拖垮内存受限的守护进程。
	clashMaxResponseBytes = 4 << 20
)

var (
	errConnectionsCoreStopped = errors.New("sing-box 内核未运行")
	errConnectionsUnavailable = errors.New("连接监控不可用，请重启代理后重试")
	errDisconnectFailed       = errors.New("断开连接失败")
	clashConnectionIDPattern  = regexp.MustCompile("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
)

// clashRuntime 保存仅存在于内存中的 Clash API 控制信息。secret 绝不写盘、写日志或返回给 App。
type clashRuntime struct {
	address string
	secret  string
	client  *http.Client
}

func (c *clashRuntime) baseURL() string {
	return "http://" + c.address
}

// allocateClashAddress 优先尝试固定地址，占用时退回内核分配的空闲回环端口。
func allocateClashAddress() (string, error) {
	if ln, err := net.Listen("tcp", clashPreferredAddress); err == nil {
		_ = ln.Close()
		return clashPreferredAddress, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	address := ln.Addr().String()
	_ = ln.Close()
	host, port, splitErr := net.SplitHostPort(address)
	if splitErr != nil || host != "127.0.0.1" || port == "" {
		return "", errors.New("clash api bind address is not loopback")
	}
	return address, nil
}

func newClashRuntime() (*clashRuntime, error) {
	var secretBytes [32]byte
	if _, err := rand.Read(secretBytes[:]); err != nil {
		return nil, err
	}
	address, err := allocateClashAddress()
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 1 * time.Second, KeepAlive: 30 * time.Second}
	return &clashRuntime{
		address: address,
		secret:  hex.EncodeToString(secretBytes[:]),
		client: &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{
				// 明确禁用环境代理，控制请求只能直达本机回环地址。
				Proxy:                 nil,
				DialContext:           dialer.DialContext,
				MaxIdleConns:          2,
				MaxIdleConnsPerHost:   2,
				IdleConnTimeout:       30 * time.Second,
				ResponseHeaderTimeout: 2 * time.Second,
			},
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// applyClashAPIOptions 覆盖用户/自定义配置里的 Clash API，强制只监听回环并启用本次随机密钥。
func applyClashAPIOptions(options *option.Options, rt *clashRuntime) {
	clearClashAPIOptions(options)
	if rt == nil {
		return
	}
	if options.Experimental == nil {
		options.Experimental = &option.ExperimentalOptions{}
	}
	options.Experimental.ClashAPI = &option.ClashAPIOptions{
		ExternalController: rt.address,
		Secret:             rt.secret,
	}
}

// clearClashAPIOptions 移除外部控制 API，且不保留任何 UI、CORS 或外部监听设置。
func clearClashAPIOptions(options *option.Options) {
	if options.Experimental == nil {
		return
	}
	options.Experimental.ClashAPI = nil
	if options.Experimental.CacheFile == nil &&
		options.Experimental.V2RayAPI == nil &&
		options.Experimental.Debug == nil {
		options.Experimental = nil
	}
}

func (c *clashRuntime) do(method, path string, timeout time.Duration) ([]byte, error) {
	if c == nil || c.client == nil {
		return nil, errConnectionsUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL()+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.secret)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, clashMaxResponseBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("clash api %s %s returned HTTP %d", method, path, resp.StatusCode)
	}
	return body, nil
}

func (c *clashRuntime) fetchConnections() (*clashConnectionsResponse, error) {
	body, err := c.do(http.MethodGet, "/connections", 2*time.Second)
	if err != nil {
		return nil, err
	}
	var response clashConnectionsResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func (c *clashRuntime) deleteAllConnections() error {
	_, err := c.do(http.MethodDelete, "/connections", 3*time.Second)
	return err
}

func (c *clashRuntime) deleteConnection(id string) error {
	if !isValidClashConnectionID(id) {
		return errors.New("invalid connection id")
	}
	_, err := c.do(http.MethodDelete, "/connections/"+url.PathEscape(id), 3*time.Second)
	return err
}

func isValidClashConnectionID(id string) bool {
	return clashConnectionIDPattern.MatchString(id)
}

type clashConnectionsResponse struct {
	DownloadTotal int64             `json:"downloadTotal"`
	UploadTotal   int64             `json:"uploadTotal"`
	Connections   []clashConnection `json:"connections"`
}

type clashConnectionMetadata struct {
	Network         string `json:"network"`
	Type            string `json:"type"`
	SourceIP        string `json:"sourceIP"`
	DestinationIP   string `json:"destinationIP"`
	SourcePort      string `json:"sourcePort"`
	DestinationPort string `json:"destinationPort"`
	Host            string `json:"host"`
	DNSMode         string `json:"dnsMode"`
	ProcessPath     string `json:"processPath"`
}

type clashConnection struct {
	ID          string                  `json:"id"`
	Metadata    clashConnectionMetadata `json:"metadata"`
	Upload      int64                   `json:"upload"`
	Download    int64                   `json:"download"`
	Start       string                  `json:"start"`
	Chains      []string                `json:"chains"`
	Rule        string                  `json:"rule"`
	RulePayload string                  `json:"rulePayload"`
}

// ConnectionInfo 是提供给 App 的脱敏连接信息：不包含进程路径、来源地址或任何节点凭据。
type ConnectionInfo struct {
	ID              string   `json:"id"`
	Host            string   `json:"host"`
	DestinationIP   string   `json:"destination_ip"`
	DestinationPort int      `json:"destination_port"`
	Network         string   `json:"network"`
	Rule            string   `json:"rule"`
	RuleAction      string   `json:"rule_action"`
	Outbound        string   `json:"outbound"`
	OutboundTag     string   `json:"outbound_tag"`
	Chain           []string `json:"chain"`
	UploadBytes     int64    `json:"upload_bytes"`
	DownloadBytes   int64    `json:"download_bytes"`
	StartedAt       string   `json:"started_at"`
	DurationMS      int64    `json:"duration_ms"`

	startedAt time.Time
}

// ConnectionsSnapshot 是 GET /api/connections 的返回结构，流量数据复用 /api/traffic 的格式。
type ConnectionsSnapshot struct {
	Running                bool             `json:"running"`
	ActiveNodeID           string           `json:"active_node_id,omitempty"`
	ActiveNodeName         string           `json:"active_node_name,omitempty"`
	ActiveNodeType         string           `json:"active_node_type,omitempty"`
	Traffic                TrafficSnapshot  `json:"traffic"`
	ConnectionsError       string           `json:"connections_error"`
	Connections            []ConnectionInfo `json:"connections"`
	LastNetworkResetAt     string           `json:"last_network_reset_at"`
	LastNetworkResetKind   string           `json:"last_network_reset_kind"`
	LastNetworkResetReason string           `json:"last_network_reset_reason"`
	LastNetworkResetError  string           `json:"last_network_reset_error"`
}

func mapClashChain(tags []string, activeNodeName string) []string {
	chain := make([]string, 0, len(tags))
	for _, tag := range tags {
		switch tag {
		case "proxy":
			if activeNodeName != "" {
				chain = append(chain, activeNodeName)
			} else {
				chain = append(chain, "代理")
			}
		case "direct":
			chain = append(chain, "直连")
		default:
			if tag == "" {
				chain = append(chain, "未知出站")
			} else {
				chain = append(chain, tag)
			}
		}
	}
	return chain
}

func splitClashRule(rule string) (string, string) {
	if rule == "" {
		rule = "final"
	}
	if idx := strings.LastIndex(rule, " => "); idx > 0 {
		return rule, rule[idx+4:]
	}
	return rule, ""
}

// mapClashConnections 将 Clash API 的连接列表映射为前端契约，并按开始时间倒序稳定排序。
func mapClashConnections(response *clashConnectionsResponse, activeNodeName string, now time.Time) []ConnectionInfo {
	result := make([]ConnectionInfo, 0)
	if response == nil {
		return result
	}
	for _, item := range response.Connections {
		host := item.Metadata.Host
		if host == "" {
			host = item.Metadata.DestinationIP
		}
		port := 0
		if item.Metadata.DestinationPort != "" {
			if parsed, err := strconv.Atoi(item.Metadata.DestinationPort); err == nil && parsed >= 0 && parsed <= 65535 {
				port = parsed
			}
		}
		rule, action := splitClashRule(item.Rule)
		rawChains := make([]string, len(item.Chains))
		copy(rawChains, item.Chains)
		chain := mapClashChain(rawChains, activeNodeName)
		outbound := ""
		outboundTag := ""
		if len(chain) > 0 {
			outbound = chain[0]
		}
		if len(rawChains) > 0 {
			outboundTag = rawChains[0]
		}

		var startedAt time.Time
		if parsed, err := time.Parse(time.RFC3339Nano, item.Start); err == nil {
			startedAt = parsed
		}
		durationMS := int64(0)
		if !startedAt.IsZero() && now.After(startedAt) {
			durationMS = now.Sub(startedAt).Milliseconds()
			if durationMS < 0 {
				durationMS = 0
			}
		}
		result = append(result, ConnectionInfo{
			ID:              item.ID,
			Host:            host,
			DestinationIP:   item.Metadata.DestinationIP,
			DestinationPort: port,
			Network:         item.Metadata.Network,
			Rule:            rule,
			RuleAction:      action,
			Outbound:        outbound,
			OutboundTag:     outboundTag,
			Chain:           chain,
			UploadBytes:     item.Upload,
			DownloadBytes:   item.Download,
			StartedAt:       item.Start,
			DurationMS:      durationMS,
			startedAt:       startedAt,
		})
	}
	sort.SliceStable(result, func(i, j int) bool {
		a, b := result[i].startedAt, result[j].startedAt
		if !a.Equal(b) {
			if a.IsZero() {
				return false
			}
			if b.IsZero() {
				return true
			}
			return a.After(b)
		}
		return result[i].ID < result[j].ID
	})
	return result
}

// ConnectionsSnapshot 返回当前内核的活跃连接与实时流量。内核未运行时返回优雅的空状态。
func (s *Service) ConnectionsSnapshot() ConnectionsSnapshot {
	s.mu.Lock()
	running := s.running
	rt := s.clash
	lastResetAt := s.lastNetworkResetAt
	lastResetKind := s.lastNetworkResetKind
	lastResetReason := s.lastNetworkResetReason
	lastResetError := s.lastNetworkResetError
	s.mu.Unlock()

	mode, node := s.profiles.SelectedNode()
	snapshot := ConnectionsSnapshot{
		Running:                running,
		Traffic:                s.traffic.Snapshot(),
		Connections:            make([]ConnectionInfo, 0),
		LastNetworkResetAt:     lastResetAt,
		LastNetworkResetKind:   lastResetKind,
		LastNetworkResetReason: lastResetReason,
		LastNetworkResetError:  lastResetError,
	}
	if (mode == ModeRule || mode == ModeGlobal) && node != nil {
		snapshot.ActiveNodeID = node.ID
		snapshot.ActiveNodeName = node.Name
		snapshot.ActiveNodeType = node.Type
	}
	if !running {
		return snapshot
	}
	if rt == nil {
		snapshot.ConnectionsError = errConnectionsUnavailable.Error()
		return snapshot
	}
	response, err := rt.fetchConnections()
	if err != nil {
		snapshot.ConnectionsError = "读取连接监控数据失败"
		return snapshot
	}
	snapshot.Connections = mapClashConnections(response, snapshot.ActiveNodeName, time.Now())
	return snapshot
}

func (s *Service) currentClashRuntimeForControl() (*clashRuntime, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return nil, errConnectionsCoreStopped
	}
	if s.clash == nil {
		return nil, errConnectionsUnavailable
	}
	return s.clash, nil
}

// DisconnectAllConnections 断开当前全部活跃连接，但不会停止内核或改变代理模式/节点。
func (s *Service) DisconnectAllConnections() error {
	rt, err := s.currentClashRuntimeForControl()
	if err != nil {
		return err
	}
	if err := rt.deleteAllConnections(); err != nil {
		s.logs.AppendSystem("warn", "disconnect all connections failed: "+err.Error())
		return errDisconnectFailed
	}
	return nil
}

// DisconnectConnection 断开指定 id 的单条连接；Clash 对未知 id 也返回成功，保持幂等。
func (s *Service) DisconnectConnection(id string) error {
	if !isValidClashConnectionID(id) {
		return errors.New("无效的连接 id")
	}
	rt, err := s.currentClashRuntimeForControl()
	if err != nil {
		return err
	}
	if err := rt.deleteConnection(id); err != nil {
		s.logs.AppendSystem("warn", "disconnect connection failed: "+err.Error())
		return errDisconnectFailed
	}
	return nil
}
