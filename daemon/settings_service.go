package main

import (
	"context"
	stdjson "encoding/json"
	"fmt"
	"net/netip"
	"os"

	"github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// SettingsView 返回当前设置与重启需求提示。
func (s *Service) SettingsView() SettingsView {
	return SettingsView{
		Settings:        s.settingsSnapshot(),
		RestartRequired: s.settingsRestartRequired(),
	}
}

func (s *Service) settingsRestartRequired() bool {
	if !s.IsRunning() {
		return false
	}
	s.mu.Lock()
	active := s.activeSettings
	hasActive := s.activeSettingsSet
	s.mu.Unlock()
	if !hasActive {
		return false
	}
	mode, _ := s.profiles.SelectedNode()
	if mode == ModeCustom {
		return false
	}
	return configSettingsDiffer(active, s.settingsSnapshot())
}

// validateSettingsConfig 仅使用 sing-box 配置解析器做结构与 JSON 合法性校验，不绑定端口也不创建 TUN。
func (s *Service) validateSettingsConfig(settings Settings) error {
	mode, node := s.profiles.SelectedNode()
	if mode == ModeCustom || mode == "" || (mode != ModeDirect && node == nil) {
		mode, node = ModeDirect, nil
	}
	raw, err := s.buildConfigForModeWithSettings(mode, node, settings)
	if err != nil {
		return err
	}
	if _, _, err := s.parseAndFormatConfig(raw); err != nil {
		return &settingsValidationError{Field: "", Message: "设置生成的 sing-box 配置未通过结构校验"}
	}
	return nil
}

// SaveSettings 保存设置并立即应用无需重启的运行时项；不会自动启动或重启核心。
func (s *Service) SaveSettings(next Settings) (SettingsView, error) {
	if err := validateSettings(&next); err != nil {
		return s.SettingsView(), err
	}
	if err := s.validateSettingsConfig(next); err != nil {
		return s.SettingsView(), err
	}
	if err := s.settings.Save(next); err != nil {
		return s.SettingsView(), err
	}
	s.applySettingsRuntime(s.settingsSnapshot())
	if s.logs != nil {
		s.logs.AppendSystem("info", "settings saved")
	}
	return s.SettingsView(), nil
}

// ResetSettings 仅恢复默认设置，不重置节点、订阅、路由规则或自定义配置。
func (s *Service) ResetSettings() (SettingsView, error) {
	next := DefaultSettings()
	if err := s.settings.Save(next); err != nil {
		return s.SettingsView(), err
	}
	s.applySettingsRuntime(s.settingsSnapshot())
	if s.logs != nil {
		s.logs.AppendSystem("info", "settings reset")
	}
	return s.SettingsView(), nil
}

func (s *Service) applySettingsRuntime(settings Settings) {
	if s.pingJobs != nil {
		s.pingJobs.SetConcurrency(settings.PingConcurrency)
	}
	if !s.acquireOps(context.Background()) {
		return
	}
	defer s.releaseOps()

	s.mu.Lock()
	running := s.running
	ownTun := s.activeTunName
	s.mu.Unlock()

	if !settings.NetworkSelfHeal {
		s.stopNetworkMonitor()
	} else if running {
		s.startNetworkMonitorLocked(ownTun)
	}

	if running {
		return
	}
	mode, node := s.profiles.SelectedNode()
	if mode == ModeCustom || (mode != ModeDirect && node == nil) {
		return
	}
	raw, err := s.buildConfigForModeWithSettings(mode, node, settings)
	if err != nil {
		return
	}
	s.mu.Lock()
	_ = os.WriteFile(s.configPath, raw, 0o644)
	s.mu.Unlock()
}

// localProxyURLForFetch 返回当前运行中内核的本地混合代理地址；未运行或混合入站已关闭时返回空字符串。
func (s *Service) localProxyURLForFetch() string {
	s.mu.Lock()
	running := s.running
	activeSettings := s.activeSettings
	activeSettingsSet := s.activeSettingsSet
	activeMixed := s.activeMixed
	activeMixedSet := s.activeMixedSet
	s.mu.Unlock()
	if !running {
		return ""
	}
	mode, _ := s.profiles.SelectedNode()
	var mixed mixedInboundInfo
	if mode == ModeCustom {
		if activeMixedSet {
			mixed = activeMixed
		}
	} else if activeSettingsSet {
		mixed = settingsMixedInfo(activeSettings)
	} else if activeMixedSet {
		mixed = activeMixed
	}
	if !mixed.Enabled || !mixed.LoopbackCapable || mixed.Port <= 0 || mixed.Port > 65535 {
		return ""
	}
	return fmt.Sprintf("http://127.0.0.1:%d", mixed.Port)
}

func extractMixedInboundInfo(options option.Options) mixedInboundInfo {
	for _, inbound := range options.Inbounds {
		if inbound.Type != constant.TypeMixed {
			continue
		}
		mixedOpts, ok := inbound.Options.(*option.HTTPMixedInboundOptions)
		if !ok || mixedOpts == nil {
			continue
		}
		addr := mixedOpts.Listen.Build(netip.AddrFrom4([4]byte{127, 0, 0, 1}))
		return mixedInboundInfo{
			Enabled:         true,
			Listen:          addr.String(),
			Port:            int(mixedOpts.ListenPort),
			LoopbackCapable: addr.IsLoopback() || addr.IsUnspecified(),
		}
	}
	return mixedInboundInfo{}
}

func mixedInboundInfoFromConfigJSON(raw []byte) (mixedInboundInfo, bool) {
	var cfg struct {
		Inbounds []struct {
			Type       string `json:"type"`
			Listen     string `json:"listen"`
			ListenPort int    `json:"listen_port"`
		} `json:"inbounds"`
	}
	if err := stdjson.Unmarshal(raw, &cfg); err != nil {
		return mixedInboundInfo{}, false
	}
	for _, inbound := range cfg.Inbounds {
		if inbound.Type != "mixed" {
			continue
		}
		listen := inbound.Listen
		if listen == "" {
			listen = "127.0.0.1"
		}
		capable := false
		if addr, err := netip.ParseAddr(listen); err == nil {
			capable = addr.IsLoopback() || addr.IsUnspecified()
		} else if listen == "localhost" {
			capable = true
		}
		return mixedInboundInfo{
			Enabled:         true,
			Listen:          listen,
			Port:            inbound.ListenPort,
			LoopbackCapable: capable,
		}, true
	}
	return mixedInboundInfo{}, true
}

func (s *Service) customMixedInboundInfo() mixedInboundInfo {
	raw, err := os.ReadFile(s.configPath)
	if err != nil {
		return mixedInboundInfo{}
	}
	info, ok := mixedInboundInfoFromConfigJSON(raw)
	if !ok {
		return mixedInboundInfo{}
	}
	return info
}
