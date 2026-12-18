package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	settingsFileName = "settings.json"
	settingsVersion  = 1

	settingsIPv6ModeIPv4Only    = "ipv4_only"
	settingsIPv6ModeDisableIPv6 = "disable_ipv6"
	settingsIPv6ModePreferIPv4  = "prefer_ipv4"
	settingsIPv6ModePreferIPv6  = "prefer_ipv6"
)

// Settings 是持久化在 dataDir/settings.json 的用户可调参数，与节点/订阅库和 config.json 分离。
type Settings struct {
	Version                          int    `json:"version"`
	MTU                              int    `json:"mtu"`
	LogLevel                         string `json:"log_level"`
	BypassLAN                        bool   `json:"bypass_lan"`
	SniffEnabled                     bool   `json:"sniff_enabled"`
	IPv6Mode                         string `json:"ipv6_mode"`
	LocalDNS                         string `json:"local_dns"`
	RemoteDNS                        string `json:"remote_dns"`
	FakeIPEnabled                    bool   `json:"fake_ip_enabled"`
	NetworkSelfHeal                  bool   `json:"network_self_heal"`
	PingConcurrency                  int    `json:"ping_concurrency"`
	MixedEnabled                     bool   `json:"mixed_enabled"`
	MixedPort                        int    `json:"mixed_port"`
	MixedAllowLAN                    bool   `json:"mixed_allow_lan"`
	SubscriptionAutoRefresh          bool   `json:"subscription_auto_refresh"`
	SubscriptionRefreshIntervalHours int    `json:"subscription_refresh_interval_hours"`
}

// SettingsView 是 /api/settings 的返回体。
type SettingsView struct {
	Settings        Settings `json:"settings"`
	RestartRequired bool     `json:"restart_required"`
}

type settingsValidationError struct {
	Field   string
	Message string
}

func (e *settingsValidationError) Error() string { return e.Message }

// DefaultSettings 返回全新安装与“恢复默认设置”使用的默认值。
func DefaultSettings() Settings {
	return Settings{
		Version:                          settingsVersion,
		MTU:                              1500,
		LogLevel:                         "info",
		BypassLAN:                        true,
		SniffEnabled:                     true,
		IPv6Mode:                         settingsIPv6ModeIPv4Only,
		LocalDNS:                         "udp://223.5.5.5:53",
		RemoteDNS:                        "tcp://8.8.8.8:53",
		FakeIPEnabled:                    false,
		NetworkSelfHeal:                  true,
		PingConcurrency:                  6,
		MixedEnabled:                     false,
		MixedPort:                        10808,
		MixedAllowLAN:                    false,
		SubscriptionAutoRefresh:          true,
		SubscriptionRefreshIntervalHours: 6,
	}
}

// LegacyUpgradeSettings 仅用于从旧版本升级（profiles.json 已存在但尚无 settings.json）。
func LegacyUpgradeSettings() Settings {
	s := DefaultSettings()
	s.MixedEnabled = true
	s.MixedPort = 7890
	return s
}

func validateSettings(s *Settings) error {
	if s == nil {
		return &settingsValidationError{Field: "", Message: "设置不能为空"}
	}
	s.Version = settingsVersion
	s.LocalDNS = strings.TrimSpace(s.LocalDNS)
	s.RemoteDNS = strings.TrimSpace(s.RemoteDNS)
	if s.MTU < 1280 || s.MTU > 9000 {
		return &settingsValidationError{Field: "mtu", Message: "MTU 需在 1280 到 9000 之间"}
	}
	switch s.LogLevel {
	case "warn", "info", "debug":
	default:
		return &settingsValidationError{Field: "log_level", Message: "日志级别仅支持 warn、info 或 debug"}
	}
	switch s.IPv6Mode {
	case settingsIPv6ModeIPv4Only, settingsIPv6ModeDisableIPv6, settingsIPv6ModePreferIPv4, settingsIPv6ModePreferIPv6:
	default:
		return &settingsValidationError{Field: "ipv6_mode", Message: "IPv6 模式无效"}
	}
	if _, err := parseDNSEndpoint(s.LocalDNS, "local-dns"); err != nil {
		return &settingsValidationError{Field: "local_dns", Message: "本机 DNS 格式无效，仅支持 IP[:端口] 或 udp://、tcp://、tls://、https:// 地址"}
	}
	if _, err := parseDNSEndpoint(s.RemoteDNS, "remote-dns"); err != nil {
		return &settingsValidationError{Field: "remote_dns", Message: "远程 DNS 格式无效，仅支持 IP[:端口] 或 udp://、tcp://、tls://、https:// 地址"}
	}
	if s.PingConcurrency < 1 || s.PingConcurrency > 12 {
		return &settingsValidationError{Field: "ping_concurrency", Message: "批量测速并发数需在 1 到 12 之间"}
	}
	if s.MixedPort < 1 || s.MixedPort > 65535 {
		return &settingsValidationError{Field: "mixed_port", Message: "混合代理端口需在 1 到 65535 之间"}
	}
	if s.MixedPort == 19091 || s.MixedPort == 19099 {
		return &settingsValidationError{Field: "mixed_port", Message: "混合代理端口不能使用系统保留端口（19091、19099）"}
	}
	switch s.SubscriptionRefreshIntervalHours {
	case 6, 12, 24:
	default:
		return &settingsValidationError{Field: "subscription_refresh_interval_hours", Message: "订阅自动刷新间隔仅支持 6、12 或 24 小时"}
	}
	return nil
}

type dnsEndpoint struct {
	tag          string
	protocol     string
	server       string
	port         int
	path         string
	hostIsDomain bool
}

func (e dnsEndpoint) singBoxServer(remote bool) map[string]any {
	m := map[string]any{
		"tag":         e.tag,
		"type":        e.protocol,
		"server":      e.server,
		"server_port": e.port,
	}
	if remote {
		m["detour"] = "proxy"
	}
	if e.protocol == "tls" || e.protocol == "https" {
		m["tls"] = map[string]any{"enabled": true}
	}
	if e.protocol == "https" {
		m["path"] = e.path
	}
	if e.hostIsDomain {
		m["domain_resolver"] = "bootstrap-dns"
	}
	return m
}

var errInvalidDNSEndpoint = errors.New("invalid dns endpoint")

// parseDNSEndpoint 解析裸 IP[:端口] 或 udp/tcp/tls/https URL，不返回包含原始输入的解析错误。
func parseDNSEndpoint(raw, tag string) (dnsEndpoint, error) {
	input := strings.TrimSpace(raw)
	if input == "" || len(input) > 2048 || strings.ContainsAny(input, "\r\n\t") {
		return dnsEndpoint{}, errInvalidDNSEndpoint
	}
	protocol := "udp"
	authority := input
	path := ""
	if idx := strings.Index(input, "://"); idx >= 0 {
		scheme := strings.ToLower(input[:idx])
		switch scheme {
		case "udp", "tcp", "tls", "https":
			protocol = scheme
		default:
			return dnsEndpoint{}, errInvalidDNSEndpoint
		}
		parsed, err := url.Parse(input)
		if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" {
			return dnsEndpoint{}, errInvalidDNSEndpoint
		}
		authority = parsed.Host
		path = parsed.Path
		if protocol == "https" {
			if path == "" {
				path = "/dns-query"
			}
			if strings.ContainsAny(path, "\r\n\t") {
				return dnsEndpoint{}, errInvalidDNSEndpoint
			}
		} else if path != "" && path != "/" {
			return dnsEndpoint{}, errInvalidDNSEndpoint
		} else {
			path = ""
		}
	}

	host, portText, defaultPort, err := splitDNSPort(authority, protocol)
	if err != nil {
		return dnsEndpoint{}, errInvalidDNSEndpoint
	}
	port, convErr := strconv.Atoi(defaultPort)
	if convErr != nil {
		return dnsEndpoint{}, errInvalidDNSEndpoint
	}
	if portText != "" {
		parsedPort, parseErr := strconv.Atoi(portText)
		if parseErr != nil || parsedPort < 1 || parsedPort > 65535 {
			return dnsEndpoint{}, errInvalidDNSEndpoint
		}
		port = parsedPort
	}
	if host == "" {
		return dnsEndpoint{}, errInvalidDNSEndpoint
	}
	hostIsDomain := false
	if ip := net.ParseIP(host); ip == nil {
		if !strings.Contains(input, "://") || !isValidDNSHostname(host) {
			return dnsEndpoint{}, errInvalidDNSEndpoint
		}
		hostIsDomain = true
	} else {
		host = ip.String()
	}
	return dnsEndpoint{
		tag:          tag,
		protocol:     protocol,
		server:       host,
		port:         port,
		path:         path,
		hostIsDomain: hostIsDomain,
	}, nil
}

func splitDNSPort(authority, protocol string) (host, port, defaultPort string, err error) {
	switch protocol {
	case "tls":
		defaultPort = "853"
	case "https":
		defaultPort = "443"
	default:
		defaultPort = "53"
	}
	if h, p, splitErr := net.SplitHostPort(authority); splitErr == nil {
		if h == "" || p == "" {
			return "", "", "", errInvalidDNSEndpoint
		}
		return h, p, defaultPort, nil
	}
	// 括号包裹的裸 IPv6（无端口）。
	if strings.HasPrefix(authority, "[") && strings.HasSuffix(authority, "]") {
		inner := authority[1 : len(authority)-1]
		if net.ParseIP(inner) != nil {
			return inner, "", defaultPort, nil
		}
		return "", "", "", errInvalidDNSEndpoint
	}
	// 裸 IPv6 地址可能包含多个冒号，不能当作 host:port 拆分。
	if ip := net.ParseIP(authority); ip != nil {
		return ip.String(), "", defaultPort, nil
	}
	return authority, "", defaultPort, nil
}

func isValidDNSHostname(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
				continue
			}
			return false
		}
	}
	return true
}

// buildDNSConfig 根据设置生成 DNS 段，并在使用域名型 DNS 主机时注入 IP 型 bootstrap 防止解析循环。
func buildDNSConfig(settings Settings, fakeIP bool, disableIPv6 bool) (map[string]any, string, error) {
	local, err := parseDNSEndpoint(settings.LocalDNS, "local-dns")
	if err != nil {
		return nil, "", &settingsValidationError{Field: "local_dns", Message: "本机 DNS 格式无效，仅支持 IP[:端口] 或 udp://、tcp://、tls://、https:// 地址"}
	}
	remote, err := parseDNSEndpoint(settings.RemoteDNS, "remote-dns")
	if err != nil {
		return nil, "", &settingsValidationError{Field: "remote_dns", Message: "远程 DNS 格式无效，仅支持 IP[:端口] 或 udp://、tcp://、tls://、https:// 地址"}
	}
	servers := []map[string]any{
		local.singBoxServer(false),
		remote.singBoxServer(true),
	}
	if local.hostIsDomain || remote.hostIsDomain {
		servers = append(servers, map[string]any{
			"tag":         "bootstrap-dns",
			"type":        "udp",
			"server":      "223.5.5.5",
			"server_port": 53,
		})
	}
	if fakeIP {
		fake := map[string]any{
			"tag":         "fakeip",
			"type":        "fakeip",
			"inet4_range": "198.18.0.0/15",
		}
		if !disableIPv6 {
			fake["inet6_range"] = "2001:2::/48"
		}
		servers = append(servers, fake)
	}
	strategy := "ipv4_only"
	switch settings.IPv6Mode {
	case settingsIPv6ModePreferIPv4:
		strategy = "prefer_ipv4"
	case settingsIPv6ModePreferIPv6:
		strategy = "prefer_ipv6"
	}
	dnsConfig := map[string]any{
		"servers":  servers,
		"final":    "remote-dns",
		"strategy": strategy,
	}
	defaultResolver := "local-dns"
	if local.hostIsDomain {
		defaultResolver = "bootstrap-dns"
	}
	return dnsConfig, defaultResolver, nil
}

func configSettingsDiffer(a, b Settings) bool {
	return a.MTU != b.MTU ||
		a.LogLevel != b.LogLevel ||
		a.BypassLAN != b.BypassLAN ||
		a.SniffEnabled != b.SniffEnabled ||
		a.IPv6Mode != b.IPv6Mode ||
		a.LocalDNS != b.LocalDNS ||
		a.RemoteDNS != b.RemoteDNS ||
		a.FakeIPEnabled != b.FakeIPEnabled ||
		a.MixedEnabled != b.MixedEnabled ||
		a.MixedPort != b.MixedPort ||
		a.MixedAllowLAN != b.MixedAllowLAN
}

type settingsStore struct {
	mu       sync.RWMutex
	path     string
	settings Settings
}

func newSettingsStore(path string, initial Settings) *settingsStore {
	return &settingsStore{path: path, settings: initial}
}

func (st *settingsStore) Snapshot() Settings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.settings
}

func (st *settingsStore) Save(next Settings) error {
	if err := validateSettings(&next); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := writeSettingsFile(st.path, next); err != nil {
		return err
	}
	st.settings = next
	return nil
}

func writeSettingsFile(path string, s Settings) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// loadSettingsStore 读取 settings.json；首次升级或全新安装时按基线生成并立即持久化，确保下次启动不会误判升级。
func loadSettingsStore(dataDir string, logs *LogStore) (*settingsStore, error) {
	path := filepath.Join(dataDir, settingsFileName)
	profilesPath := filepath.Join(dataDir, "profiles.json")
	_, statErr := os.Stat(path)
	if statErr == nil {
		loaded, warnings := loadSettingsFile(path)
		if logs != nil {
			for _, w := range warnings {
				logs.AppendSystem("warn", "settings load warning: "+w)
			}
		}
		return newSettingsStore(path, loaded), nil
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return nil, statErr
	}
	base := DefaultSettings()
	if _, profErr := os.Stat(profilesPath); profErr == nil {
		base = LegacyUpgradeSettings()
	} else if !errors.Is(profErr, os.ErrNotExist) {
		return nil, profErr
	}
	if err := writeSettingsFile(path, base); err != nil {
		return nil, err
	}
	return newSettingsStore(path, base), nil
}

func loadSettingsFile(path string) (Settings, []string) {
	settings := DefaultSettings()
	raw, err := os.ReadFile(path)
	if err != nil {
		return settings, []string{"无法读取 settings.json，已回退默认设置"}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return settings, []string{"settings.json 无法解析，已回退默认设置"}
	}
	var warnings []string
	decode := func(key string, dst any) bool {
		value, ok := fields[key]
		if !ok {
			return false
		}
		if err := json.Unmarshal(value, dst); err != nil {
			warnings = append(warnings, "字段 "+key+" 无效，已回退默认值")
			return false
		}
		return true
	}
	decode("version", &settings.Version)
	decode("mtu", &settings.MTU)
	decode("log_level", &settings.LogLevel)
	decode("bypass_lan", &settings.BypassLAN)
	decode("sniff_enabled", &settings.SniffEnabled)
	decode("ipv6_mode", &settings.IPv6Mode)
	decode("local_dns", &settings.LocalDNS)
	decode("remote_dns", &settings.RemoteDNS)
	decode("fake_ip_enabled", &settings.FakeIPEnabled)
	decode("network_self_heal", &settings.NetworkSelfHeal)
	decode("ping_concurrency", &settings.PingConcurrency)
	decode("mixed_enabled", &settings.MixedEnabled)
	decode("mixed_port", &settings.MixedPort)
	decode("mixed_allow_lan", &settings.MixedAllowLAN)
	decode("subscription_auto_refresh", &settings.SubscriptionAutoRefresh)
	decode("subscription_refresh_interval_hours", &settings.SubscriptionRefreshIntervalHours)
	defaults := DefaultSettings()
	for i := 0; i < 20; i++ {
		err := validateSettings(&settings)
		if err == nil {
			break
		}
		validationErr, ok := err.(*settingsValidationError)
		if !ok {
			settings = defaults
			break
		}
		field := validationErr.Field
		warnings = append(warnings, "字段 "+field+" 无效，已回退默认值")
		switch field {
		case "mtu":
			settings.MTU = defaults.MTU
		case "log_level":
			settings.LogLevel = defaults.LogLevel
		case "ipv6_mode":
			settings.IPv6Mode = defaults.IPv6Mode
		case "local_dns":
			settings.LocalDNS = defaults.LocalDNS
		case "remote_dns":
			settings.RemoteDNS = defaults.RemoteDNS
		case "ping_concurrency":
			settings.PingConcurrency = defaults.PingConcurrency
		case "mixed_port":
			settings.MixedPort = defaults.MixedPort
		case "subscription_refresh_interval_hours":
			settings.SubscriptionRefreshIntervalHours = defaults.SubscriptionRefreshIntervalHours
		default:
			settings = defaults
			i = 20
		}
	}
	return settings, warnings
}

type mixedInboundInfo struct {
	Enabled         bool
	Listen          string
	Port            int
	LoopbackCapable bool
}

func settingsMixedInfo(s Settings) mixedInboundInfo {
	listen := "127.0.0.1"
	if s.MixedAllowLAN {
		listen = "0.0.0.0"
	}
	return mixedInboundInfo{Enabled: s.MixedEnabled, Listen: listen, Port: s.MixedPort, LoopbackCapable: true}
}

// decodeSettingsPUT 严格解码 /api/settings 的设置对象，禁止未知字段与尾随内容。
func decodeSettingsPUT(raw []byte) (Settings, error) {
	var settings Settings
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&settings); err != nil {
		return Settings{}, errors.New("请求 JSON 无效或包含不支持的设置字段")
	}
	if dec.More() {
		return Settings{}, errors.New("请求 JSON 包含多余内容")
	}
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return Settings{}, errors.New("请求 JSON 包含多余内容")
	}
	if err := validateSettings(&settings); err != nil {
		return Settings{}, err
	}
	return settings, nil
}

func formatSettingsPort(port int) string {
	return fmt.Sprintf("%d", port)
}

func mixedListenAddrIsLoopbackCapable(raw string) bool {
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return false
	}
	return addr.IsLoopback() || addr.IsUnspecified()
}
