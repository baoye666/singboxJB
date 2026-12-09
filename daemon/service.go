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

// DefaultConfigJSON 提供开箱即用的 Rootless utun 基础骨架配置（采用 sing-tun 原生栈以降低内存占用）。
const DefaultConfigJSON = `{
  "log": {
    "level": "info",
    "timestamp": false
  },
  "dns": {
    "servers": [
      {
        "tag": "local",
        "type": "udp",
        "server": "223.5.5.5"
      }
    ],
    "final": "local"
  },
  "inbounds": [
    {
      "type": "tun",
      "tag": "tun-in",
      "address": [
        "172.19.0.1/30"
      ],
      "mtu": 1500,
      "auto_route": true,
      "strict_route": false,
      "route_exclude_address": [
        "127.0.0.0/8",
        "169.254.0.0/16",
        "224.0.0.0/4",
        "255.255.255.255/32"
      ]
    },
    {
      "type": "mixed",
      "tag": "mixed-in",
      "listen": "127.0.0.1",
      "listen_port": 7890
    }
  ],
  "outbounds": [
    {
      "type": "direct",
      "tag": "direct"
    }
  ],
  "route": {
    "rules": [
      {
        "action": "sniff"
      },
      {
        "protocol": "dns",
        "action": "hijack-dns"
      }
    ],
    "auto_detect_interface": true,
    "final": "direct"
  }
}
`

// LogEntry 表示单条结构化日志记录。
type LogEntry struct {
	Seq       uint64 `json:"seq"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Message   string `json:"message"`
}

// LogStore 负责线程安全内存环形日志缓存与日志文件落盘。
type LogStore struct {
	mu      sync.Mutex
	logPath string
	file    *os.File
	entries []LogEntry
	nextSeq uint64
}

var _ log.PlatformWriter = (*LogStore)(nil)

// NewLogStore 创建日志存储实例。
func NewLogStore(logPath string) (*LogStore, error) {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &LogStore{
		logPath: logPath,
		file:    f,
		entries: make([]LogEntry, 0, 256),
		nextSeq: 1,
	}, nil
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
		_, _ = l.file.WriteString(line)
		l.rotateLockedIfNeeded()
	}
}

func (l *LogStore) rotateLockedIfNeeded() {
	info, err := l.file.Stat()
	if err != nil || info.Size() < maxLogFileBytes {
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

// Close 关闭日志文件句柄。
func (l *LogStore) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

// StatusSnapshot 描述守护进程与内核当前状态。
type StatusSnapshot struct {
	DaemonOK              bool     `json:"daemon_ok"`
	Running               bool     `json:"running"`
	PID                   int      `json:"pid"`
	UptimeSec             int64    `json:"uptime_sec"`
	ActiveTunName         string   `json:"active_tun_name"`
	ExternalVPNInterfaces []string `json:"external_vpn_interfaces"`
	LastError             string   `json:"last_error"`
	ConfigPath            string   `json:"config_path"`
	LogPath               string   `json:"log_path"`
}

// Service 管理 sing-box 内核生命周期与配置持久化。
type Service struct {
	mu         sync.Mutex
	dataDir    string
	configPath string
	logPath    string
	logs       *LogStore

	running       bool
	instance      *box.Box
	cancel        context.CancelFunc
	startedAt     time.Time
	activeTunName string
	lastError     string
}

// NewService 初始化服务目录、日志存储与默认配置。
func NewService(dataDir, logDir string) (*Service, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	logPath := filepath.Join(logDir, "singbox.log")
	logs, err := NewLogStore(logPath)
	if err != nil {
		return nil, err
	}

	svc := &Service{
		dataDir:    dataDir,
		configPath: filepath.Join(dataDir, "config.json"),
		logPath:    logPath,
		logs:       logs,
	}
	if _, err := svc.EnsureConfig(); err != nil {
		logs.AppendSystem("warn", "init default config warning: "+err.Error())
	}
	return svc, nil
}

// Logs 返回日志存储实例。
func (s *Service) Logs() *LogStore {
	return s.logs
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
	if err := os.WriteFile(s.configPath, []byte(DefaultConfigJSON), 0o644); err != nil {
		return nil, err
	}
	return []byte(DefaultConfigJSON), nil
}

// ReadConfig 返回当前 config.json 内容。
func (s *Service) ReadConfig() (string, error) {
	content, err := s.EnsureConfig()
	if err != nil {
		return "", err
	}
	return string(content), nil
}

// SaveConfig 校验并格式化保存配置 JSON。
func (s *Service) SaveConfig(raw string) (string, error) {
	formatted, _, err := s.parseAndFormatConfig([]byte(raw))
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.WriteFile(s.configPath, formatted, 0o644); err != nil {
		return "", err
	}
	s.logs.AppendSystem("info", "configuration saved")
	return string(formatted), nil
}

// ResetConfig 将配置文件恢复为默认 utun 骨架配置。
func (s *Service) ResetConfig() (string, error) {
	return s.SaveConfig(DefaultConfigJSON)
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
	s.mu.Unlock()

	var uptime int64
	if running && !startedAt.IsZero() {
		uptime = int64(time.Since(startedAt).Seconds())
	}
	extVPN := DetectExternalVPNInterfaces(ownTun)
	if extVPN == nil {
		extVPN = []string{}
	}
	return StatusSnapshot{
		DaemonOK:              true,
		Running:               running,
		PID:                   os.Getpid(),
		UptimeSec:             uptime,
		ActiveTunName:         ownTun,
		ExternalVPNInterfaces: extVPN,
		LastError:             lastErr,
		ConfigPath:            s.configPath,
		LogPath:               s.logPath,
	}
}

// Start 读取（或可选保存并）启动 sing-box 内核；若检测到外部系统 VPN 且未指定 force，则拒绝启动。
func (s *Service) Start(optionalConfig string, force bool) (StatusSnapshot, error) {
	if strings.TrimSpace(optionalConfig) != "" {
		if _, err := s.SaveConfig(optionalConfig); err != nil {
			s.setLastError(err.Error())
			return s.Status(), err
		}
	}

	raw, err := s.EnsureConfig()
	if err != nil {
		s.setLastError(err.Error())
		return s.Status(), err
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

	s.logs.AppendSystem("info", "starting sing-box core...")
	runCtx, cancel := context.WithCancel(service.ExtendContext(newBoxContext()))
	instance, err := box.New(box.Options{
		Context:           runCtx,
		Options:           options,
		PlatformLogWriter: s.logs,
	})
	if err != nil {
		cancel()
		s.lastError = err.Error()
		s.mu.Unlock()
		s.logs.AppendSystem("error", "create sing-box failed: "+err.Error())
		return s.Status(), err
	}

	if err := instance.Start(); err != nil {
		cancel()
		_ = instance.Close()
		s.lastError = err.Error()
		s.mu.Unlock()
		s.logs.AppendSystem("error", "start sing-box failed: "+err.Error())
		return s.Status(), err
	}

	ownTun := ""
	if hasTunInbound {
		ownTun = FindTunInterfaceByPrefixes(tunPrefixes)
	}

	s.instance = instance
	s.cancel = cancel
	s.running = true
	s.startedAt = time.Now()
	s.activeTunName = ownTun
	s.lastError = ""
	s.mu.Unlock()

	if ownTun != "" {
		s.logs.AppendSystem("info", "sing-box core started (interface="+ownTun+")")
	} else {
		s.logs.AppendSystem("info", "sing-box core started")
	}
	return s.Status(), nil
}

// Stop 关闭正在运行的 sing-box 实例并回收 utun 路由。
func (s *Service) Stop() error {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return nil
	}
	instance := s.instance
	cancel := s.cancel
	s.instance = nil
	s.cancel = nil
	s.running = false
	s.startedAt = time.Time{}
	s.activeTunName = ""
	s.mu.Unlock()

	s.logs.AppendSystem("info", "stopping sing-box core...")
	if cancel != nil {
		cancel()
	}
	var closeErr error
	if instance != nil {
		closeErr = instance.Close()
	}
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

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
