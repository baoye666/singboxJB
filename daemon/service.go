package main

import (
	"bytes"
	"context"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing-box"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/deprecated"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"
)

const (
	maxLogEntries   = 2000
	maxLogFileBytes = 2 * 1024 * 1024
)

var ansiEscapePattern = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// ExternalVPNConflictError 表示检测到活跃的第三方系统 VPN 隧道接口。
type ExternalVPNConflictError struct {
	Interfaces []string
}

func (e *ExternalVPNConflictError) Error() string {
	return "external system VPN is active on " + strings.Join(e.Interfaces, ", ")
}

// LogEntry 表示单条结构化日志记录。
type LogEntry struct {
	Seq       uint64 `json:"seq"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Message   string `json:"message"`
}

// LogStore 负责线程安全内存环形日志缓存与日志文件落盘。
type LogStore struct {
	mu        sync.Mutex
	logPath   string
	file      *os.File
	entries   []LogEntry
	nextSeq   uint64
	stopCh    chan struct{}
	doneCh    chan struct{}
	closeOnce sync.Once
}

var _ log.PlatformWriter = (*LogStore)(nil)

// NewLogStore 创建日志存储实例。
func NewLogStore(logPath string) (*LogStore, error) {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, err
	}
	l := &LogStore{
		logPath: logPath,
		entries: make([]LogEntry, 0, 256),
		nextSeq: 1,
	}
	now := time.Now()
	// 启动时先处理上次运行遗留的超大活跃日志与归档。
	if info, err := os.Lstat(logPath); err == nil && info.Mode().IsRegular() && info.Size() >= maxLogFileBytes {
		archive := logPath + ".1"
		_ = os.Remove(archive)
		_ = os.Rename(logPath, archive)
	}
	l.mu.Lock()
	l.cleanupOwnLogsLocked(now)
	l.mu.Unlock()

	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	l.file = f
	l.startCleanupLoop()
	return l, nil
}

// WriteMessage 实现 sing-box 的 log.PlatformWriter 接口。
func (l *LogStore) WriteMessage(level log.Level, message string) {
	l.append(log.FormatLevel(level), message)
}

// AppendSystem 写入守护进程自身生命周期日志。
func (l *LogStore) AppendSystem(level, message string) {
	l.append(level, "[daemon] "+message)
}

func (l *LogStore) append(level, rawMessage string) {
	clean := strings.TrimSpace(ansiEscapePattern.ReplaceAllString(rawMessage, ""))
	if clean == "" {
		return
	}
	now := time.Now().Format("15:04:05.000")

	l.mu.Lock()
	defer l.mu.Unlock()

	entry := LogEntry{
		Seq:       l.nextSeq,
		Timestamp: now,
		Level:     level,
		Message:   clean,
	}
	l.nextSeq++

	if len(l.entries) >= maxLogEntries {
		drop := maxLogEntries / 10
		copy(l.entries, l.entries[drop:])
		l.entries = l.entries[:len(l.entries)-drop]
	}
	l.entries = append(l.entries, entry)

	if l.file != nil {
		line := fmt.Sprintf("%s [%s] %s\n", entry.Timestamp, strings.ToUpper(entry.Level), entry.Message)
		// 写入前预估，确保活跃文件不超过硬上限。
		l.rotateLockedIfNeededLocked(int64(len(line)))
		if l.file != nil {
			_, _ = l.file.WriteString(line)
		}
	}
}

// rotateLockedIfNeededLocked 在追加 incoming 字节前检查是否需轮转；incoming<=0 仅检查既有大小。
func (l *LogStore) rotateLockedIfNeededLocked(incoming int64) {
	if l.file == nil {
		return
	}
	info, err := l.file.Stat()
	if err != nil {
		return
	}
	if incoming < 0 {
		incoming = 0
	}
	if info.Size() == 0 || info.Size()+incoming <= maxLogFileBytes {
		return
	}
	_ = l.file.Close()
	_ = os.Rename(l.logPath, l.logPath+".1")
	f, err := os.OpenFile(l.logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err == nil {
		l.file = f
	} else {
		l.file = nil
	}
	l.cleanupOwnLogsLocked(time.Now())
}

// Since 返回序号大于 sinceSeq 的日志列表及下一次拉取游标。
func (l *LogStore) Since(sinceSeq uint64, limit int) (entries []LogEntry, nextSeq uint64, truncated bool) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	nextSeq = l.nextSeq - 1
	if len(l.entries) == 0 {
		return []LogEntry{}, nextSeq, false
	}

	if sinceSeq > 0 && l.entries[0].Seq > sinceSeq+1 {
		truncated = true
	}

	out := make([]LogEntry, 0, minInt(limit, len(l.entries)))
	for _, entry := range l.entries {
		if entry.Seq <= sinceSeq {
			continue
		}
		out = append(out, entry)
		if len(out) >= limit {
			break
		}
	}
	if len(out) > 0 {
		nextSeq = out[len(out)-1].Seq
	}
	return out, nextSeq, truncated
}

// Clear 清空内存环形缓冲并截断日志文件。
func (l *LogStore) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.entries = l.entries[:0]
	if l.file != nil {
		_ = l.file.Truncate(0)
		_, _ = l.file.Seek(0, 0)
	}
}

// Close 停止日志清理协程并关闭日志文件句柄。
func (l *LogStore) Close() {
	l.closeOnce.Do(func() {
		l.mu.Lock()
		stopCh := l.stopCh
		doneCh := l.doneCh
		l.mu.Unlock()
		if stopCh != nil {
			close(stopCh)
			<-doneCh
		}
		l.mu.Lock()
		if l.file != nil {
			_ = l.file.Close()
			l.file = nil
		}
		l.mu.Unlock()
	})
}

// StatusSnapshot 描述守护进程与内核当前状态。
type StatusSnapshot struct {
	DaemonOK                bool     `json:"daemon_ok"`
	Running                 bool     `json:"running"`
	PID                     int      `json:"pid"`
	UptimeSec               int64    `json:"uptime_sec"`
	ActiveTunName           string   `json:"active_tun_name"`
	MixedEnabled            bool     `json:"mixed_enabled"`
	MixedListen             string   `json:"mixed_listen"`
	MixedPort               int      `json:"mixed_port"`
	SettingsRestartRequired bool     `json:"settings_restart_required"`
	ExternalVPNInterfaces   []string `json:"external_vpn_interfaces"`
	Mode                    string   `json:"mode"`
	SelectedNodeID          string   `json:"selected_node_id"`
	SelectedNodeName        string   `json:"selected_node_name"`
	SelectedNodeType        string   `json:"selected_node_type"`
	LastError               string   `json:"last_error"`
	ConfigPath              string   `json:"config_path"`
	LogPath                 string   `json:"log_path"`
	LastNetworkResetAt      string   `json:"last_network_reset_at"`
	LastNetworkResetKind    string   `json:"last_network_reset_kind"`
	LastNetworkResetReason  string   `json:"last_network_reset_reason"`
	LastNetworkResetError   string   `json:"last_network_reset_error"`
}

// Service 管理 sing-box 内核生命周期、节点/订阅状态、路由规则与配置持久化。
type Service struct {
	mu         sync.Mutex
	dataDir    string
	configPath string
	logPath    string
	logs       *LogStore
	profiles   *ProfileStore
	settings   *settingsStore
	pingJobs   *pingJobManager
	ruleMgr    *RuleResourceManager
	dnsMgr     *SystemDNSManager
	traffic    *TrafficStats
	clash      *clashRuntime

	running       bool
	instance      *box.Box
	cancel        context.CancelFunc
	startedAt     time.Time
	activeTunName string
	lastError     string

	activeSettings    Settings
	activeSettingsSet bool
	activeMixed       mixedInboundInfo
	activeMixedSet    bool

	lastNetworkResetAt     string
	lastNetworkResetKind   string
	lastNetworkResetReason string
	lastNetworkResetError  string

	opsSem           chan struct{}
	netMonMu         sync.Mutex
	netMonStop       chan struct{}
	netMonDone       chan struct{}
	networkCollector func(string) networkSignature
	networkResetFn   func(context.Context, *box.Box)

	subUpdMu       sync.Mutex
	subUpdInFlight map[string]*subscriptionUpdateFlight
}

// NewService 初始化服务目录、日志存储、节点库与默认配置。
func NewService(dataDir, logDir string) (*Service, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	logPath := filepath.Join(logDir, "singbox.log")
	logs, err := NewLogStore(logPath)
	if err != nil {
		return nil, err
	}
	settings, err := loadSettingsStore(dataDir, logs)
	if err != nil {
		logs.Close()
		return nil, err
	}
	profiles, err := NewProfileStore(dataDir)
	if err != nil {
		logs.Close()
		return nil, err
	}

	ruleMgr, err := NewRuleResourceManager(dataDir, logs)
	if err != nil {
		logs.Close()
		return nil, err
	}

	dnsMgr := NewSystemDNSManager(dataDir, logs)
	dnsMgr.RecoverIfNeeded()

	svc := &Service{
		dataDir:    dataDir,
		configPath: filepath.Join(dataDir, "config.json"),
		logPath:    logPath,
		logs:       logs,
		profiles:   profiles,
		settings:   settings,
		ruleMgr:    ruleMgr,
		dnsMgr:     dnsMgr,
		traffic:    NewTrafficStats(dataDir),
		opsSem:     make(chan struct{}, 1),
	}
	svc.pingJobs = newPingJobManager(func(results map[string]LatencyResult) {
		profiles.UpdateLatencies(results)
	})
	svc.pingJobs.SetConcurrency(settings.Snapshot().PingConcurrency)
	if _, err := svc.EnsureConfig(); err != nil {
		logs.AppendSystem("warn", "init default config warning: "+err.Error())
	}
	return svc, nil
}

// Logs 返回日志存储实例。
func (s *Service) Logs() *LogStore {
	return s.logs
}

// Profiles 返回节点与订阅存储实例。
func (s *Service) Profiles() *ProfileStore {
	return s.profiles
}

// Traffic 返回流量统计实例。
func (s *Service) Traffic() *TrafficStats {
	return s.traffic
}

// IsRunning 返回当前内核是否在运行。
func (s *Service) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func newBoxContext() context.Context {
	ctx := service.ContextWith(context.Background(), deprecated.NewStderrManager(log.StdLogger()))
	return include.Context(ctx)
}

// EnsureConfig 确保 config.json 存在，不存在时写入默认 utun 配置。
func (s *Service) EnsureConfig() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := os.ReadFile(s.configPath)
	if err == nil {
		return content, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	raw, err := buildDirectConfigJSON(s.settingsSnapshot())
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(s.configPath, raw, 0o644); err != nil {
		return nil, err
	}
	return raw, nil
}

// RuleManager 返回路由规则资源管理器实例。
func (s *Service) RuleManager() *RuleResourceManager {
	return s.ruleMgr
}

func (s *Service) settingsSnapshot() Settings {
	if s.settings == nil {
		return DefaultSettings()
	}
	return s.settings.Snapshot()
}

func (s *Service) buildConfigForMode(mode string, node *Node) ([]byte, error) {
	return s.buildConfigForModeWithSettings(mode, node, s.settingsSnapshot())
}

func (s *Service) buildConfigForModeWithSettings(mode string, node *Node, settings Settings) ([]byte, error) {
	return BuildConfigJSONWithSettings(mode, node, s.profiles.GetRoutingRules(), s.ruleMgr, settings)
}

func (s *Service) restartCoreIfRunning() (StatusSnapshot, error) {
	if !s.IsRunning() {
		return s.Status(), nil
	}
	if err := s.Stop(); err != nil {
		return s.Status(), err
	}
	return s.Start("", true)
}

// ReadConfig 返回当前 config.json 内容（非 custom 模式优先同步最新节点生成的配置）。
func (s *Service) ReadConfig() (string, error) {
	mode, node := s.profiles.SelectedNode()
	if mode != ModeCustom && (mode == ModeDirect || node != nil) && !s.IsRunning() {
		if raw, err := s.buildConfigForMode(mode, node); err == nil {
			s.mu.Lock()
			_ = os.WriteFile(s.configPath, raw, 0o644)
			s.mu.Unlock()
			return string(raw), nil
		}
	}
	content, err := s.EnsureConfig()
	if err != nil {
		return "", err
	}
	return string(content), nil
}

// SaveConfig 校验并格式化保存自定义配置 JSON（若 markCustom 为 true 则切换到 custom 模式）。
func (s *Service) SaveConfig(raw string) (string, error) {
	return s.saveConfigInternal(raw, true)
}

func (s *Service) saveConfigInternal(raw string, markCustom bool) (string, error) {
	formatted, options, err := s.parseAndFormatConfig([]byte(raw))
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	if err := os.WriteFile(s.configPath, formatted, 0o644); err != nil {
		s.mu.Unlock()
		return "", err
	}
	s.mu.Unlock()

	if markCustom {
		_, _ = s.profiles.SetSelection(ModeCustom, "")
		s.mu.Lock()
		s.activeMixed = extractMixedInboundInfo(options)
		s.activeMixedSet = true
		s.mu.Unlock()
	}
	s.logs.AppendSystem("info", "configuration saved")
	return string(formatted), nil
}

// ResetConfig 将配置文件恢复为默认 utun 骨架配置（直连模式）。
func (s *Service) ResetConfig() (string, error) {
	raw, err := buildDirectConfigJSON(s.settingsSnapshot())
	if err != nil {
		return "", err
	}
	saved, err := s.saveConfigInternal(string(raw), false)
	if err != nil {
		return "", err
	}
	_, _ = s.profiles.SetSelection(ModeDirect, "")
	return saved, nil
}

// ValidateNodes 对解析出的节点列表逐一校验生成的 sing-box 配置是否合法，过滤或报出具体原因。
func (s *Service) ValidateNodes(nodes []Node) ([]Node, error) {
	valid := make([]Node, 0, len(nodes))
	var firstErr error
	settings := s.settingsSnapshot()
	for _, n := range nodes {
		cfg, err := s.buildConfigForModeWithSettings(ModeRule, &n, settings)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if _, _, err := s.parseAndFormatConfig(cfg); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("node %s invalid: %w", n.Name, err)
			}
			continue
		}
		valid = append(valid, n)
	}
	if len(valid) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return valid, nil
}

// ApplySelection 更新代理模式/选中节点，生成配置，并在运行时按需热切换。
func (s *Service) ApplySelection(mode, nodeID string, restartIfRunning bool) (ProfileState, StatusSnapshot, error) {
	state, err := s.profiles.SetSelection(mode, nodeID)
	if err != nil {
		return ProfileState{}, s.Status(), err
	}

	curMode, curNode := s.profiles.SelectedNode()
	if curMode != ModeCustom {
		generated, err := s.buildConfigForMode(curMode, curNode)
		if err != nil {
			return state, s.Status(), err
		}
		if _, _, err := s.parseAndFormatConfig(generated); err != nil {
			return state, s.Status(), err
		}
		s.mu.Lock()
		err = os.WriteFile(s.configPath, generated, 0o644)
		s.mu.Unlock()
		if err != nil {
			return state, s.Status(), err
		}
		if curNode != nil {
			s.logs.AppendSystem("info", fmt.Sprintf("active profile updated: mode=%s node=%s (%s)", curMode, curNode.Name, curNode.Type))
		} else {
			s.logs.AppendSystem("info", fmt.Sprintf("active profile updated: mode=%s", curMode))
		}
	}

	if restartIfRunning {
		status, err := s.restartCoreIfRunning()
		return s.profiles.Snapshot(), status, err
	}

	return s.profiles.Snapshot(), s.Status(), nil
}

// RoutingSnapshot 返回当前路由规则列表、推荐预设及 Loyalsoldier 路由资源状态。
func (s *Service) RoutingSnapshot() ([]RoutingRule, []RulePresetOption, RoutingResourceStatus) {
	rules := s.profiles.GetRoutingRules()
	res := s.ruleMgr.Status(rules)
	return rules, CommonRulePresets(), res
}

// SaveRoutingRules 更新或重置路由规则，按需编译缺失的本地 .srs 并在运行中热生效。
func (s *Service) SaveRoutingRules(ctx context.Context, rules []RoutingRule, reset bool, restartIfRunning bool) (ProfileState, RoutingResourceStatus, StatusSnapshot, error) {
	var state ProfileState
	var err error
	if reset {
		state, err = s.profiles.ResetRoutingRules()
	} else {
		normalized := make([]RoutingRule, 0, len(rules))
		for _, r := range rules {
			nr, valErr := ValidateAndNormalizeRoutingRule(r)
			if valErr != nil {
				return s.profiles.Snapshot(), s.ruleMgr.Status(s.profiles.GetRoutingRules()), s.Status(), valErr
			}
			normalized = append(normalized, nr)
		}
		if ensureErr := s.ruleMgr.EnsureMissingForRules(ctx, normalized, s.localProxyURLForFetch()); ensureErr != nil {
			return s.profiles.Snapshot(), s.ruleMgr.Status(s.profiles.GetRoutingRules()), s.Status(), ensureErr
		}
		state, err = s.profiles.SetRoutingRules(normalized)
	}
	if err != nil {
		return s.profiles.Snapshot(), s.ruleMgr.Status(s.profiles.GetRoutingRules()), s.Status(), err
	}

	curMode, curNode := s.profiles.SelectedNode()
	if curMode == ModeRule && curNode != nil {
		if generated, genErr := s.buildConfigForMode(curMode, curNode); genErr == nil {
			if _, _, parseErr := s.parseAndFormatConfig(generated); parseErr == nil {
				s.mu.Lock()
				_ = os.WriteFile(s.configPath, generated, 0o644)
				s.mu.Unlock()
			}
		}
	}
	res := s.ruleMgr.Status(state.RoutingRules)
	s.logs.AppendSystem("info", fmt.Sprintf("routing rules saved (%d rules)", len(state.RoutingRules)))

	var status StatusSnapshot
	if restartIfRunning && curMode == ModeRule {
		status, err = s.restartCoreIfRunning()
	} else {
		status = s.Status()
	}
	return s.profiles.Snapshot(), res, status, err
}

// UpdateRoutingResources 从 Loyalsoldier 更新 geosite / geoip 资源并编译 .srs，若在规则模式下运行中则自动重加载。
func (s *Service) UpdateRoutingResources(ctx context.Context) (RoutingResourceStatus, StatusSnapshot, error) {
	rules := s.profiles.GetRoutingRules()
	res, err := s.ruleMgr.UpdateFromRemote(ctx, rules, s.localProxyURLForFetch())
	if err != nil {
		return res, s.Status(), err
	}
	curMode, curNode := s.profiles.SelectedNode()
	if curMode == ModeRule && curNode != nil {
		if generated, genErr := s.buildConfigForMode(curMode, curNode); genErr == nil {
			if _, _, parseErr := s.parseAndFormatConfig(generated); parseErr == nil {
				s.mu.Lock()
				_ = os.WriteFile(s.configPath, generated, 0o644)
				s.mu.Unlock()
			}
		}
	}
	if curMode == ModeRule {
		status, restartErr := s.restartCoreIfRunning()
		return res, status, restartErr
	}
	return res, s.Status(), nil
}

func (s *Service) parseAndFormatConfig(raw []byte) ([]byte, option.Options, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, option.Options{}, errors.New("config is empty")
	}

	ctx := newBoxContext()
	options, err := json.UnmarshalExtendedContext[option.Options](ctx, raw)
	if err != nil {
		return nil, option.Options{}, E.Cause(err, "invalid sing-box config")
	}

	var pretty bytes.Buffer
	if err := stdjson.Indent(&pretty, raw, "", "  "); err != nil {
		return raw, options, nil
	}
	pretty.WriteByte('\n')
	return pretty.Bytes(), options, nil
}

// Status 返回当前快照。
func (s *Service) Status() StatusSnapshot {
	s.mu.Lock()
	running := s.running
	startedAt := s.startedAt
	ownTun := s.activeTunName
	lastErr := s.lastError
	lastResetAt := s.lastNetworkResetAt
	lastResetKind := s.lastNetworkResetKind
	lastResetReason := s.lastNetworkResetReason
	lastResetError := s.lastNetworkResetError
	activeSettings := s.activeSettings
	activeSettingsSet := s.activeSettingsSet
	activeMixed := s.activeMixed
	activeMixedSet := s.activeMixedSet
	s.mu.Unlock()

	var uptime int64
	if running && !startedAt.IsZero() {
		uptime = int64(time.Since(startedAt).Seconds())
	}
	extVPN := DetectExternalVPNInterfaces(ownTun)
	if extVPN == nil {
		extVPN = []string{}
	}

	mode, node := s.profiles.SelectedNode()
	currentSettings := s.settingsSnapshot()
	mixed := settingsMixedInfo(currentSettings)
	restartRequired := false
	if running {
		if mode == ModeCustom {
			if activeMixedSet {
				mixed = activeMixed
			} else {
				mixed = s.customMixedInboundInfo()
			}
		} else if activeSettingsSet {
			mixed = settingsMixedInfo(activeSettings)
			restartRequired = configSettingsDiffer(activeSettings, currentSettings)
		} else if activeMixedSet {
			mixed = activeMixed
		}
	} else if mode == ModeCustom {
		mixed = s.customMixedInboundInfo()
	}
	var nodeID, nodeName, nodeType string
	if node != nil {
		nodeID = node.ID
		nodeName = node.Name
		nodeType = node.Type
	}

	return StatusSnapshot{
		DaemonOK:                true,
		Running:                 running,
		PID:                     os.Getpid(),
		UptimeSec:               uptime,
		ActiveTunName:           ownTun,
		MixedEnabled:            mixed.Enabled,
		MixedListen:             mixed.Listen,
		MixedPort:               mixed.Port,
		SettingsRestartRequired: restartRequired,
		ExternalVPNInterfaces:   extVPN,
		Mode:                    mode,
		SelectedNodeID:          nodeID,
		SelectedNodeName:        nodeName,
		SelectedNodeType:        nodeType,
		LastError:               lastErr,
		ConfigPath:              s.configPath,
		LogPath:                 s.logPath,
		LastNetworkResetAt:      lastResetAt,
		LastNetworkResetKind:    lastResetKind,
		LastNetworkResetReason:  lastResetReason,
		LastNetworkResetError:   lastResetError,
	}
}

// NodeSummary 是节点在控制中心等受限宿主中的轻量表示，刻意不含 RawURI 与 Outbound。
type NodeSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	GroupName string `json:"group_name"`
	LatencyMs int    `json:"latency_ms"`
}

// NodeListView 描述轻量节点列表接口的返回体。
type NodeListView struct {
	Running        bool          `json:"running"`
	Mode           string        `json:"mode"`
	SelectedNodeID string        `json:"selected_node_id"`
	Nodes          []NodeSummary `json:"nodes"`
}

// NodeListView 返回轻量节点列表，不含节点密钥与完整出站配置。
func (s *Service) NodeListView() NodeListView {
	state := s.profiles.Snapshot()
	nodes := make([]NodeSummary, 0, len(state.Nodes))
	for _, n := range state.Nodes {
		nodes = append(nodes, NodeSummary{
			ID:        n.ID,
			Name:      n.Name,
			Type:      n.Type,
			GroupName: n.GroupName,
			LatencyMs: n.LatencyMs,
		})
	}
	return NodeListView{
		Running:        s.IsRunning(),
		Mode:           state.Mode,
		SelectedNodeID: state.SelectedNodeID,
		Nodes:          nodes,
	}
}

// startBoxInstance 使用给定 options 创建并启动内核，同时挂载流量统计；失败时清理本次创建的资源。
func (s *Service) startBoxInstance(options option.Options, trafficNodeID, trafficNodeName string) (*box.Box, context.CancelFunc, error) {
	runCtx, cancel := context.WithCancel(service.ExtendContext(newBoxContext()))
	instance, err := box.New(box.Options{
		Context:           runCtx,
		Options:           options,
		PlatformLogWriter: s.logs,
	})
	if err != nil {
		cancel()
		return nil, nil, err
	}

	// 挂载流量统计：此时 router 已创建且尚未转发任何流量，无并发风险。
	s.traffic.Attach(instance.Router(), trafficNodeID, trafficNodeName)
	if err := instance.Start(); err != nil {
		cancel()
		_ = instance.Close()
		s.traffic.Detach()
		return nil, nil, err
	}
	return instance, cancel, nil
}

// Start 读取（或可选保存并）启动 sing-box 内核；若检测到外部系统 VPN 且未指定 force，则拒绝启动。
func (s *Service) Start(optionalConfig string, force bool) (StatusSnapshot, error) {
	if !s.acquireOps(context.Background()) {
		return s.Status(), context.Canceled
	}
	defer s.releaseOps()

	var raw []byte
	var err error
	var trafficNodeID, trafficNodeName string
	settings := s.settingsSnapshot()

	if strings.TrimSpace(optionalConfig) != "" {
		saved, saveErr := s.saveConfigInternal(optionalConfig, true)
		if saveErr != nil {
			s.setLastError(saveErr.Error())
			return s.Status(), saveErr
		}
		raw = []byte(saved)
	} else {
		mode, node := s.profiles.SelectedNode()
		if mode != ModeCustom && node != nil {
			trafficNodeID, trafficNodeName = node.ID, node.Name
		}
		if mode != ModeCustom {
			if mode == ModeRule {
				res := s.ruleMgr.Status(s.profiles.GetRoutingRules())
				if len(res.MissingSets) > 0 {
					s.logs.AppendSystem("warn", "部分 Loyalsoldier 路由资源尚未下载 ("+strings.Join(res.MissingSets, ", ")+")，当前将降级兜底直连；请前往“规则”页更新路由资源")
				}
			}
			generated, genErr := s.buildConfigForModeWithSettings(mode, node, settings)
			if genErr != nil {
				s.setLastError(genErr.Error())
				return s.Status(), genErr
			}
			s.mu.Lock()
			writeErr := os.WriteFile(s.configPath, generated, 0o644)
			s.mu.Unlock()
			if writeErr != nil {
				s.setLastError(writeErr.Error())
				return s.Status(), writeErr
			}
			raw = generated
		} else {
			raw, err = s.EnsureConfig()
			if err != nil {
				s.setLastError(err.Error())
				return s.Status(), err
			}
		}
	}

	_, options, err := s.parseAndFormatConfig(raw)
	if err != nil {
		s.setLastError(err.Error())
		return s.Status(), err
	}

	if options.Log == nil {
		options.Log = &option.LogOptions{Level: "info"}
	}
	options.Log.DisableColor = true

	hasTunInbound, tunPrefixes := extractTunPrefixes(options)

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return s.Status(), errors.New("service is already running")
	}

	if hasTunInbound {
		extVPN := DetectExternalVPNInterfaces("")
		if len(extVPN) > 0 {
			if !force {
				conflictErr := &ExternalVPNConflictError{Interfaces: extVPN}
				s.lastError = conflictErr.Error()
				s.mu.Unlock()
				s.logs.AppendSystem("warn", "blocked start due to active external VPN: "+strings.Join(extVPN, ", "))
				return s.Status(), conflictErr
			}
			s.logs.AppendSystem("warn", "forcing start despite active external VPN: "+strings.Join(extVPN, ", "))
		}
	}

	// 连接监控始终由守护进程在内存中注入：仅监听回环地址、每次启动使用随机密钥，
	// 并覆盖自定义配置中可能存在的对外 Clash API；注入失败时退回无监控配置。
	clearClashAPIOptions(&options)
	var rt *clashRuntime
	var rtErr error
	rt, rtErr = newClashRuntime()
	if rtErr != nil {
		s.logs.AppendSystem("warn", "connection monitor init failed: "+rtErr.Error())
	} else {
		applyClashAPIOptions(&options, rt)
	}

	s.logs.AppendSystem("info", "starting sing-box core...")
	instance, cancel, startErr := s.startBoxInstance(options, trafficNodeID, trafficNodeName)
	if startErr != nil && rt != nil {
		s.logs.AppendSystem("warn", "connection monitor failed to start, retrying without it: "+startErr.Error())
		rt = nil
		clearClashAPIOptions(&options)
		instance, cancel, startErr = s.startBoxInstance(options, trafficNodeID, trafficNodeName)
	}
	if startErr != nil {
		s.lastError = startErr.Error()
		s.mu.Unlock()
		s.logs.AppendSystem("error", "start sing-box failed: "+startErr.Error())
		return s.Status(), startErr
	}

	ownTun := ""
	if hasTunInbound {
		ownTun = FindTunInterfaceByPrefixes(tunPrefixes)
	}

	s.instance = instance
	s.cancel = cancel
	s.clash = rt
	s.running = true
	s.startedAt = time.Now()
	s.activeTunName = ownTun
	s.lastError = ""
	s.activeSettings = settings
	s.activeSettingsSet = true
	s.activeMixed = extractMixedInboundInfo(options)
	s.activeMixedSet = true
	s.mu.Unlock()

	if hasTunInbound {
		if dnsErr := s.dnsMgr.Apply(extractTunDNSIP(options)); dnsErr != nil {
			s.logs.AppendSystem("warn", "system DNS redirect warning: "+dnsErr.Error())
		}
	}

	if ownTun != "" {
		s.logs.AppendSystem("info", "sing-box core started (interface="+ownTun+")")
	} else {
		s.logs.AppendSystem("info", "sing-box core started")
	}
	s.startNetworkMonitorLocked(ownTun)
	return s.Status(), nil
}

// Stop 关闭正在运行的 sing-box 实例并回收 utun 路由及系统 DNS。
func (s *Service) Stop() error {
	// 先让监听协程退出，避免其在等待 opsSem 或继续触发重置时与停止流程互锁。
	s.stopNetworkMonitor()
	if !s.acquireOps(context.Background()) {
		return context.Canceled
	}
	defer s.releaseOps()
	// 获取 opsSem 期间并发的 Start 可能刚启动监听，这里再收尾一次。
	s.stopNetworkMonitor()

	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return nil
	}
	instance := s.instance
	cancel := s.cancel
	s.instance = nil
	s.cancel = nil
	s.clash = nil
	s.running = false
	s.startedAt = time.Time{}
	s.activeTunName = ""
	s.activeSettings = Settings{}
	s.activeSettingsSet = false
	s.activeMixed = mixedInboundInfo{}
	s.activeMixedSet = false
	s.mu.Unlock()

	s.dnsMgr.Restore()
	s.logs.AppendSystem("info", "stopping sing-box core...")
	if cancel != nil {
		cancel()
	}
	var closeErr error
	if instance != nil {
		closeErr = instance.Close()
	}
	s.traffic.Detach()
	if closeErr != nil {
		s.setLastError(closeErr.Error())
		s.logs.AppendSystem("error", "stop sing-box error: "+closeErr.Error())
		return closeErr
	}
	s.logs.AppendSystem("info", "sing-box core stopped")
	return nil
}

func (s *Service) setLastError(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastError = msg
}

func extractTunPrefixes(options option.Options) (bool, []netip.Prefix) {
	var hasTun bool
	var prefixes []netip.Prefix
	for _, inbound := range options.Inbounds {
		if inbound.Type != C.TypeTun {
			continue
		}
		hasTun = true
		if tunOpts, ok := inbound.Options.(*option.TunInboundOptions); ok && tunOpts != nil {
			prefixes = append(prefixes, tunOpts.Address...)
			prefixes = append(prefixes, tunOpts.Inet4Address...)
			prefixes = append(prefixes, tunOpts.Inet6Address...)
		}
	}
	return hasTun, prefixes
}

func extractTunDNSIP(options option.Options) string {
	for _, inbound := range options.Inbounds {
		if inbound.Type != C.TypeTun {
			continue
		}
		tunOpts, ok := inbound.Options.(*option.TunInboundOptions)
		if !ok || tunOpts == nil {
			continue
		}
		for _, list := range [][]netip.Prefix{tunOpts.Address, tunOpts.Inet4Address} {
			for _, p := range list {
				if p.Addr().Is4() && p.Bits() <= 30 {
					return p.Addr().Next().String()
				}
			}
		}
	}
	return "172.19.0.2"
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
